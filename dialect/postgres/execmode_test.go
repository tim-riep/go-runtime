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

package postgres

import (
	"context"
	"database/sql"
	"net/url"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/tim-riep/go-runtime/internal/testutil"
)

// postgresDSN returns the connection string of an empty test schema, or
// skips the test without a configured PostgreSQL database.
func postgresDSN(t *testing.T) string {
	t.Helper()
	for _, db := range testutil.Databases(t) {
		if db.Name == "postgres" {
			return db.DSN
		}
	}
	t.Skipf("no postgres database configured (set %s)", testutil.PostgresEnv)
	return ""
}

// withParam returns dsn with the query parameter key set to value.
func withParam(t *testing.T, dsn, key, value string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

// TestStatementsAfterTypeChange runs the same INSERT and SELECT texts on
// one connection before and after the columns they use change their types.
// pgx would describe each text once per connection and keep its parameter
// and result types: the INSERT would then encode the new key as int4 on the
// client, and PostgreSQL would reject the SELECT with SQLSTATE 0A000 (cached
// plan must not change result type). The change runs either on the same
// pool, as in the kernel, or on another pool, as when the CLI upgrades the
// database of a running server.
func TestStatementsAfterTypeChange(t *testing.T) {
	postgresDSN(t) // skips without a database
	for _, c := range []struct {
		name      string
		mode      string // default_query_exec_mode in the connection string
		otherPool bool
	}{
		{name: "same pool"},
		{name: "other pool", otherPool: true},
		{name: "describe_exec given, other pool", mode: "describe_exec", otherPool: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dsn := postgresDSN(t)
			if c.mode != "" {
				dsn = withParam(t, dsn, "default_query_exec_mode", c.mode)
			}
			ctx := context.Background()
			open := func() *sql.DB {
				db, err := New().Open(dsn)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = db.Close() })
				// One connection, so every statement reuses what an
				// earlier one left on it.
				db.SetMaxOpenConns(1)
				return db
			}
			db := open()
			ddl := db
			if c.otherPool {
				ddl = open()
			}
			exec := func(q *sql.DB, stmt string, args ...any) {
				t.Helper()
				if _, err := q.ExecContext(ctx, stmt, args...); err != nil {
					t.Fatalf("%s: %v", stmt, err)
				}
			}
			const (
				insert = `INSERT INTO "T" ("ID", "V") VALUES ($1, $2)`
				byID   = `SELECT "V", "ID" FROM "T" WHERE "ID" = $1`
				all    = `SELECT "ID", "V" FROM "T" ORDER BY "ID"`
			)
			// use inserts a row, reads it back by its key and reads all
			// rows, always with the same texts.
			use := func(phase string, id int64, v string, want [][]string) {
				t.Helper()
				exec(db, insert, id, v)
				var gotV, gotID string
				if err := db.QueryRowContext(ctx, byID, id).Scan(&gotV, &gotID); err != nil {
					t.Fatalf("%s: %s: %v", phase, byID, err)
				}
				if last := want[len(want)-1]; gotID != last[0] || gotV != last[1] {
					t.Fatalf("%s: %s: got %s, %s, want %q", phase, byID, gotID, gotV, last)
				}
				rows, err := db.QueryContext(ctx, all)
				if err != nil {
					t.Fatalf("%s: %s: %v", phase, all, err)
				}
				defer rows.Close()
				var got [][]string
				for rows.Next() {
					var a, b string
					if err := rows.Scan(&a, &b); err != nil {
						t.Fatalf("%s: %s: %v", phase, all, err)
					}
					got = append(got, []string{a, b})
				}
				if err := rows.Err(); err != nil {
					t.Fatalf("%s: %s: %v", phase, all, err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("%s: %s:\ngot  %q\nwant %q", phase, all, got, want)
				}
			}

			exec(ddl, `CREATE TABLE "T" ("ID" INTEGER PRIMARY KEY, "V" NUMERIC(5,2))`)
			use("before", 1, "1.5", [][]string{{"1", "1.50"}})
			exec(ddl, `ALTER TABLE "T" ALTER COLUMN "ID" TYPE BIGINT, ALTER COLUMN "V" TYPE NUMERIC(14,4)`)
			use("after the first change", 1<<40, "1234567890.1234", [][]string{
				{"1", "1.5000"},
				{"1099511627776", "1234567890.1234"},
			})
			exec(ddl, `ALTER TABLE "T" ALTER COLUMN "V" TYPE TEXT`)
			use("after the second change", 1<<41, "x", [][]string{
				{"1", "1.5000"},
				{"1099511627776", "1234567890.1234"},
				{"2199023255552", "x"},
			})
		})
	}
}

// TestOpenRejectsOtherExecModes checks that a connection string cannot
// choose a mode in which pgx caches statements or guesses the types of
// parameters.
func TestOpenRejectsOtherExecModes(t *testing.T) {
	const dsn = "postgres://user@localhost:5432/db?sslmode=disable"
	for _, mode := range []string{"cache_statement", "cache_describe", "exec", "simple_protocol"} {
		if db, err := New().Open(withParam(t, dsn, execModeParam, mode)); err == nil {
			_ = db.Close()
			t.Errorf("%s: no error", mode)
		}
	}
	for _, s := range []string{dsn, withParam(t, dsn, execModeParam, "describe_exec")} {
		cfg, err := execConfig(s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		if cfg.DefaultQueryExecMode != pgx.QueryExecModeDescribeExec {
			t.Errorf("%s: mode %v", s, cfg.DefaultQueryExecMode)
		}
	}
}
