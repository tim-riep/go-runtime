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
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/auth"
	"github.com/tim-riep/go-runtime/internal/repo"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/rterr"
)

// User is a user of http services.
type User = repo.User

// APIToken is an API token of a user, without its secret.
type APIToken = repo.APIToken

// Users manages the users of a kernel.
type Users struct {
	k     *Kernel
	actor *Actor // nil: unchecked
}

// Users returns the user operations.
func (k *Kernel) Users() *Users { return &Users{k: k} }

var userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._@-]{0,63}$`)

// UserOptions are the defaults of a new user.
type UserOptions struct {
	// Tenant is the default tenant; the user is assigned to it.
	Tenant   model.Optional[string]
	Language model.Optional[string]
}

// Create adds an active user with a password.
func (u *Users) Create(ctx context.Context, name, password string, opts UserOptions) (*User, error) {
	if err := u.authorize(ctx, "CREATE", name, "Users.Create"); err != nil {
		return nil, err
	}
	if !userName.MatchString(name) {
		return nil, &rterr.InvalidArgument{Argument: "user", Message: "a user name has 1 to 64 lower-case letters, digits, '.', '_', '@' or '-' and starts with a letter or digit"}
	}
	if password == "" {
		return nil, &rterr.InvalidArgument{Argument: "password", Message: "the password must not be empty"}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	k := u.k
	user := &User{Name: name, Status: "active", Language: opts.Language, DefaultTenant: opts.Tenant, PasswordHash: model.Some(hash), CreatedAt: k.timestamp()}
	err = k.userTx(ctx, func(q dialect.Querier) error {
		if existing, err := k.repo.Users(ctx, q, name); err != nil || len(existing) > 0 {
			if err == nil {
				err = &rterr.InvalidArgument{Argument: "user", Message: "user " + name + " exists already"}
			}
			return err
		}
		if err := k.repo.InsertUser(ctx, q, user); err != nil {
			return err
		}
		if t, ok := opts.Tenant.Get(); ok {
			user.Tenants = []string{t}
			return k.repo.AddUserTenant(ctx, q, name, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return user, nil
}

func (k *Kernel) userTx(ctx context.Context, fn func(q dialect.Querier) error) error {
	if err := k.requireInit(ctx, k.db); err != nil {
		return err
	}
	return k.d.Transact(ctx, k.db, dialect.TxOptions{}, func(tx *sql.Tx) error { return fn(tx) })
}

// authorize checks an activity of the actor on a user.
func (u *Users) authorize(ctx context.Context, activity, name, function string) error {
	return u.k.authorizeActor(ctx, u.actor, UserAdminObject, activity, map[string]string{"USER_NAME": name}, function)
}

// List returns all users ordered by name; with an actor the users it may
// read.
func (u *Users) List(ctx context.Context) ([]*User, error) {
	if err := u.k.requireInit(ctx, u.k.db); err != nil {
		return nil, err
	}
	list, err := u.k.repo.Users(ctx, u.k.db, "")
	if err != nil || u.actor == nil {
		return list, err
	}
	e, err := u.k.actorAuthorizations(ctx, u.actor)
	if err != nil {
		return nil, err
	}
	out := []*User{}
	for _, user := range list {
		if actorMay(e, u.actor, UserAdminObject, "READ", map[string]string{"USER_NAME": user.Name}) {
			out = append(out, user)
		}
	}
	return out, nil
}

// Get returns a user.
func (u *Users) Get(ctx context.Context, name string) (*User, error) {
	if err := u.authorize(ctx, "READ", name, "Users.Get"); err != nil {
		return nil, err
	}
	if err := u.k.requireInit(ctx, u.k.db); err != nil {
		return nil, err
	}
	return u.k.user(ctx, u.k.db, name)
}

func (k *Kernel) user(ctx context.Context, q dialect.Querier, name string) (*User, error) {
	list, err := k.repo.Users(ctx, q, name)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, &rterr.NotFound{Kind: "user", Name: name}
	}
	return list[0], nil
}

// lockUser locks the row of a user for the rest of the transaction, before
// it is read, so that concurrent changes to one user run one after the
// other. It returns NotFound for an unknown user.
func (k *Kernel) lockUser(ctx context.Context, q dialect.Querier, name string) error {
	ok, err := k.repo.LockUser(ctx, q, name)
	if err != nil {
		return err
	}
	if !ok {
		return &rterr.NotFound{Kind: "user", Name: name}
	}
	return nil
}

// change updates a user in a transaction, after the checks. The row of the
// user is locked before it is read, so that concurrent changes to one user
// run one after the other and no change writes back a stale field that
// another change wrote.
func (u *Users) change(ctx context.Context, name string, fn func(user *User) error, checks ...func(q dialect.Querier) error) error {
	k := u.k
	return k.userTx(ctx, func(q dialect.Querier) error {
		if err := k.lockUser(ctx, q, name); err != nil {
			return err
		}
		user, err := k.user(ctx, q, name)
		if err != nil {
			return err
		}
		for _, check := range checks {
			if err := check(q); err != nil {
				return err
			}
		}
		if err := fn(user); err != nil {
			return err
		}
		if err := k.repo.UpdateUser(ctx, q, user); err != nil {
			return err
		}
		// The status decides about effective authorizations.
		return k.repo.NextAuthGeneration(ctx, q, k.timestamp())
	})
}

// Lock locks a user: it cannot sign in with any method until it is
// unlocked. Locking the last user with all authorizations needs
// opts.Confirm.
func (u *Users) Lock(ctx context.Context, name string, opts ...RoleOptions) error {
	if err := u.authorize(ctx, "UPDATE", name, "Users.Lock"); err != nil {
		return err
	}
	o := RoleOptions{}
	if len(opts) > 0 {
		o = opts[0]
	}
	return u.change(ctx, name, func(user *User) error {
		user.Status, user.LockedAt = "locked", model.Some(u.k.timestamp())
		return nil
	}, func(q dialect.Querier) error {
		return u.k.keepAllHolder(ctx, q, o, "lock", func(h AllAuthorizationsHolder) bool { return h.User == name })
	}, u.endSessions(ctx, name))
}

// endSessions returns a check of change that ends the browser sessions of
// a user.
func (u *Users) endSessions(ctx context.Context, name string) func(q dialect.Querier) error {
	return func(q dialect.Querier) error { return u.k.repo.DeleteWebSessions(ctx, q, name) }
}

// Unlock unlocks a user and ends a temporary lock and the failed logins.
func (u *Users) Unlock(ctx context.Context, name string) error {
	if err := u.authorize(ctx, "UPDATE", name, "Users.Unlock"); err != nil {
		return err
	}
	return u.change(ctx, name, func(user *User) error {
		user.Status, user.LockedAt = "active", model.None[time.Time]()
		return nil
	}, u.resetFailedLogins(ctx, name))
}

// resetFailedLogins returns a check of change that resets the failed
// logins of a user and ends a temporary lock.
func (u *Users) resetFailedLogins(ctx context.Context, name string) func(q dialect.Querier) error {
	return func(q dialect.Querier) error { return u.k.repo.ResetFailedLogins(ctx, q, name) }
}

// SetPassword replaces the password of a user and ends its browser
// sessions. It also resets the failed logins and ends a temporary lock,
// so that the new password works at once; a lock by an administrator
// stays until Unlock.
func (u *Users) SetPassword(ctx context.Context, name, password string) error {
	if err := u.authorize(ctx, "UPDATE", name, "Users.SetPassword"); err != nil {
		return err
	}
	if password == "" {
		return &rterr.InvalidArgument{Argument: "password", Message: "the password must not be empty"}
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	return u.change(ctx, name, func(user *User) error {
		user.PasswordHash = model.Some(hash)
		return nil
	}, u.endSessions(ctx, name), u.resetFailedLogins(ctx, name))
}

// AddTenant lets a user work in a tenant. The row of the user is locked
// before it is read, so that concurrent changes to the user run one after
// the other.
func (u *Users) AddTenant(ctx context.Context, name, tenant string) error {
	if err := u.authorize(ctx, "UPDATE", name, "Users.AddTenant"); err != nil {
		return err
	}
	k := u.k
	return k.userTx(ctx, func(q dialect.Querier) error {
		if err := k.lockUser(ctx, q, name); err != nil {
			return err
		}
		user, err := k.user(ctx, q, name)
		if err != nil || slices.Contains(user.Tenants, tenant) {
			return err
		}
		return k.repo.AddUserTenant(ctx, q, name, tenant)
	})
}

// RemoveTenant takes a tenant from a user; if it was the default tenant,
// the user has none afterwards. The role assignments of the user in the
// tenant are removed and recorded with opts.By. The row of the user is
// locked before it is read, so that concurrent changes to the user run one
// after the other.
func (u *Users) RemoveTenant(ctx context.Context, name, tenant string, opts ...RoleOptions) error {
	if err := u.authorize(ctx, "UPDATE", name, "Users.RemoveTenant"); err != nil {
		return err
	}
	k := u.k
	o := RoleOptions{}
	if len(opts) > 0 {
		o = opts[0]
	}
	by := o.byActor(u.actor)
	return k.userTx(ctx, func(q dialect.Querier) error {
		if err := k.lockUser(ctx, q, name); err != nil {
			return err
		}
		user, err := k.user(ctx, q, name)
		if err != nil {
			return err
		}
		if !slices.Contains(user.Tenants, tenant) {
			return &rterr.NotFound{Kind: "tenant of user " + name, Name: tenant}
		}
		if err := k.keepAllHolder(ctx, q, o, "removal of the tenant", func(h AllAuthorizationsHolder) bool { return h.User == name && h.Tenant == tenant }); err != nil {
			return err
		}
		if err := k.repo.DeleteWebSessions(ctx, q, name); err != nil {
			return err
		}
		if user.DefaultTenant.Or("") == tenant {
			user.DefaultTenant = model.None[string]()
			if err := k.repo.UpdateUser(ctx, q, user); err != nil {
				return err
			}
		}
		// The roles of the user in the tenant go with it.
		if err := k.removeTenantAssignments(ctx, q, tenant, name, by); err != nil {
			return err
		}
		return k.repo.RemoveUserTenant(ctx, q, name, tenant)
	})
}

// Tokens manages the API tokens of users.
type Tokens struct{ k *Kernel }

// Tokens returns the token operations.
func (k *Kernel) Tokens() *Tokens { return &Tokens{k: k} }

// Create creates an API token for a user. The token is returned only
// here; the kernel keeps a hash of it.
func (t *Tokens) Create(ctx context.Context, user, label string, expires model.Optional[time.Time]) (string, *APIToken, error) {
	if label == "" || len(label) > 80 {
		return "", nil, &rterr.InvalidArgument{Argument: "label", Message: "a token needs a label of 1 to 80 characters"}
	}
	k := t.k
	// Timestamps are stored with microseconds; a time of the clock may
	// carry nanoseconds.
	if e, ok := expires.Get(); ok {
		expires = model.Some(e.UTC().Truncate(time.Microsecond))
	}
	id := repo.NewID()
	token, hash, err := auth.NewToken(id)
	if err != nil {
		return "", nil, err
	}
	info := &APIToken{ID: id, User: user, Label: label, ExpiresAt: expires, Hash: hash, CreatedAt: k.timestamp()}
	err = k.userTx(ctx, func(q dialect.Querier) error {
		if _, err := k.user(ctx, q, user); err != nil {
			return err
		}
		return k.repo.InsertToken(ctx, q, info)
	})
	if err != nil {
		return "", nil, err
	}
	return token, info, nil
}

// List returns the tokens of a user, or of all users for "".
func (t *Tokens) List(ctx context.Context, user string) ([]*APIToken, error) {
	if err := t.k.requireInit(ctx, t.k.db); err != nil {
		return nil, err
	}
	return t.k.repo.Tokens(ctx, t.k.db, user)
}

// Revoke deletes a token.
func (t *Tokens) Revoke(ctx context.Context, id string) error {
	k := t.k
	return k.userTx(ctx, func(q dialect.Querier) error {
		tok, err := k.repo.Token(ctx, q, id)
		if err != nil {
			return err
		}
		if tok == nil {
			return &rterr.NotFound{Kind: "token", Name: id}
		}
		return k.repo.DeleteToken(ctx, q, id)
	})
}

// authStore gives the authentication methods access to users and tokens.
type authStore struct{ k *Kernel }

func (s authStore) Now() time.Time { return s.k.now().UTC() }

func (s authStore) Account(ctx context.Context, name string) (*auth.Account, error) {
	list, err := s.k.repo.Users(ctx, s.k.db, name)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	u := list[0]
	return &auth.Account{User: auth.User{Name: u.Name, Language: u.Language, DefaultTenant: u.DefaultTenant, Tenants: u.Tenants},
		Locked: u.Status == "locked", LockedUntil: u.LockedUntil, PasswordHash: u.PasswordHash}, nil
}

func (s authStore) Token(ctx context.Context, id string) (*auth.Token, error) {
	t, err := s.k.repo.Token(ctx, s.k.db, id)
	if err != nil || t == nil {
		return nil, err
	}
	return &auth.Token{ID: t.ID, User: t.User, Hash: t.Hash, ExpiresAt: t.ExpiresAt}, nil
}

// Failed counts a failed login. From maxFailedLogins failures in a row on
// it locks the user temporarily, for loginLockDuration. The lock is a
// protection that ends by itself: it neither ends sessions nor changes
// authorizations, and it is not audited.
//
// The count is incremented in the database in a short transaction of its
// own, without the kernel lock, so that concurrent failures are all
// counted and do not wait for imports. A failure that a concurrent lock
// overtook, or of a user that was deleted or locked meanwhile, does not
// count.
func (s authStore) Failed(ctx context.Context, name string) (err error) {
	k := s.k
	if err := k.requireInit(ctx, k.db); err != nil {
		return err
	}
	tx, err := k.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	failed, until, counted, err := k.repo.RecordFailedLogin(ctx, tx, name, k.timestamp(), func(failed int) (time.Duration, bool) {
		return k.loginLockDuration(failed), failed >= k.maxFailedLogins
	})
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if counted {
		slog.Warn("failed login", "user", name, "failed", failed)
		if t, ok := until.Get(); ok {
			slog.Warn("user temporarily locked after failed logins", "user", name, "failed", failed, "until", t)
		}
	}
	return nil
}

// loginLockDuration is the temporary lock after the failed-th failed login
// in a row: failedLoginLock at maxFailedLogins, doubled for each further
// failure up to maxFailedLoginLock.
func (k *Kernel) loginLockDuration(failed int) time.Duration {
	d := k.failedLoginLock
	for i := 0; i < failed-k.maxFailedLogins && d < k.maxFailedLoginLock; i++ {
		if d > k.maxFailedLoginLock/2 {
			d = k.maxFailedLoginLock // doubling would pass the cap or overflow
		} else {
			d *= 2
		}
	}
	return min(d, k.maxFailedLoginLock)
}

// Succeeded resets the failed logins and ends a temporary lock, without
// the kernel lock; it writes only if there is something to reset.
func (s authStore) Succeeded(ctx context.Context, name string) error {
	k := s.k
	if err := k.requireInit(ctx, k.db); err != nil {
		return err
	}
	return k.repo.ResetFailedLogins(ctx, k.db, name)
}

// Principal is a user signed in to a request.
type Principal = auth.User

// Authenticate signs in a request with the first of the allowed methods
// whose credentials it carries. Without credentials it returns nil;
// invalid credentials return auth.ErrInvalid.
func (k *Kernel) Authenticate(ctx context.Context, r *http.Request, allowed []string) (*Principal, error) {
	return auth.Authenticate(ctx, r, allowed, authStore{k: k})
}
