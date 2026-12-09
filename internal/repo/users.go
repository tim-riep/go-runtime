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

package repo

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/model"
)

// Tables of users.
const (
	TUsers       = model.KernelNamespace + "USERS"
	TUserTenants = model.KernelNamespace + "USER_TENANTS"
	TAPITokens   = model.KernelNamespace + "API_TOKENS"
)

// User is a stored user.
type User struct {
	Name          string                    `json:"name"`
	Status        string                    `json:"status"` // active or locked
	Language      model.Optional[string]    `json:"language"`
	DefaultTenant model.Optional[string]    `json:"defaultTenant"`
	PasswordHash  model.Optional[string]    `json:"-"`
	FailedLogins  int                       `json:"failedLogins"`
	LockedAt      model.Optional[time.Time] `json:"lockedAt"`
	// LockedUntil ends a temporary lock after failed logins; it stays
	// until the next successful login, unlock or new password.
	LockedUntil model.Optional[time.Time] `json:"lockedUntil"`
	CreatedAt   time.Time                 `json:"createdAt"`
	Tenants     []string                  `json:"tenants"`
}

// APIToken is a stored API token.
type APIToken struct {
	ID        string                    `json:"id"`
	User      string                    `json:"user"`
	Label     string                    `json:"label"`
	ExpiresAt model.Optional[time.Time] `json:"expiresAt"`
	Hash      string                    `json:"-"`
	CreatedAt time.Time                 `json:"createdAt"`
}

func optTime(v any) model.Optional[time.Time] {
	if t, ok := v.(time.Time); ok {
		return model.Some(t)
	}
	return model.None[time.Time]()
}

// Users returns the users ordered by name, or the user with the given
// name if name is not empty.
func (r *Repo) Users(ctx context.Context, q dialect.Querier, name string) ([]*User, error) {
	var filter row
	if name != "" {
		filter = row{"USER_NAME": name}
	}
	rows, err := r.selectWhere(ctx, q, TUsers, []string{"USER_NAME", "STATUS", "LANGUAGE", "DEFAULT_TENANT", "PASSWORD_HASH", "FAILED_LOGINS",
		"LOCKED_AT", "LOCKED_UNTIL", "CREATED_AT"}, filter, "USER_NAME")
	if err != nil {
		return nil, err
	}
	var out []*User
	byName := map[string]*User{}
	for _, u := range rows {
		x := &User{Name: str(u["USER_NAME"]), Status: str(u["STATUS"]), Language: opt(u["LANGUAGE"]), DefaultTenant: opt(u["DEFAULT_TENANT"]),
			PasswordHash: opt(u["PASSWORD_HASH"]), FailedLogins: num(u["FAILED_LOGINS"]), LockedAt: optTime(u["LOCKED_AT"]), LockedUntil: optTime(u["LOCKED_UNTIL"]), CreatedAt: tm(u["CREATED_AT"]),
			Tenants: []string{}}
		out = append(out, x)
		byName[x.Name] = x
	}
	tenants, err := r.selectWhere(ctx, q, TUserTenants, []string{"USER_NAME", "TENANT"}, filter, "USER_NAME", "TENANT")
	if err != nil {
		return nil, err
	}
	for _, t := range tenants {
		if u := byName[str(t["USER_NAME"])]; u != nil {
			u.Tenants = append(u.Tenants, str(t["TENANT"]))
		}
	}
	return out, nil
}

// InsertUser stores a new user.
func (r *Repo) InsertUser(ctx context.Context, q dialect.Querier, u *User) error {
	return r.insert(ctx, q, TUsers, row{"USER_NAME": u.Name, "STATUS": u.Status, "LANGUAGE": val(u.Language), "DEFAULT_TENANT": val(u.DefaultTenant),
		"PASSWORD_HASH": val(u.PasswordHash), "FAILED_LOGINS": int64(u.FailedLogins), "LOCKED_AT": optValue(u.LockedAt), "LOCKED_UNTIL": optValue(u.LockedUntil),
		"CREATED_AT": u.CreatedAt})
}

// LockUser locks the row of a user for the rest of the transaction by
// writing it unchanged, before the user is read: PostgreSQL holds the lock
// of the row until the commit, so concurrent changes to one user run one
// after the other and each reads what the one before committed; SQLite
// takes the lock for writing the database. Writing first, not reading,
// keeps two transactions from both reading and then waiting for each
// other. Writing a column that is not part of a key keeps inserts that
// refer to the user, such as sessions, tokens and tenants, from waiting.
// It reports whether the user exists.
func (r *Repo) LockUser(ctx context.Context, q dialect.Querier, name string) (bool, error) {
	if !r.has(TUsers, "") {
		return false, nil
	}
	where, args, err := r.encodeConds(TUsers, row{"USER_NAME": name}, 0, " AND ")
	if err != nil {
		return false, err
	}
	status := r.d.QuoteIdent("STATUS")
	res, err := q.ExecContext(ctx, "UPDATE "+r.d.QuoteIdent(TUsers)+" SET "+status+" = "+status+" WHERE "+where, args...)
	if err != nil {
		return false, fmt.Errorf("writing %s: %w", TUsers, r.d.ClassifyError(err))
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// UpdateUser stores the status, password, administrator lock and defaults
// of a user. It leaves the failed logins and the temporary lock alone:
// RecordFailedLogin and ResetFailedLogins change them, without the kernel
// lock, so that a user read earlier does not write back stale counts.
func (r *Repo) UpdateUser(ctx context.Context, q dialect.Querier, u *User) error {
	values := row{"STATUS": u.Status, "LANGUAGE": val(u.Language), "DEFAULT_TENANT": val(u.DefaultTenant),
		"PASSWORD_HASH": val(u.PasswordHash), "LOCKED_AT": optValue(u.LockedAt)}
	return r.update(ctx, q, TUsers, row{"USER_NAME": u.Name}, values)
}

// RecordFailedLogin counts a failed login of an active user that is not
// temporarily locked at now. The count is incremented in the database, so
// that concurrent failures are all counted. If lockFor reports a lock for
// the new count, the user is locked temporarily until now plus its
// duration. counted is false if no row matched: the user does not exist,
// is locked by an administrator or is temporarily locked, for instance by
// a concurrent failure.
//
// q must be a transaction for the count and the lock to be atomic: it
// keeps the row (PostgreSQL) or the database (SQLite) locked until it
// ends, so that a concurrent failure waits and then sees the lock.
func (r *Repo) RecordFailedLogin(ctx context.Context, q dialect.Querier, name string, now time.Time,
	lockFor func(failed int) (time.Duration, bool)) (failed int, lockedUntil model.Optional[time.Time], counted bool, err error) {
	hasLock := r.has(TUsers, "LOCKED_UNTIL")
	failedDom, err := r.domain(TUsers, "FAILED_LOGINS")
	if err != nil {
		return 0, lockedUntil, false, err
	}
	qi := r.d.QuoteIdent
	stmt := "UPDATE " + qi(TUsers) + " SET " + qi("FAILED_LOGINS") + " = " + qi("FAILED_LOGINS") + " + 1 WHERE " +
		qi("USER_NAME") + " = " + r.d.Placeholder(1) + " AND " + qi("STATUS") + " = " + r.d.Placeholder(2)
	args := []any{name, "active"}
	var untilDom *model.Domain
	if hasLock {
		if untilDom, err = r.domain(TUsers, "LOCKED_UNTIL"); err != nil {
			return 0, lockedUntil, false, err
		}
		n, err := r.d.Encode(untilDom, now)
		if err != nil {
			return 0, lockedUntil, false, err
		}
		args = append(args, n)
		stmt += " AND (" + qi("LOCKED_UNTIL") + " IS NULL OR " + qi("LOCKED_UNTIL") + " <= " + r.d.Placeholder(3) + ")"
	}
	stmt += " RETURNING " + qi("FAILED_LOGINS")
	rows, err := q.QueryContext(ctx, stmt, args...)
	if err != nil {
		return 0, lockedUntil, false, fmt.Errorf("writing %s: %w", TUsers, r.d.ClassifyError(err))
	}
	var raws []any
	for rows.Next() {
		var raw any
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return 0, lockedUntil, false, err
		}
		raws = append(raws, raw)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, lockedUntil, false, fmt.Errorf("writing %s: %w", TUsers, r.d.ClassifyError(err))
	}
	if len(raws) == 0 {
		return 0, lockedUntil, false, nil
	}
	v, err := r.d.Decode(failedDom, raws[0])
	if err != nil {
		return 0, lockedUntil, false, fmt.Errorf("%s.FAILED_LOGINS: %w", TUsers, err)
	}
	failed = num(v)
	if !hasLock || lockFor == nil {
		return failed, lockedUntil, true, nil
	}
	d, lock := lockFor(failed)
	if !lock {
		return failed, lockedUntil, true, nil
	}
	until := now.Add(d)
	u, err := r.d.Encode(untilDom, until)
	if err != nil {
		return 0, lockedUntil, false, err
	}
	if _, err := q.ExecContext(ctx, "UPDATE "+qi(TUsers)+" SET "+qi("LOCKED_UNTIL")+" = "+r.d.Placeholder(1)+" WHERE "+
		qi("USER_NAME")+" = "+r.d.Placeholder(2), u, name); err != nil {
		return 0, lockedUntil, false, fmt.Errorf("writing %s: %w", TUsers, r.d.ClassifyError(err))
	}
	return failed, model.Some(until), true, nil
}

// ResetFailedLogins sets the failed logins of a user to 0 and ends a
// temporary lock. It writes only if there is something to reset. The
// administrator lock is not changed.
func (r *Repo) ResetFailedLogins(ctx context.Context, q dialect.Querier, name string) error {
	qi := r.d.QuoteIdent
	set := qi("FAILED_LOGINS") + " = 0"
	cond := qi("FAILED_LOGINS") + " <> 0"
	// A Repo of a version before 23 has no LOCKED_UNTIL.
	if r.has(TUsers, "LOCKED_UNTIL") {
		set += ", " + qi("LOCKED_UNTIL") + " = NULL"
		cond += " OR " + qi("LOCKED_UNTIL") + " IS NOT NULL"
	}
	if _, err := q.ExecContext(ctx, "UPDATE "+qi(TUsers)+" SET "+set+" WHERE "+qi("USER_NAME")+" = "+r.d.Placeholder(1)+
		" AND ("+cond+")", name); err != nil {
		return fmt.Errorf("writing %s: %w", TUsers, r.d.ClassifyError(err))
	}
	return nil
}

// AddUserTenant allows a user to work in a tenant.
func (r *Repo) AddUserTenant(ctx context.Context, q dialect.Querier, user, tenant string) error {
	return r.insert(ctx, q, TUserTenants, row{"USER_NAME": user, "TENANT": tenant})
}

// RemoveUserTenant takes a tenant from a user.
func (r *Repo) RemoveUserTenant(ctx context.Context, q dialect.Querier, user, tenant string) error {
	return r.deleteWhere(ctx, q, TUserTenants, row{"USER_NAME": user, "TENANT": tenant})
}

// ForgetTenant removes a tenant from all users, before it is deleted.
func (r *Repo) ForgetTenant(ctx context.Context, q dialect.Querier, tenant string) error {
	if !r.has(TUsers, "") {
		return nil
	}
	if err := r.deleteWhere(ctx, q, TUserTenants, row{"TENANT": tenant}); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, "UPDATE "+r.d.QuoteIdent(TUsers)+" SET "+r.d.QuoteIdent("DEFAULT_TENANT")+" = NULL WHERE "+
		r.d.QuoteIdent("DEFAULT_TENANT")+" = "+r.d.Placeholder(1), tenant)
	return err
}

// Tokens returns the API tokens of a user, or of all users for "".
func (r *Repo) Tokens(ctx context.Context, q dialect.Querier, user string) ([]*APIToken, error) {
	var filter row
	if user != "" {
		filter = row{"USER_NAME": user}
	}
	rows, err := r.selectWhere(ctx, q, TAPITokens, []string{"TOKEN_ID", "USER_NAME", "LABEL", "EXPIRES_AT", "TOKEN_HASH", "CREATED_AT"}, filter, "USER_NAME", "CREATED_AT")
	if err != nil {
		return nil, err
	}
	var out []*APIToken
	for _, t := range rows {
		out = append(out, &APIToken{ID: str(t["TOKEN_ID"]), User: str(t["USER_NAME"]), Label: str(t["LABEL"]), ExpiresAt: optTime(t["EXPIRES_AT"]),
			Hash: str(t["TOKEN_HASH"]), CreatedAt: tm(t["CREATED_AT"])})
	}
	return out, nil
}

// Token returns an API token by ID, or nil.
func (r *Repo) Token(ctx context.Context, q dialect.Querier, id string) (*APIToken, error) {
	rows, err := r.selectWhere(ctx, q, TAPITokens, []string{"TOKEN_ID", "USER_NAME", "LABEL", "EXPIRES_AT", "TOKEN_HASH", "CREATED_AT"}, row{"TOKEN_ID": id})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	t := rows[0]
	return &APIToken{ID: str(t["TOKEN_ID"]), User: str(t["USER_NAME"]), Label: str(t["LABEL"]), ExpiresAt: optTime(t["EXPIRES_AT"]),
		Hash: str(t["TOKEN_HASH"]), CreatedAt: tm(t["CREATED_AT"])}, nil
}

// InsertToken stores an API token.
func (r *Repo) InsertToken(ctx context.Context, q dialect.Querier, t *APIToken) error {
	return r.insert(ctx, q, TAPITokens, row{"TOKEN_ID": t.ID, "USER_NAME": t.User, "LABEL": t.Label, "EXPIRES_AT": optValue(t.ExpiresAt),
		"TOKEN_HASH": t.Hash, "CREATED_AT": t.CreatedAt})
}

// DeleteToken removes an API token.
func (r *Repo) DeleteToken(ctx context.Context, q dialect.Querier, id string) error {
	return r.deleteWhere(ctx, q, TAPITokens, row{"TOKEN_ID": id})
}

// encodeConds writes "COL = $n" for the columns of a row, in sorted order,
// starting at placeholder start.
func (r *Repo) encodeConds(table string, values row, start int, sep string) (string, []any, error) {
	cols := slices.Sorted(maps.Keys(values))
	var parts []string
	var args []any
	for _, c := range cols {
		d, err := r.domain(table, c)
		if err != nil {
			return "", nil, err
		}
		v, err := r.d.Encode(d, values[c])
		if err != nil {
			return "", nil, fmt.Errorf("%s.%s: %w", table, c, err)
		}
		args = append(args, v)
		parts = append(parts, r.d.QuoteIdent(c)+" = "+r.d.Placeholder(start+len(args)))
	}
	return strings.Join(parts, sep), args, nil
}

// update sets columns of the rows that match key.
func (r *Repo) update(ctx context.Context, q dialect.Querier, table string, key, values row) error {
	set, args, err := r.encodeConds(table, values, 0, ", ")
	if err != nil {
		return err
	}
	where, wargs, err := r.encodeConds(table, key, len(args), " AND ")
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, "UPDATE "+r.d.QuoteIdent(table)+" SET "+set+" WHERE "+where, append(args, wargs...)...); err != nil {
		return fmt.Errorf("writing %s: %w", table, r.d.ClassifyError(err))
	}
	return nil
}

// deleteWhere deletes the rows that match key.
func (r *Repo) deleteWhere(ctx context.Context, q dialect.Querier, table string, key row) error {
	where, args, err := r.encodeConds(table, key, 0, " AND ")
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx, "DELETE FROM "+r.d.QuoteIdent(table)+" WHERE "+where, args...); err != nil {
		return fmt.Errorf("writing %s: %w", table, r.d.ClassifyError(err))
	}
	return nil
}

// THTTPSessions holds the sessions of browsers.
const THTTPSessions = model.KernelNamespace + "HTTP_SESSIONS"

// WebSession is a session of a browser; only the hash of its ID is kept.
type WebSession struct {
	Hash       string
	User       string
	Tenant     model.Optional[string]
	Language   model.Optional[string]
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// HasWebSessions reports whether the kernel tables have browser sessions.
func (r *Repo) HasWebSessions() bool { return r.has(THTTPSessions, "") }

var webSessionCols = []string{"SESSION_HASH", "USER_NAME", "TENANT", "LANGUAGE", "CREATED_AT", "LAST_SEEN_AT", "EXPIRES_AT"}

func webSession(x row) *WebSession {
	return &WebSession{Hash: str(x["SESSION_HASH"]), User: str(x["USER_NAME"]), Tenant: opt(x["TENANT"]), Language: opt(x["LANGUAGE"]),
		CreatedAt: tm(x["CREATED_AT"]), LastSeenAt: tm(x["LAST_SEEN_AT"]), ExpiresAt: tm(x["EXPIRES_AT"])}
}

// WebSession returns a session by the hash of its ID, or nil.
func (r *Repo) WebSession(ctx context.Context, q dialect.Querier, hash string) (*WebSession, error) {
	if !r.HasWebSessions() {
		return nil, nil
	}
	rows, err := r.selectWhere(ctx, q, THTTPSessions, webSessionCols, row{"SESSION_HASH": hash})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return webSession(rows[0]), nil
}

// WebSessions returns the sessions of a user, or of all users for "".
func (r *Repo) WebSessions(ctx context.Context, q dialect.Querier, user string) ([]*WebSession, error) {
	if !r.HasWebSessions() {
		return nil, nil
	}
	var filter row
	if user != "" {
		filter = row{"USER_NAME": user}
	}
	rows, err := r.selectWhere(ctx, q, THTTPSessions, webSessionCols, filter, "USER_NAME", "CREATED_AT")
	if err != nil {
		return nil, err
	}
	var out []*WebSession
	for _, x := range rows {
		out = append(out, webSession(x))
	}
	return out, nil
}

// InsertWebSession stores a session.
func (r *Repo) InsertWebSession(ctx context.Context, q dialect.Querier, s *WebSession) error {
	return r.insert(ctx, q, THTTPSessions, row{"SESSION_HASH": s.Hash, "USER_NAME": s.User, "TENANT": val(s.Tenant), "LANGUAGE": val(s.Language),
		"CREATED_AT": s.CreatedAt, "LAST_SEEN_AT": s.LastSeenAt, "EXPIRES_AT": s.ExpiresAt})
}

// UpdateWebSession writes the tenant, language and last use of a session.
func (r *Repo) UpdateWebSession(ctx context.Context, q dialect.Querier, s *WebSession) error {
	if err := r.deleteWhere(ctx, q, THTTPSessions, row{"SESSION_HASH": s.Hash}); err != nil {
		return err
	}
	return r.InsertWebSession(ctx, q, s)
}

// DeleteWebSession removes a session.
func (r *Repo) DeleteWebSession(ctx context.Context, q dialect.Querier, hash string) error {
	if !r.HasWebSessions() {
		return nil
	}
	return r.deleteWhere(ctx, q, THTTPSessions, row{"SESSION_HASH": hash})
}

// DeleteWebSessions removes the sessions of a user.
func (r *Repo) DeleteWebSessions(ctx context.Context, q dialect.Querier, user string) error {
	if !r.HasWebSessions() {
		return nil
	}
	return r.deleteWhere(ctx, q, THTTPSessions, row{"USER_NAME": user})
}

// DeleteExpiredWebSessions removes the sessions that expired by now or
// were last used before idleSince.
func (r *Repo) DeleteExpiredWebSessions(ctx context.Context, q dialect.Querier, now, idleSince time.Time) error {
	if !r.HasWebSessions() {
		return nil
	}
	d, err := r.domain(THTTPSessions, "EXPIRES_AT")
	if err != nil {
		return err
	}
	a, err := r.d.Encode(d, now)
	if err != nil {
		return err
	}
	b, err := r.d.Encode(d, idleSince)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, "DELETE FROM "+r.d.QuoteIdent(THTTPSessions)+" WHERE "+r.d.QuoteIdent("EXPIRES_AT")+" <= "+r.d.Placeholder(1)+
		" OR "+r.d.QuoteIdent("LAST_SEEN_AT")+" < "+r.d.Placeholder(2), a, b)
	return err
}
