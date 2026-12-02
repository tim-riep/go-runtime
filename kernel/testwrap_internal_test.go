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
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/rterr"
	"github.com/tim-riep/go-runtime/vm"
)

// TestTestWrapRecoversPanic runs a test method through the boundary that
// Test gives every method and panics in it while two sessions hold
// transactions, the default one having written and the second one with a
// broken connection. The method ends with *rterr.Internal joined with the
// error of discarding the second session, the sessions are rolled back and their connections
// returned, the test tenant is deleted, and the next method runs.
func TestTestWrapRecoversPanic(t *testing.T) {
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
			if _, err := k.Init(ctx, Options{}); err != nil {
				t.Fatal(err)
			}
			s, err := k.repo.Load(ctx, k.db)
			if err != nil {
				t.Fatal(err)
			}
			opts := ExecOptions{}
			opts.defaults()
			wrap := k.testWrap(s.Physical(), s, newSheets(s), opts)

			var x *execution
			var tenant string
			err = wrap(ctx, vm.Options{}, func(vo vm.Options) error {
				x = vo.Database.(*execution)
				tenant = x.tenant
				def := x.sessions[0]
				if err := def.begin(ctx); err != nil {
					t.Fatal(err)
				}
				if _, err := def.conn.ExecContext(ctx, "CREATE TABLE rt_panic_probe (n INTEGER)"); err != nil {
					t.Fatal(err)
				}
				other, err := x.Open(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if err := other.(*session).begin(ctx); err != nil {
					t.Fatal(err)
				}
				// The connection of the second session breaks, so that
				// discarding it fails: that error has to be kept next to the
				// panic, which needs the panic recovered before the sessions
				// are finished.
				_ = other.(*session).own.Close()
				panic("defect in a test method")
			})
			var ie *rterr.Internal
			if !errors.As(err, &ie) || ie.Op != "execution" || ie.Value != "defect in a test method" || !strings.Contains(ie.Stack, "goroutine") {
				t.Fatalf("wrap = %v; want *rterr.Internal", err)
			}
			if !errors.Is(err, sql.ErrConnDone) {
				t.Errorf("wrap = %v; want the failed rollback of session 2 joined to the panic", err)
			}
			if x == nil || len(x.sessions) != 2 {
				t.Fatalf("sessions: %+v", x)
			}
			for _, s := range x.sessions {
				if s.open || s.conn != nil || s.own != nil {
					t.Errorf("session %d not discarded: open %v, connection %v", s.n, s.open, s.conn != nil)
				}
			}
			tenants, err := k.Tenants().List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, tn := range tenants {
				if tn.ID == tenant {
					t.Errorf("the test tenant %s was not deleted", tenant)
				}
			}
			if _, err := k.db.ExecContext(ctx, "SELECT n FROM rt_panic_probe"); err == nil {
				t.Error("the write of the panicking method was not rolled back")
			}

			// The next method gets a tenant of its own and writes.
			if err := wrap(ctx, vm.Options{}, func(vo vm.Options) error {
				x := vo.Database.(*execution)
				if x.tenant == tenant {
					t.Errorf("the next method reuses the tenant %s", tenant)
				}
				def := x.sessions[0]
				if err := def.begin(ctx); err != nil {
					return err
				}
				_, err := def.conn.ExecContext(ctx, "CREATE TABLE rt_next_probe (n INTEGER)")
				return err
			}); err != nil {
				t.Errorf("the next method: %v", err)
			}
		})
	}
}
