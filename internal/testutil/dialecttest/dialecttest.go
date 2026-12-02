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

// Package dialecttest holds the checks that every dialect must pass against
// a real database: the layout that a plan creates matches what Expected
// reports, the rows survive layout changes, and the constraints of the new
// layout accept and reject the same values on every database.
package dialecttest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/planner"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
	"github.com/tim-riep/go-runtime/rterr"
)

// Package is the ID of the package that owns the objects of the checks.
const Package model.PackageID = "TRDT"

// Names of the objects used by the checks.
const (
	TableMain   = "/TRDT/MAIN"
	TableParent = "/TRDT/PARENT"
	TableChild  = "/TRDT/CHILD"
)

// Target returns the connection string that the dialect's Open expects for
// a test database, the same way kernel.OpenConfig derives it.
func Target(db testutil.Database) string {
	if rest, ok := strings.CutPrefix(db.DSN, "sqlite:"); ok {
		return strings.TrimPrefix(rest, "//")
	}
	return db.DSN
}

// Env is an open, empty test database of one dialect.
type Env struct {
	T   *testing.T
	D   dialect.Dialect
	DB  *sql.DB
	Ctx context.Context
	// Schema is the schema whose layout the database holds.
	Schema *model.Schema

	seq int
}

// unique appends a comment that makes the text of every statement unique.
// pgx caches prepared statements by their text on each connection, and a
// cached statement keeps the parameter and result types of the layout at
// the time it was prepared, so the same text fails after a column changes
// its type. The checks are about the dialect, not about that cache.
func (e *Env) unique(stmt string) string {
	e.seq++
	return fmt.Sprintf("%s /* %d */", stmt, e.seq)
}

// Open returns an empty database of the dialect and closes it when the
// test ends. The test is skipped if no such database is configured.
func Open(t *testing.T, d dialect.Dialect) *Env {
	t.Helper()
	for _, db := range testutil.Databases(t) {
		if db.Name != d.Name() {
			continue
		}
		target := Target(db)
		if db.Name == "postgres" {
			// A session time zone other than UTC shows conversions that
			// depend on it.
			target += "&timezone=Europe%2FBerlin"
		}
		conn, err := d.Open(target)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return &Env{T: t, D: d, DB: conn, Ctx: context.Background(), Schema: model.NewSchema()}
	}
	t.Skipf("no %s database configured (set %s)", d.Name(), testutil.PostgresEnv)
	return nil
}

// Plan returns the plan from the current schema to want.
func (e *Env) Plan(want *model.Schema) *plan.Plan {
	e.T.Helper()
	p, err := planner.Build(e.D, plan.Upgrade, e.Schema, want, nil)
	if err != nil {
		e.T.Fatalf("planning: %v", err)
	}
	return p
}

// Apply runs the plan to want in one DDL transaction as the kernel does and
// returns the classified error. On success want becomes the current schema.
func (e *Env) Apply(want *model.Schema) error {
	e.T.Helper()
	p := e.Plan(want)
	err := e.D.Transact(e.Ctx, e.DB, dialect.TxOptions{DDL: true}, func(tx *sql.Tx) error {
		for _, s := range p.Steps {
			for _, stmt := range s.Statements {
				if _, err := tx.ExecContext(e.Ctx, stmt); err != nil {
					return fmt.Errorf("%s: %w", stmt, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return e.D.ClassifyError(err)
	}
	e.Schema = want
	return nil
}

// MustApply applies want, fails the test on errors and checks the catalog.
func (e *Env) MustApply(want *model.Schema) {
	e.T.Helper()
	if err := e.Apply(want); err != nil {
		e.T.Fatalf("applying: %v", err)
	}
	e.AssertCatalog()
}

// AssertCatalog checks that the database holds exactly the layout that
// Expected reports for the current schema: no table, column, key or
// constraint more or less.
func (e *Env) AssertCatalog() {
	e.T.Helper()
	got, err := e.D.Introspect(e.Ctx, e.DB)
	if err != nil {
		e.T.Fatal(err)
	}
	want := e.D.Expected(e.Schema.Physical())
	normalize(got)
	normalize(want)
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		e.T.Fatalf("catalog differs\ngot:  %s\nwant: %s", g, w)
	}
}

func normalize(c *dialect.Catalog) {
	for _, t := range c.Tables {
		slices.SortFunc(t.ForeignKeys, func(a, b dialect.CatalogForeignKey) int { return strings.Compare(a.Key(), b.Key()) })
		if len(t.ForeignKeys) == 0 {
			t.ForeignKeys = nil
		}
	}
}

// Domain returns the domain of a column of the current layout.
func (e *Env) Domain(table, column string) *model.Domain {
	e.T.Helper()
	p := e.Schema.Physical()
	t := p.Tables[table]
	if t == nil || t.Field(column) == nil {
		e.T.Fatalf("no column %s.%s", table, column)
	}
	return p.Domain(t.Field(column))
}

// Insert inserts a row given as column/value pairs. Values are encoded with
// the dialect, so they pass the checks of Encode first.
func (e *Env) Insert(table string, pairs ...any) error {
	e.T.Helper()
	var cols, binds []string
	var args []any
	for i := 0; i < len(pairs); i += 2 {
		col := pairs[i].(string)
		v, err := e.D.Encode(e.Domain(table, col), pairs[i+1])
		if err != nil {
			return err
		}
		cols = append(cols, e.D.QuoteIdent(col))
		args = append(args, v)
		binds = append(binds, e.D.Placeholder(len(args)))
	}
	_, err := e.DB.ExecContext(e.Ctx, e.unique("INSERT INTO "+e.D.QuoteIdent(table)+" ("+strings.Join(cols, ", ")+") VALUES ("+strings.Join(binds, ", ")+")"), args...)
	return e.D.ClassifyError(err)
}

// MustInsert inserts a row and fails the test on errors.
func (e *Env) MustInsert(table string, pairs ...any) {
	e.T.Helper()
	if err := e.Insert(table, pairs...); err != nil {
		e.T.Fatalf("inserting into %s %v: %v", table, pairs, err)
	}
}

// Exec runs a raw statement, bypassing Encode, and returns the classified
// error.
func (e *Env) Exec(stmt string, args ...any) error {
	_, err := e.DB.ExecContext(e.Ctx, e.unique(stmt), args...)
	return e.D.ClassifyError(err)
}

// Rows reads the columns of all rows ordered by the first column and
// returns them in canonical text form: "<null>" for null, the bytes of a
// BLOB as string.
func (e *Env) Rows(table string, cols ...string) [][]string {
	e.T.Helper()
	q := make([]string, len(cols))
	for i, c := range cols {
		q[i] = e.D.QuoteIdent(c)
	}
	rows, err := e.DB.QueryContext(e.Ctx, e.unique("SELECT "+strings.Join(q, ", ")+" FROM "+e.D.QuoteIdent(table)+" ORDER BY "+q[0]))
	if err != nil {
		e.T.Fatal(err)
	}
	defer rows.Close()
	var out [][]string
	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			e.T.Fatal(err)
		}
		row := make([]string, len(cols))
		for i, c := range cols {
			row[i] = e.text(e.Domain(table, c), raw[i])
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		e.T.Fatal(err)
	}
	return out
}

// Null is the text of null in the result of Rows.
const Null = "<null>"

func (e *Env) text(d *model.Domain, raw any) string {
	e.T.Helper()
	v, err := e.D.Decode(d, raw)
	if err != nil {
		e.T.Fatal(err)
	}
	if v == nil {
		return Null
	}
	if d.Type == model.Blob {
		return "blob:" + string(v.([]byte))
	}
	s, err := dialect.Canonicalize(d, v)
	if err != nil {
		e.T.Fatal(err)
	}
	return s
}

// AssertRows compares the result of Rows with want.
func (e *Env) AssertRows(want [][]string, table string, cols ...string) {
	e.T.Helper()
	got := e.Rows(table, cols...)
	if !reflect.DeepEqual(got, want) {
		e.T.Fatalf("rows of %s %v:\ngot  %q\nwant %q", table, cols, got, want)
	}
}

// AssertViolation checks that err is a constraint violation of the kind.
func (e *Env) AssertViolation(err error, kind rterr.ViolationKind) {
	e.T.Helper()
	var cv *rterr.ConstraintViolation
	if !errors.As(err, &cv) {
		e.T.Fatalf("got %v (%T), want a %s violation", err, err, kind)
	}
	if cv.Kind != kind {
		e.T.Fatalf("got a %s violation, want %s: %v", cv.Kind, kind, err)
	}
}

// Schema builds a schema from domains and tables, all owned by Package.
func Schema(domains []*model.Domain, tables ...*model.Table) *model.Schema {
	s := model.NewSchema()
	for _, d := range domains {
		if d.Owner == "" {
			d.Owner = Package
		}
		s.Domains[d.Name] = d
	}
	for _, t := range tables {
		t.Owner = Package
		if t.DataClass == "" {
			t.DataClass = model.Application
		}
		for i := range t.Fields {
			f := &t.Fields[i]
			f.Owner, f.Origin = Package, model.OriginTable
			if f.LocalName == "" {
				f.LocalName = f.Name
			}
		}
		for i := range t.ForeignKeys {
			t.ForeignKeys[i].Owner, t.ForeignKeys[i].Origin = Package, model.OriginTable
		}
		s.Tables[t.Name] = t
	}
	return s
}

// Dom returns a domain named /TRDT/<name>.
func Dom(name string, typ model.BaseType, length, decimals int) *model.Domain {
	return &model.Domain{Name: "/TRDT/" + name, Type: typ, Length: length, Decimals: decimals}
}

// Field returns a field of the domain /TRDT/<domain>.
func Field(name, domain string) model.Field {
	return model.Field{Name: name, Domain: "/TRDT/" + domain}
}

// NotNull returns a NOT NULL field of the domain /TRDT/<domain>.
func NotNull(name, domain string) model.Field {
	f := Field(name, domain)
	f.NotNull = true
	return f
}

// WithDefault returns f with a declared default.
func WithDefault(f model.Field, def model.Default) model.Field {
	f.Default = def
	return f
}

// Table returns a table with the given key and fields.
func Table(name string, key []string, fields ...model.Field) *model.Table {
	return &model.Table{Name: name, PrimaryKey: key, Fields: fields}
}

// FK returns a foreign key with the columns given as field/reference pairs.
func FK(name, target string, pairs ...string) model.ForeignKey {
	fk := model.ForeignKey{Name: name, Target: target}
	for i := 0; i < len(pairs); i += 2 {
		fk.Columns = append(fk.Columns, model.ColumnPair{Field: pairs[i], References: pairs[i+1]})
	}
	return fk
}
