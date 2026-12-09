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
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/auth"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/rterr"
)

// TestUsers creates users and tokens, signs them in, locks a user
// temporarily after failed logins and permanently by an administrator.
func TestUsers(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		initialized(t, k)
		for _, id := range []string{"ACME", "BETA"} {
			if _, err := k.Tenants().Create(ctx, id, model.None[string]()); err != nil {
				t.Fatal(err)
			}
		}
		us := k.Users()
		if _, err := us.Create(ctx, "anna", "secret", kernel.UserOptions{Tenant: model.Some("ACME"), Language: model.Some("de")}); err != nil {
			t.Fatal(err)
		}
		var ia *rterr.InvalidArgument
		if _, err := us.Create(ctx, "anna", "x", kernel.UserOptions{}); !errors.As(err, &ia) {
			t.Errorf("duplicate user: %v", err)
		}
		if _, err := us.Create(ctx, "Anna Smith", "x", kernel.UserOptions{}); !errors.As(err, &ia) {
			t.Errorf("invalid name: %v", err)
		}
		if err := us.AddTenant(ctx, "anna", "BETA"); err != nil {
			t.Fatal(err)
		}
		u, err := us.Get(ctx, "anna")
		if err != nil || u.Status != "active" || u.DefaultTenant.Or("") != "ACME" || !slices.Equal(u.Tenants, []string{"ACME", "BETA"}) || u.Language.Or("") != "de" {
			t.Fatalf("user: %+v %v", u, err)
		}

		basic := func(user, pw string) (*kernel.Principal, error) {
			r := httptest.NewRequest("GET", "/", nil)
			r.SetBasicAuth(user, pw)
			return k.Authenticate(ctx, r, []string{model.AuthBasic, model.AuthToken})
		}
		if p, err := basic("anna", "secret"); err != nil || p.Name != "anna" || !slices.Equal(p.Tenants, []string{"ACME", "BETA"}) {
			t.Fatalf("basic: %+v %v", p, err)
		}

		token, info, err := k.Tokens().Create(ctx, "anna", "cli", model.Some(time.Now().Add(time.Hour)))
		if err != nil || !strings.HasPrefix(token, "rt_") {
			t.Fatalf("token: %s %v", token, err)
		}
		bearer := func(tok string) (*kernel.Principal, error) {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Authorization", "Bearer "+tok)
			return k.Authenticate(ctx, r, []string{model.AuthToken})
		}
		if p, err := bearer(token); err != nil || p.Name != "anna" {
			t.Fatalf("bearer: %+v %v", p, err)
		}
		list, _ := k.Tokens().List(ctx, "anna")
		if len(list) != 1 || list[0].Label != "cli" || strings.Contains(list[0].Hash, token) {
			t.Errorf("tokens: %+v", list)
		}
		expired, _, _ := k.Tokens().Create(ctx, "anna", "old", model.Some(time.Now().Add(-time.Hour)))
		if _, err := bearer(expired); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("expired token: %v", err)
		}
		if err := k.Tokens().Revoke(ctx, info.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := bearer(token); !errors.Is(err, auth.ErrInvalid) {
			t.Errorf("revoked token: %v", err)
		}

		// Five failed logins lock the user temporarily: also the right
		// password fails and does not count, a token still works.
		t0 := time.Date(2026, 12, 1, 12, 0, 0, 123456789, time.UTC)
		now := t0
		k.SetClock(func() time.Time { return now })
		ts := t0.Truncate(time.Microsecond)
		token, _, err = k.Tokens().Create(ctx, "anna", "lock", model.None[time.Time]())
		if err != nil {
			t.Fatal(err)
		}
		for range 5 {
			if _, err := basic("anna", "wrong"); !errors.Is(err, auth.ErrInvalid) {
				t.Fatal(err)
			}
		}
		lockedUntil := func(want time.Time, failed int) {
			t.Helper()
			u, err := us.Get(ctx, "anna")
			if err != nil {
				t.Fatal(err)
			}
			if until, ok := u.LockedUntil.Get(); u.Status != "active" || !ok || !until.Equal(want) || u.FailedLogins != failed {
				t.Fatalf("lock: want until %s after %d failures, got %+v", want, failed, u)
			}
		}
		lockedUntil(ts.Add(time.Minute), 5)
		if _, err := basic("anna", "secret"); !errors.Is(err, auth.ErrInvalid) {
			t.Error("a temporarily locked user signed in")
		}
		lockedUntil(ts.Add(time.Minute), 5)
		if p, err := bearer(token); err != nil || p.Name != "anna" {
			t.Errorf("token during a temporary lock: %+v %v", p, err)
		}
		// After a lock ends, each further failure locks again for twice
		// as long, up to 15 minutes.
		lock := time.Minute
		for i, want := range []time.Duration{2, 4, 8, 15, 15} {
			now = now.Add(lock)
			if _, err := basic("anna", "wrong"); !errors.Is(err, auth.ErrInvalid) {
				t.Fatal(err)
			}
			ts = now.Truncate(time.Microsecond)
			lock = want * time.Minute
			lockedUntil(ts.Add(lock), 6+i)
		}
		now = now.Add(lock)
		if _, err := basic("anna", "secret"); err != nil {
			t.Fatalf("after the lock ended: %v", err)
		}
		if u, _ := us.Get(ctx, "anna"); u.FailedLogins != 0 || u.LockedUntil.Valid() || u.Status != "active" {
			t.Fatalf("after a successful login: %+v", u)
		}

		// Unlock ends a temporary lock.
		for range 5 {
			if _, err := basic("anna", "wrong"); !errors.Is(err, auth.ErrInvalid) {
				t.Fatal(err)
			}
		}
		if err := us.Unlock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.FailedLogins != 0 || u.LockedUntil.Valid() || u.Status != "active" {
			t.Fatalf("after unlock: %+v", u)
		}
		if _, err := basic("anna", "secret"); err != nil {
			t.Errorf("after unlock: %v", err)
		}

		wrong := func(n int) {
			t.Helper()
			for range n {
				if _, err := basic("anna", "wrong"); !errors.Is(err, auth.ErrInvalid) {
					t.Fatal(err)
				}
			}
		}
		// A new password ends a temporary lock and resets the counter; it
		// works at once.
		wrong(5)
		lockedUntil(now.Truncate(time.Microsecond).Add(time.Minute), 5)
		if err := us.SetPassword(ctx, "anna", "fresh"); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.FailedLogins != 0 || u.LockedUntil.Valid() || u.Status != "active" {
			t.Fatalf("after a new password: %+v", u)
		}
		if _, err := basic("anna", "fresh"); err != nil {
			t.Errorf("new password after a temporary lock: %v", err)
		}
		// A new password does not end the lock by an administrator, but
		// resets the counter.
		wrong(3)
		if err := us.Lock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.Status != "locked" || u.FailedLogins != 3 {
			t.Fatalf("after lock with failed logins: %+v", u)
		}
		if err := us.SetPassword(ctx, "anna", "secret"); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.Status != "locked" || !u.LockedAt.Valid() || u.FailedLogins != 0 || u.LockedUntil.Valid() {
			t.Fatalf("new password of a locked user: %+v", u)
		}
		if _, err := basic("anna", "secret"); !errors.Is(err, auth.ErrInvalid) {
			t.Error("a locked user signed in after a new password")
		}
		if err := us.Unlock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		// Locking during a temporary lock keeps the counter and the
		// temporary lock.
		wrong(5)
		until := now.Truncate(time.Microsecond).Add(time.Minute)
		if err := us.Lock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.Status != "locked" || u.FailedLogins != 5 || !u.LockedUntil.Or(time.Time{}).Equal(until) {
			t.Fatalf("lock during a temporary lock: %+v", u)
		}
		if err := us.Unlock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		if _, err := basic("anna", "secret"); err != nil {
			t.Errorf("after unlock: %v", err)
		}

		// The lock by an administrator lasts until the user is unlocked.
		if err := us.Lock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(24 * time.Hour)
		if _, err := basic("anna", "secret"); !errors.Is(err, auth.ErrInvalid) {
			t.Error("a locked user signed in")
		}
		if _, err := bearer(token); !errors.Is(err, auth.ErrInvalid) {
			t.Error("a locked user signed in with a token")
		}
		if u, _ := us.Get(ctx, "anna"); u.Status != "locked" || u.FailedLogins != 0 || u.LockedUntil.Valid() {
			t.Fatalf("after lock: %+v", u)
		}
		if err := us.Unlock(ctx, "anna"); err != nil {
			t.Fatal(err)
		}
		if _, err := basic("anna", "secret"); err != nil {
			t.Errorf("after unlock: %v", err)
		}
		if err := us.SetPassword(ctx, "anna", "new"); err != nil {
			t.Fatal(err)
		}
		if _, err := basic("anna", "secret"); !errors.Is(err, auth.ErrInvalid) {
			t.Error("the old password still works")
		}

		// Deleting a tenant removes it from its users.
		if _, err := k.Tenants().Delete(ctx, "ACME", kernel.Options{Confirm: true}); err != nil {
			t.Fatal(err)
		}
		if u, _ := us.Get(ctx, "anna"); u.DefaultTenant.Valid() || !slices.Equal(u.Tenants, []string{"BETA"}) {
			t.Errorf("after deleting ACME: %+v", u)
		}
		if err := us.RemoveTenant(ctx, "anna", "BETA"); err != nil {
			t.Fatal(err)
		}
	})
}

// TestConcurrentFailedLogins signs in with wrong passwords concurrently:
// every failure counts, and once the threshold is reached concurrent
// failures do not count past the lock.
func TestConcurrentFailedLogins(t *testing.T) {
	t.Parallel()
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			open := func(cfg kernel.Config) *kernel.Kernel {
				k, err := kernel.OpenConfig(ctx, db.DSN, cfg)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { k.Close() })
				return k
			}
			basic := func(k *kernel.Kernel, user, pw string) error {
				r := httptest.NewRequest("GET", "/", nil)
				r.SetBasicAuth(user, pw)
				_, err := k.Authenticate(ctx, r, []string{model.AuthBasic})
				return err
			}
			run := func(k *kernel.Kernel, goroutines, each int) {
				t.Helper()
				var wg sync.WaitGroup
				errs := make(chan error, goroutines*each)
				for range goroutines {
					wg.Go(func() {
						for range each {
							if err := basic(k, "anna", "wrong"); !errors.Is(err, auth.ErrInvalid) {
								errs <- err
							}
						}
					})
				}
				wg.Wait()
				close(errs)
				for err := range errs {
					t.Fatal(err)
				}
			}

			k := open(kernel.Config{MaxFailedLogins: 1000})
			if _, err := k.Init(ctx, kernel.Options{}); err != nil {
				t.Fatal(err)
			}
			if _, err := k.Users().Create(ctx, "anna", "secret", kernel.UserOptions{}); err != nil {
				t.Fatal(err)
			}
			run(k, 50, 4)
			if u, err := k.Users().Get(ctx, "anna"); err != nil || u.FailedLogins != 200 || u.LockedUntil.Valid() {
				t.Fatalf("after 200 concurrent failures: %+v %v", u, err)
			}
			if err := k.Users().Unlock(ctx, "anna"); err != nil {
				t.Fatal(err)
			}

			k2 := open(kernel.Config{})
			ts := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			k2.SetClock(func() time.Time { return ts })
			run(k2, 20, 1)
			u, err := k2.Users().Get(ctx, "anna")
			if err != nil || u.FailedLogins != 5 || !u.LockedUntil.Or(time.Time{}).Equal(ts.Add(time.Minute)) {
				t.Fatalf("after 20 concurrent failures: %+v %v", u, err)
			}
		})
	}
}

// TestUnknownUserChanges changes a user that does not exist: every change
// reports NotFound for the user.
func TestUnknownUserChanges(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		initialized(t, k)
		if _, err := k.Tenants().Create(ctx, "ACME", model.None[string]()); err != nil {
			t.Fatal(err)
		}
		us := k.Users()
		for what, err := range map[string]error{
			"SetPassword":  us.SetPassword(ctx, "nobody", "secret"),
			"Lock":         us.Lock(ctx, "nobody"),
			"Unlock":       us.Unlock(ctx, "nobody"),
			"AddTenant":    us.AddTenant(ctx, "nobody", "ACME"),
			"RemoveTenant": us.RemoveTenant(ctx, "nobody", "ACME"),
		} {
			var nf *rterr.NotFound
			if !errors.As(err, &nf) || nf.Kind != "user" || nf.Name != "nobody" {
				t.Errorf("%s: %v", what, err)
			}
		}
	})
}
