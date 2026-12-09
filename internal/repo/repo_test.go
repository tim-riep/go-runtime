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

package repo_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/dialect/postgres"
	"github.com/tim-riep/go-runtime/dialect/sqlite"
	"github.com/tim-riep/go-runtime/internal/diff"
	"github.com/tim-riep/go-runtime/internal/kernelschema"
	"github.com/tim-riep/go-runtime/internal/repo"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

func TestMain(m *testing.M) {
	testutil.LimitParallel()
	os.Exit(m.Run())
}

// env is an initialized database with packages installed by the kernel,
// and a repository on the same connection pool.
type env struct {
	t   *testing.T
	ctx context.Context
	d   dialect.Dialect
	db  *sql.DB
	r   *repo.Repo
}

// forEachDB runs fn against a fresh database of every available dialect
// in which the kernel installed pkgs.
func forEachDB(t *testing.T, pkgs func(t *testing.T) []*model.Package, fn func(e *env)) {
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			k, err := kernel.Open(ctx, db.DSN)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { k.Close() })
			if _, err := k.Init(ctx, kernel.Options{}); err != nil {
				t.Fatal(err)
			}
			if _, err := k.Languages().Add(ctx, "de", ""); err != nil {
				t.Fatal(err)
			}
			if p := pkgs(t); len(p) > 0 {
				if _, err := k.Install(ctx, p, kernel.Options{}); err != nil {
					t.Fatal(err)
				}
			}
			var d dialect.Dialect = sqlite.New()
			if db.Name == "postgres" {
				d = postgres.New()
			}
			fn(&env{t: t, ctx: ctx, d: d, db: k.DB(), r: repo.New(d)})
		})
	}
}

func (e *env) load() *model.Schema {
	e.t.Helper()
	s, err := e.r.Load(e.ctx, e.db)
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// write writes s in a DDL transaction, as the kernel does.
func (e *env) write(s *model.Schema) {
	e.t.Helper()
	err := e.d.Transact(e.ctx, e.db, dialect.TxOptions{DDL: true}, func(tx *sql.Tx) error {
		for _, r := range s.SortedAssetRepositories() {
			for _, p := range r.Paths() {
				for _, c := range r.Entries[p].Contents() {
					if err := e.r.StoreContent(e.ctx, tx, c); err != nil {
						return err
					}
				}
			}
		}
		return e.r.Write(e.ctx, tx, s)
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func examples(t *testing.T) []*model.Package {
	return []*model.Package{testutil.Example(t, "TRDEMOFIN"), testutil.Example(t, "TRDEMOORDER")}
}

// families returns the JSON of the object families that the repository
// stores, by family.
func families(t *testing.T, s *model.Schema) map[string]string {
	t.Helper()
	out := map[string]string{}
	for name, v := range map[string]any{
		"domains": s.Domains, "data elements": s.DataElements, "tables": s.Tables, "structures": s.Structures,
		"array types": s.ArrayTypes, "extensions": s.SortedExtensions(), "services": s.Services, "roles": s.Roles,
		"authorization objects": s.AuthorizationObjects, "extension points": s.ExtensionPoints,
		"implementations": s.Implementations, "number ranges": s.NumberRanges, "business objects": s.BusinessObjects,
		"asset repositories": s.SortedAssetRepositories(), "object types": s.ObjectTypes, "objects": s.Objects,
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = string(b)
	}
	return out
}

// TestRoundtrip writes a loaded repository back and loads it again: nothing
// may change, also when it is written twice.
func TestRoundtrip(t *testing.T) {
	t.Parallel()
	forEachDB(t, examples, func(e *env) {
		s1 := e.load()
		if s1.Tables["/TRDEMOFIN/COMPANIES"] == nil || s1.Packages["TRDEMOORDER"] == nil || s1.Packages["TRBASE"] == nil {
			e.t.Fatalf("packages missing: %v", s1.PackageIDs())
		}
		e.write(s1)
		s2 := e.load()
		if changes := diff.Diff(s1, s2); len(changes) != 0 {
			e.t.Errorf("changes after writing: %v", changes)
		}
		if changes := diff.Diff(s2, s1); len(changes) != 0 {
			e.t.Errorf("changes after writing, reversed: %v", changes)
		}
		f1, f2 := families(e.t, s1), families(e.t, s2)
		for name := range f1 {
			if f1[name] != f2[name] {
				e.t.Errorf("%s differ after writing:\n%s\n%s", name, f1[name], f2[name])
			}
		}
		for _, id := range s1.PackageIDs() {
			p1, p2 := s1.Packages[id], s2.Packages[id]
			m1, _ := json.Marshal(p1.Manifest)
			var m2 []byte
			if p2 != nil {
				m2, _ = json.Marshal(p2.Manifest)
			}
			if p2 == nil || string(m1) != string(m2) || !p1.InstalledAt.Equal(p2.InstalledAt) || !p1.UpdatedAt.Equal(p2.UpdatedAt) {
				e.t.Errorf("package %s: %+v, read back %+v", id, p1, p2)
			}
		}

		e.write(s2)
		s3 := e.load()
		if f3 := families(e.t, s3); !mapsEqual(f2, f3) {
			e.t.Error("writing twice changes the repository")
		}
	})
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// nullPackage writes a package whose descriptions, defaults and texts are
// absent, null or "".
func nullPackage(t *testing.T) []*model.Package {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "TRREPOTEST")
	w := func(rel, doc string) { testutil.WriteFile(t, dir, rel, []byte(doc)) }
	w("manifest.json", `{"id":"TRREPOTEST","version":"1.0.0"}`)
	w("schema/domains/ID.json", `{"name":"/TRREPOTEST/ID","type":"INT4"}`)
	w("schema/domains/NO_DESC.json", `{"name":"/TRREPOTEST/NO_DESC","type":"CHAR","length":5}`)
	w("schema/domains/EMPTY_DESC.json", `{"name":"/TRREPOTEST/EMPTY_DESC","type":"CHAR","length":5,"description":""}`)
	w("schema/domains/NULL_DEFAULT.json", `{"name":"/TRREPOTEST/NULL_DEFAULT","type":"INT4","default":null}`)
	w("schema/domains/EMPTY_DEFAULT.json", `{"name":"/TRREPOTEST/EMPTY_DEFAULT","type":"STRING","default":"","allowEmpty":true}`)
	w("schema/domains/STRICT.json", `{"name":"/TRREPOTEST/STRICT","type":"STRING","allowEmpty":false}`)
	w("schema/data-elements/NO_DESC.json", `{"name":"/TRREPOTEST/NO_DESC","domain":"/TRREPOTEST/NO_DESC",
		"texts":{"en":{"short":"S","medium":"M","long":"L","heading":"H"}}}`)
	w("schema/data-elements/EMPTY_DESC.json", `{"name":"/TRREPOTEST/EMPTY_DESC","domain":"/TRREPOTEST/NO_DESC",
		"texts":{"en":{"short":"S","medium":"M","long":"L","heading":"H","description":""}}}`)
	w("schema/tables/VALUES.json", `{"name":"/TRREPOTEST/VALUES","tenantSpecific":false,"dataClass":"configuration",
		"fields":[
			{"name":"ID","domain":"/TRREPOTEST/ID"},
			{"name":"NO_DESC","domain":"/TRREPOTEST/NO_DESC"},
			{"name":"EMPTY_DESC","domain":"/TRREPOTEST/NO_DESC","description":""},
			{"name":"D_NULL","domain":"/TRREPOTEST/NO_DESC","default":null},
			{"name":"D_EMPTY","domain":"/TRREPOTEST/NO_DESC","default":""},
			{"name":"D_VALUE","domain":"/TRREPOTEST/NO_DESC","default":"x"},
			{"name":"D_DOMAIN","domain":"/TRREPOTEST/NULL_DEFAULT"},
			{"name":"BY_ELEMENT","dataElement":"/TRREPOTEST/EMPTY_DESC"}],
		"primaryKey":["ID"]}`)
	return []*model.Package{testutil.LoadDir(t, dir)}
}

// TestNullAndEmpty checks that none, null and "" come back unchanged.
func TestNullAndEmpty(t *testing.T) {
	t.Parallel()
	forEachDB(t, nullPackage, func(e *env) {
		for round := range 2 {
			s := e.load()
			check := func(what string, got, want any) {
				e.t.Helper()
				if got != want {
					e.t.Errorf("round %d, %s: %#v, want %#v", round, what, got, want)
				}
			}
			check("domain without description", s.Domains["/TRREPOTEST/NO_DESC"].Description, model.None[string]())
			check("domain with description \"\"", s.Domains["/TRREPOTEST/EMPTY_DESC"].Description, model.Some(""))
			check("domain without default", s.Domains["/TRREPOTEST/NO_DESC"].Default, model.NoDefault())
			check("domain default null", s.Domains["/TRREPOTEST/NULL_DEFAULT"].Default, model.NullDefault())
			check("domain default \"\"", s.Domains["/TRREPOTEST/EMPTY_DEFAULT"].Default, model.ValueDefault(""))
			check("allowEmpty absent", s.Domains["/TRREPOTEST/NO_DESC"].AllowEmpty, model.None[bool]())
			check("allowEmpty true", s.Domains["/TRREPOTEST/EMPTY_DEFAULT"].AllowEmpty, model.Some(true))
			check("allowEmpty false", s.Domains["/TRREPOTEST/STRICT"].AllowEmpty, model.Some(false))
			check("text without description", s.DataElements["/TRREPOTEST/NO_DESC"].Texts["en"].Description, model.None[string]())
			check("text with description \"\"", s.DataElements["/TRREPOTEST/EMPTY_DESC"].Texts["en"].Description, model.Some(""))

			tbl := s.Tables["/TRREPOTEST/VALUES"]
			check("table description", tbl.Description, model.None[string]())
			for name, want := range map[string]model.Default{
				"NO_DESC": model.NoDefault(), "D_NULL": model.NullDefault(), "D_EMPTY": model.ValueDefault(""),
				"D_VALUE": model.ValueDefault("x"), "D_DOMAIN": model.NoDefault(),
			} {
				check("default of "+name, tbl.Field(name).Default, want)
			}
			check("field without description", tbl.Field("NO_DESC").Description, model.None[string]())
			check("field with description \"\"", tbl.Field("EMPTY_DESC").Description, model.Some(""))
			check("field by data element", tbl.Field("BY_ELEMENT").DataElement, model.Some("/TRREPOTEST/EMPTY_DESC"))
			check("domain of a field by data element", tbl.Field("BY_ELEMENT").Domain, "")

			phys := s.Physical().Tables["/TRREPOTEST/VALUES"]
			check("resolved domain default null", phys.Field("D_DOMAIN").ResolvedDefault, model.NullDefault())
			check("resolved no default", phys.Field("NO_DESC").ResolvedDefault, model.NoDefault())
			e.write(s)
		}
	})
}

func none(t *testing.T) []*model.Package { return nil }

func TestLog(t *testing.T) {
	t.Parallel()
	forEachDB(t, none, func(e *env) {
		before, err := e.r.ReadLog(e.ctx, e.db)
		if err != nil {
			e.t.Fatal(err)
		}
		at := time.Date(2030, 1, 2, 3, 4, 5, 123456000, time.UTC)
		entries := []*repo.LogEntry{
			{Operation: "INSTALL", Target: model.None[string](), StartedAt: at, FinishedAt: at.Add(time.Second), Status: repo.StatusSuccess,
				Message: model.None[string](),
				Packages: []repo.LogPackage{{ID: "TRA", From: model.None[string](), To: model.Some("1.0.0")},
					{ID: "TRB", From: model.Some(""), To: model.None[string]()}},
				Statements: []repo.LogStatement{{SQL: "CREATE TABLE b", Destructive: false}, {SQL: "DROP TABLE a", Destructive: true},
					{SQL: "SELECT 'x'"}}},
			{ID: repo.NewID(), Operation: "TENANT_DELETE", Target: model.Some(""), StartedAt: at.Add(time.Minute), FinishedAt: at.Add(time.Minute),
				Status: repo.StatusFailed, Message: model.Some("")},
		}
		for _, le := range entries {
			if err := e.r.WriteLog(e.ctx, e.db, le); err != nil {
				e.t.Fatal(err)
			}
		}
		if entries[0].ID == "" {
			e.t.Fatal("no ID assigned")
		}
		got, err := e.r.ReadLog(e.ctx, e.db)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(got) != len(before)+2 {
			e.t.Fatalf("%d entries, want %d", len(got), len(before)+2)
		}
		// Newest first.
		for i, want := range []*repo.LogEntry{entries[1], entries[0]} {
			g := got[i]
			if g.ID != want.ID || g.Operation != want.Operation || g.Target != want.Target || g.Message != want.Message ||
				g.Status != want.Status || !g.StartedAt.Equal(want.StartedAt) || !g.FinishedAt.Equal(want.FinishedAt) {
				e.t.Errorf("entry %d: %+v, want %+v", i, g, want)
			}
			if !slices.Equal(g.Packages, want.Packages) || !slices.Equal(g.Statements, want.Statements) {
				e.t.Errorf("entry %d: packages %+v statements %+v, want %+v %+v", i, g.Packages, g.Statements, want.Packages, want.Statements)
			}
		}
	})
}

func TestTenants(t *testing.T) {
	t.Parallel()
	forEachDB(t, none, func(e *env) {
		at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
		for _, tn := range []repo.Tenant{{ID: "B", Description: model.Some(""), CreatedAt: at}, {ID: "A", CreatedAt: at}} {
			if err := e.r.InsertTenant(e.ctx, e.db, tn); err != nil {
				e.t.Fatal(err)
			}
		}
		if err := e.r.InsertTenant(e.ctx, e.db, repo.Tenant{ID: "A", CreatedAt: at}); err == nil {
			e.t.Error("duplicate tenant accepted")
		}
		got, err := e.r.Tenants(e.ctx, e.db)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(got) != 2 || got[0].ID != "A" || got[0].Description.Valid() || got[1].Description != model.Some("") || !got[1].CreatedAt.Equal(at) {
			e.t.Errorf("tenants %+v", got)
		}
	})
}

func TestVersionsAndNames(t *testing.T) {
	t.Parallel()
	forEachDB(t, examples, func(e *env) {
		v, err := e.r.KernelVersion(e.ctx, e.db)
		if err != nil || v != kernelschema.Latest() {
			e.t.Fatalf("version %d, %v; want %d", v, err, kernelschema.Latest())
		}
		if err := e.r.AddMigration(e.ctx, e.db, v+1, time.Now().Truncate(time.Microsecond)); err != nil {
			e.t.Fatal(err)
		}
		if v2, err := e.r.KernelVersion(e.ctx, e.db); err != nil || v2 != v+1 {
			e.t.Errorf("version after migration %d, %v", v2, err)
		}
		problems, err := e.r.CheckGeneratedNames(e.ctx, e.db)
		if err != nil || len(problems) != 0 {
			e.t.Errorf("generated names: %v, %v", problems, err)
		}
	})
	for _, db := range testutil.Databases(t) {
		d := dialect.Dialect(sqlite.New())
		if db.Name == "postgres" {
			d = postgres.New()
		}
		conn, err := d.Open(target(db))
		if err != nil {
			t.Fatal(err)
		}
		v, err := repo.New(d).KernelVersion(context.Background(), conn)
		conn.Close()
		if err != nil || v != 0 {
			t.Errorf("%s: version of an empty database %d, %v", db.Name, v, err)
		}
	}
}

func target(db testutil.Database) string {
	if db.Name == "sqlite" {
		return db.DSN[len("sqlite:"):]
	}
	return db.DSN
}

func TestNewID(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	prev := ""
	seen := map[string]bool{}
	for range 10000 {
		id := repo.NewID()
		if !pattern.MatchString(id) {
			t.Fatalf("%s is no version 7 UUID", id)
		}
		if id <= prev {
			t.Fatalf("%s does not follow %s", id, prev)
		}
		if seen[id] {
			t.Fatalf("%s repeated", id)
		}
		seen[id] = true
		prev = id
	}
}

// TestRecordFailedLogin counts failed logins concurrently on the pool,
// each in a transaction of its own and without the kernel lock: no
// increment is lost, and a lock stops further counting.
func TestRecordFailedLogin(t *testing.T) {
	t.Parallel()
	forEachDB(t, none, func(e *env) {
		at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
		for _, u := range []*repo.User{{Name: "anna", Status: "active"}, {Name: "bert", Status: "active"}, {Name: "carl", Status: "locked", LockedAt: model.Some(at)}} {
			u.CreatedAt = at
			if err := e.r.InsertUser(e.ctx, e.db, u); err != nil {
				e.t.Fatal(err)
			}
		}
		type result struct {
			failed  int
			until   model.Optional[time.Time]
			counted bool
			err     error
		}
		record := func(name string, now time.Time, threshold int, lock time.Duration) result {
			tx, err := e.db.BeginTx(e.ctx, nil)
			if err != nil {
				return result{err: err}
			}
			failed, until, counted, err := e.r.RecordFailedLogin(e.ctx, tx, name, now, func(failed int) (time.Duration, bool) {
				return lock, failed >= threshold
			})
			if err != nil {
				_ = tx.Rollback()
				return result{err: err}
			}
			return result{failed, until, counted, tx.Commit()}
		}
		concurrently := func(n int, name string, now time.Time, threshold int, lock time.Duration) []result {
			out := make([]result, n)
			var wg sync.WaitGroup
			for i := range n {
				wg.Go(func() { out[i] = record(name, now, threshold, lock) })
			}
			wg.Wait()
			for _, r := range out {
				if r.err != nil {
					e.t.Fatal(r.err)
				}
			}
			return out
		}
		stored := func(name string) *repo.User {
			e.t.Helper()
			list, err := e.r.Users(e.ctx, e.db, name)
			if err != nil || len(list) != 1 {
				e.t.Fatalf("user %s: %v %v", name, list, err)
			}
			return list[0]
		}

		// Every increment counts and returns its own count.
		var counts []int
		for _, r := range concurrently(50, "anna", at, 1000, time.Minute) {
			if !r.counted || r.until.Valid() {
				e.t.Fatalf("result %+v", r)
			}
			counts = append(counts, r.failed)
		}
		slices.Sort(counts)
		for i, c := range counts {
			if c != i+1 {
				e.t.Fatalf("counts %v, want 1..50", counts)
			}
		}
		if u := stored("anna"); u.FailedLogins != 50 || u.LockedUntil.Valid() {
			e.t.Fatalf("anna: %+v", u)
		}

		// At the threshold the user is locked; later failures do not count.
		n := 0
		for _, r := range concurrently(20, "bert", at, 5, time.Minute) {
			if r.counted {
				n++
				if r.failed == 5 && r.until != model.Some(at.Add(time.Minute)) || r.failed < 5 && r.until.Valid() || r.failed > 5 {
					e.t.Errorf("result %+v", r)
				}
			}
		}
		if n != 5 {
			e.t.Errorf("%d failures counted, want 5", n)
		}
		if u := stored("bert"); u.FailedLogins != 5 || u.LockedUntil != model.Some(at.Add(time.Minute)) {
			e.t.Fatalf("bert: %+v", u)
		}
		// When the lock has ended, a failure counts again.
		if r := record("bert", at.Add(time.Minute), 5, 2*time.Minute); r.err != nil || !r.counted || r.failed != 6 || r.until != model.Some(at.Add(3*time.Minute)) {
			e.t.Errorf("after the lock: %+v", r)
		}

		// Users locked by an administrator and unknown users do not count.
		for _, name := range []string{"carl", "nobody"} {
			if r := record(name, at, 5, time.Minute); r.err != nil || r.counted {
				e.t.Errorf("%s: %+v", name, r)
			}
		}
		if u := stored("carl"); u.FailedLogins != 0 || u.Status != "locked" {
			e.t.Errorf("carl: %+v", u)
		}

		// ResetFailedLogins clears the counter and writes NULL, not "", as
		// the end of the lock; the administrator lock stays.
		for _, name := range []string{"bert", "carl"} {
			if err := e.r.ResetFailedLogins(e.ctx, e.db, name); err != nil {
				e.t.Fatal(err)
			}
		}
		if u := stored("bert"); u.FailedLogins != 0 || u.LockedUntil.Valid() || u.Status != "active" {
			e.t.Errorf("bert after the reset: %+v", u)
		}
		if u := stored("carl"); u.Status != "locked" || !u.LockedAt.Valid() {
			e.t.Errorf("carl after the reset: %+v", u)
		}
		var isNull bool
		if err := e.db.QueryRowContext(e.ctx, `SELECT "LOCKED_UNTIL" IS NULL FROM "/RT/USERS" WHERE "USER_NAME" = 'bert'`).Scan(&isNull); err != nil || !isNull {
			e.t.Errorf("LOCKED_UNTIL after the reset: null %v, %v", isNull, err)
		}
	})
}

// TestLockUser locks the row of a user by writing it unchanged: it reports
// whether the user exists and leaves every field as it was, with absent
// values still absent and not "".
func TestLockUser(t *testing.T) {
	t.Parallel()
	forEachDB(t, none, func(e *env) {
		at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
		if err := e.r.InsertUser(e.ctx, e.db, &repo.User{Name: "anna", Status: "active", PasswordHash: model.Some("h"), CreatedAt: at}); err != nil {
			e.t.Fatal(err)
		}
		before, err := e.r.Users(e.ctx, e.db, "anna")
		if err != nil || len(before) != 1 {
			e.t.Fatalf("users %v %v", before, err)
		}
		for name, want := range map[string]bool{"anna": true, "nobody": false} {
			err := e.d.Transact(e.ctx, e.db, dialect.TxOptions{}, func(tx *sql.Tx) error {
				ok, err := e.r.LockUser(e.ctx, tx, name)
				if err == nil && ok != want {
					e.t.Errorf("LockUser(%s) = %v, want %v", name, ok, want)
				}
				return err
			})
			if err != nil {
				e.t.Fatal(err)
			}
		}
		after, err := e.r.Users(e.ctx, e.db, "anna")
		if err != nil || len(after) != 1 {
			e.t.Fatalf("users %v %v", after, err)
		}
		u := after[0]
		if u.Language.Valid() || u.DefaultTenant.Valid() || u.LockedAt.Valid() || u.LockedUntil.Valid() {
			e.t.Errorf("absent values changed: %+v", u)
		}
		b, _ := json.Marshal(before[0])
		a, _ := json.Marshal(u)
		if string(a) != string(b) {
			e.t.Errorf("user changed:\n%s\n%s", b, a)
		}
	})
}

// TestNextAuthGenerationFirstInsert starts the counter of authorization
// changes in an empty table. Under PostgreSQL two transactions do that
// concurrently: the second waits for the first and then increases its row
// instead of failing on the key.
func TestNextAuthGenerationFirstInsert(t *testing.T) {
	t.Parallel()
	forEachDB(t, none, func(e *env) {
		at := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
		clear := func() {
			e.t.Helper()
			if _, err := e.db.ExecContext(e.ctx, `DELETE FROM "/RT/AUTH_GENERATION"`); err != nil {
				e.t.Fatal(err)
			}
		}
		generation := func() int64 {
			e.t.Helper()
			g, err := e.r.AuthGeneration(e.ctx, e.db)
			if err != nil {
				e.t.Fatal(err)
			}
			return g
		}
		clear()
		for want := int64(1); want <= 2; want++ {
			if err := e.r.NextAuthGeneration(e.ctx, e.db, at); err != nil {
				e.t.Fatal(err)
			}
			if g := generation(); g != want {
				e.t.Fatalf("generation %d, want %d", g, want)
			}
		}
		if e.d.Name() != "postgres" {
			return
		}

		clear()
		tx1, err := e.db.BeginTx(e.ctx, nil)
		if err != nil {
			e.t.Fatal(err)
		}
		defer tx1.Rollback()
		var pid int
		if err := tx1.QueryRowContext(e.ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			e.t.Fatal(err)
		}
		if err := e.r.NextAuthGeneration(e.ctx, tx1, at); err != nil {
			e.t.Fatal(err)
		}
		tx2, err := e.db.BeginTx(e.ctx, nil)
		if err != nil {
			e.t.Fatal(err)
		}
		defer tx2.Rollback()
		done := make(chan error, 1)
		go func() { done <- e.r.NextAuthGeneration(e.ctx, tx2, at) }()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var waiting int
			if err := e.db.QueryRowContext(e.ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, pid).Scan(&waiting); err != nil {
				e.t.Fatal(err)
			}
			if waiting > 0 {
				break
			}
			select {
			case err := <-done:
				e.t.Fatalf("the second transaction did not wait for the first: %v", err)
			default:
			}
			if time.Now().After(deadline) {
				e.t.Fatal("the second transaction did not block")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := tx1.Commit(); err != nil {
			e.t.Fatal(err)
		}
		if err := <-done; err != nil {
			e.t.Fatalf("second first change: %v", err)
		}
		if err := tx2.Commit(); err != nil {
			e.t.Fatal(err)
		}
		if g := generation(); g != 2 {
			e.t.Errorf("generation %d, want 2", g)
		}
	})
}
