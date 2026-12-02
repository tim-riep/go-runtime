// Copyright 2026 The go-runtime Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package kernel

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/testutil"
)

// TestAfterCommit checks the functions that run after the next commit of
// a session and are discarded by rollback.
func TestAfterCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	k, err := Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "rt.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	x := &execution{k: k, d: k.d, opts: ExecOptions{}}
	x.opts.defaults()
	s := &session{x: x, n: 1}
	x.sessions = []*session{s}
	defer s.close()

	var ran []string
	if err := s.begin(ctx); err != nil {
		t.Fatal(err)
	}
	s.AfterCommit(func() { ran = append(ran, "dropped") })
	if err := s.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.begin(ctx); err != nil {
		t.Fatal(err)
	}
	s.AfterCommit(func() { ran = append(ran, "first") })
	s.AfterCommit(func() { ran = append(ran, "second") })
	if len(ran) != 0 {
		t.Fatalf("ran before commit: %v", ran)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ran) != 2 || ran[0] != "first" || ran[1] != "second" {
		t.Errorf("ran = %v", ran)
	}
}

// TestCursorName checks that cursors of different queries never share the
// text of FETCH, whose result columns the driver keeps per connection
// across executions, and that a session names its cursors apart.
func TestCursorName(t *testing.T) {
	t.Parallel()
	a, b := `SELECT "A" FROM "T"`, `SELECT "A", "B" FROM "U"`
	if cursorName(1, a) == cursorName(1, b) {
		t.Errorf("queries with other columns share %s", cursorName(1, a))
	}
	if n1, n2 := cursorName(1, a), cursorName(1, a); n1 != n2 {
		t.Error("the same cursor of the same query has two names")
	}
	if cursorName(1, a) == cursorName(2, a) {
		t.Errorf("two cursors of a session share %s", cursorName(1, a))
	}
}

// failCommit is a connection whose COMMIT fails.
type failCommit struct{ dialect.Querier }

func (f failCommit) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if query == "COMMIT" {
		return nil, errors.New("the commit failed")
	}
	return f.Querier.ExecContext(ctx, query, args...)
}

// TestSessionTransactionMetrics checks that the metrics count every
// transaction of a session once, at its real end: a commit, a failed
// commit as rollback, a test execution once at its discard, and nothing
// for a bound execution, which runs in the transaction of the kernel.
func TestSessionTransactionMetrics(t *testing.T) {
	t.Parallel()
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			k, err := Open(ctx, db.DSN)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			newSession := func(test bool, bound dialect.Querier) *session {
				x := &execution{k: k, d: k.d, opts: ExecOptions{}, test: test, bound: bound}
				x.opts.defaults()
				s := &session{x: x, n: 1}
				x.sessions = []*session{s}
				return s
			}
			check := func(what string, fn func(), count, commits int64) {
				t.Helper()
				before := k.metrics.Snapshot().DBTransactions
				fn()
				after := k.metrics.Snapshot().DBTransactions
				if n, c := after.Count-before.Count, after.Commits-before.Commits; n != count || c != commits {
					t.Errorf("%s: %d transactions, %d commits; want %d, %d", what, n, c, count, commits)
				}
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}

			check("commit", func() {
				s := newSession(false, nil)
				defer s.close()
				must(s.begin(ctx))
				must(s.Commit(ctx))
				must(s.Commit(ctx)) // nothing runs
			}, 1, 1)
			check("rollback and close", func() {
				s := newSession(false, nil)
				must(s.begin(ctx))
				must(s.Rollback(ctx))
				must(s.begin(ctx))
				s.close()
			}, 2, 0)
			check("failed commit", func() {
				s := newSession(false, nil)
				defer s.close()
				must(s.begin(ctx))
				s.conn = failCommit{s.conn}
				if err := s.Commit(ctx); err == nil {
					t.Error("the commit did not fail")
				}
			}, 1, 0)
			check("test execution", func() {
				s := newSession(true, nil)
				defer s.close()
				must(s.begin(ctx))
				must(s.Commit(ctx))
				must(s.Rollback(ctx))
				must(s.discard(ctx))
			}, 1, 0)
			check("bound execution", func() {
				tx, err := k.db.BeginTx(ctx, nil)
				must(err)
				defer tx.Rollback()
				s := newSession(false, tx)
				defer s.close()
				must(s.begin(ctx))
				must(s.Rollback(ctx))
				must(s.begin(ctx))
			}, 0, 0)
		})
	}
}
