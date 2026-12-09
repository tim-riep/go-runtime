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

package kernel_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/auth"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

// TestUserChangesWaitForConcurrentChange changes a user in an uncommitted
// transaction while the kernel changes the same user: the kernel waits for
// the row and then keeps what the other transaction committed, so neither
// change is lost.
func TestUserChangesWaitForConcurrentChange(t *testing.T) {
	t.Parallel()
	ran := false
	for _, db := range testutil.Databases(t) {
		// SQLite takes the write lock of the database at the start of a
		// transaction, so two changes cannot interleave there.
		if db.Name != "postgres" {
			continue
		}
		ran = true
		t.Run(db.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			k, err := kernel.Open(ctx, db.DSN)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			initialized(t, k)
			for _, id := range []string{"ACME", "BETA"} {
				if _, err := k.Tenants().Create(ctx, id, model.None[string]()); err != nil {
					t.Fatal(err)
				}
			}
			us := k.Users()
			for _, name := range []string{"bob-a", "bob-b", "bob-c", "bob-d"} {
				if _, err := us.Create(ctx, name, "old", kernel.UserOptions{Tenant: model.Some("ACME")}); err != nil {
					t.Fatal(err)
				}
			}
			if err := us.AddTenant(ctx, "bob-c", "BETA"); err != nil {
				t.Fatal(err)
			}
			raw, err := sql.Open("pgx", db.DSN)
			if err != nil {
				t.Fatal(err)
			}
			raw.SetMaxOpenConns(3)
			defer raw.Close()
			lockedAt := time.Date(2026, 12, 1, 12, 0, 0, 123456000, time.UTC)
			rawHash, err := auth.HashPassword("raw")
			if err != nil {
				t.Fatal(err)
			}

			// concurrently runs the statements in an uncommitted
			// transaction, starts op, waits until op blocks on that
			// transaction and commits it.
			concurrently := func(op func() error, stmts ...func(tx *sql.Tx) error) error {
				t.Helper()
				tx, err := raw.BeginTx(ctx, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer tx.Rollback()
				var pid int
				if err := tx.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
					t.Fatal(err)
				}
				for _, stmt := range stmts {
					if err := stmt(tx); err != nil {
						t.Fatal(err)
					}
				}
				done := make(chan error, 1)
				go func() { done <- op() }()
				deadline := time.Now().Add(10 * time.Second)
				for {
					var waiting int
					if err := raw.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, pid).Scan(&waiting); err != nil {
						t.Fatal(err)
					}
					if waiting > 0 {
						break
					}
					select {
					case err := <-done:
						t.Fatalf("the change did not wait for the concurrent transaction: %v", err)
					default:
					}
					if time.Now().After(deadline) {
						t.Fatal("the change did not block")
					}
					time.Sleep(10 * time.Millisecond)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
				return <-done
			}
			exec := func(query string, args ...any) func(tx *sql.Tx) error {
				return func(tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, query, args...)
					return err
				}
			}
			lock := func(name string) func(tx *sql.Tx) error {
				return exec(`UPDATE "/RT/USERS" SET "STATUS" = 'locked', "LOCKED_AT" = $1 WHERE "USER_NAME" = $2`, lockedAt, name)
			}
			get := func(name string) *kernel.User {
				t.Helper()
				u, err := us.Get(ctx, name)
				if err != nil {
					t.Fatal(err)
				}
				return u
			}
			locked := func(u *kernel.User, at model.Optional[time.Time]) bool {
				l, ok := u.LockedAt.Get()
				if u.Status != "locked" || !ok {
					return false
				}
				want, ok := at.Get()
				return !ok || l.Equal(want)
			}
			password := func(u *kernel.User, pw string) bool {
				h, ok := u.PasswordHash.Get()
				return ok && auth.CheckPassword(h, pw)
			}

			// A: the password changed concurrently survives Lock.
			if err := concurrently(func() error { return us.Lock(ctx, "bob-a") },
				exec(`UPDATE "/RT/USERS" SET "PASSWORD_HASH" = $1 WHERE "USER_NAME" = $2`, rawHash, "bob-a")); err != nil {
				t.Fatal(err)
			}
			if u := get("bob-a"); !locked(u, model.None[time.Time]()) || !password(u, "raw") {
				t.Errorf("bob-a lost a change: %+v", u)
			}

			// B: a lock committed first survives SetPassword.
			if err := concurrently(func() error { return us.SetPassword(ctx, "bob-b", "new") }, lock("bob-b")); err != nil {
				t.Fatal(err)
			}
			if u := get("bob-b"); !locked(u, model.Some(lockedAt)) || !password(u, "new") {
				t.Errorf("bob-b lost a change: %+v", u)
			}

			// C: a lock committed first survives RemoveTenant of the
			// default tenant.
			if err := concurrently(func() error { return us.RemoveTenant(ctx, "bob-c", "ACME") }, lock("bob-c")); err != nil {
				t.Fatal(err)
			}
			if u := get("bob-c"); !locked(u, model.Some(lockedAt)) || u.DefaultTenant.Valid() || !slices.Equal(u.Tenants, []string{"BETA"}) {
				t.Errorf("bob-c lost a change: %+v", u)
			}

			// D: AddTenant sees the tenant added concurrently.
			if err := concurrently(func() error { return us.AddTenant(ctx, "bob-d", "BETA") },
				exec(`UPDATE "/RT/USERS" SET "STATUS" = "STATUS" WHERE "USER_NAME" = $1`, "bob-d"),
				exec(`INSERT INTO "/RT/USER_TENANTS" ("USER_NAME", "TENANT") VALUES ($1, $2)`, "bob-d", "BETA")); err != nil {
				t.Fatalf("AddTenant: %v", err)
			}
			if u := get("bob-d"); !slices.Equal(u.Tenants, []string{"ACME", "BETA"}) || u.Status != "active" {
				t.Errorf("bob-d: %+v", u)
			}
		})
	}
	if !ran {
		t.Skip("needs PostgreSQL (RT_TEST_POSTGRES_DSN)")
	}
}
