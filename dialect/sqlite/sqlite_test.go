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

package sqlite

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/model"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/testutil/dialecttest"
)

func TestMain(m *testing.M) {
	testutil.LimitParallel()
	os.Exit(m.Run())
}

func TestShared(t *testing.T) {
	dialecttest.Run(t, New())
}

func TestColumnTypes(t *testing.T) {
	d := New()
	for typ, want := range map[model.BaseType]string{
		model.Char: "TEXT", model.String: "TEXT", model.Int4: "INTEGER", model.Int8: "INTEGER", model.Dec: "INTEGER",
		model.Date: "TEXT", model.Timestamp: "TEXT", model.Bool: "INTEGER", model.UUID: "TEXT", model.Blob: "BLOB",
	} {
		if got := d.ColumnType(&model.Domain{Type: typ}); got != want {
			t.Errorf("%s: %s, want %s", typ, got, want)
		}
	}
}

// TestIntegerKeyType checks that only the sole key column of an integer
// type is declared INT, so that it is no alias of the rowid.
func TestIntegerKeyType(t *testing.T) {
	d := New()
	field := func(name, dom string) model.Field { return model.Field{Name: name, Domain: dom} }
	s := model.NewSchema()
	for _, dom := range []*model.Domain{
		{Name: "/TRDT/I4", Type: model.Int4}, {Name: "/TRDT/C3", Type: model.Char, Length: 3},
		{Name: model.TenantDomain, Type: model.Char, Length: 16},
	} {
		s.Domains[dom.Name] = dom
	}
	s.Tables["/TRDT/SINGLE"] = &model.Table{Name: "/TRDT/SINGLE", PrimaryKey: []string{"ID"},
		Fields: []model.Field{field("ID", "/TRDT/I4"), field("NUM", "/TRDT/I4")}}
	s.Tables["/TRDT/COMPOSITE"] = &model.Table{Name: "/TRDT/COMPOSITE", PrimaryKey: []string{"ID", "SUB"},
		Fields: []model.Field{field("ID", "/TRDT/I4"), field("SUB", "/TRDT/I4")}}
	s.Tables["/TRDT/TEXT"] = &model.Table{Name: "/TRDT/TEXT", PrimaryKey: []string{"ID"},
		Fields: []model.Field{field("ID", "/TRDT/C3")}}
	s.Tables["/TRDT/TENANT"] = &model.Table{Name: "/TRDT/TENANT", PrimaryKey: []string{"ID"}, TenantSpecific: true,
		Fields: []model.Field{field("ID", "/TRDT/I4")}}
	p := s.Physical()
	exp := d.Expected(p)
	for _, c := range []struct{ table, column, want string }{
		{"/TRDT/SINGLE", "ID", "INT"}, {"/TRDT/SINGLE", "NUM", "INTEGER"},
		{"/TRDT/COMPOSITE", "ID", "INTEGER"}, {"/TRDT/COMPOSITE", "SUB", "INTEGER"},
		{"/TRDT/TEXT", "ID", "TEXT"}, {"/TRDT/TENANT", "ID", "INTEGER"},
	} {
		if got := exp.Tables[c.table].Columns[c.column].Type; got != c.want {
			t.Errorf("Expected %s.%s: %s, want %s", c.table, c.column, got, c.want)
		}
		create, err := d.createTable(p, p.Tables[c.table], c.table)
		if err != nil {
			t.Fatal(err)
		}
		if def := `"` + c.column + `" ` + c.want + ` `; !strings.Contains(create, def) && !strings.Contains(create, `"`+c.column+`" `+c.want+",") {
			t.Errorf("%s has no %q:\n%s", c.table, def, create)
		}
	}
}

func TestColumnCheck(t *testing.T) {
	d := New()
	cases := []struct {
		dom  model.Domain
		want string
	}{
		{model.Domain{Type: model.Char, Length: 3}, `"C" IS NULL OR (length("C") <= 3)`},
		{model.Domain{Type: model.Char, Length: 3, AllowEmpty: model.Some(false), Values: []model.FixedValue{{Value: "A"}}},
			`"C" IS NULL OR (length("C") <= 3 AND "C" <> '' AND "C" IN ('A'))`},
		{model.Domain{Type: model.String}, ``},
		{model.Domain{Type: model.String, AllowEmpty: model.Some(true)}, ``},
		{model.Domain{Type: model.String, AllowEmpty: model.Some(false)}, `"C" IS NULL OR ("C" <> '')`},
		{model.Domain{Type: model.Int4, Values: []model.FixedValue{{Value: "1"}, {Value: "2"}}},
			`"C" IS NULL OR ("C" BETWEEN -2147483648 AND 2147483647 AND "C" IN (1, 2))`},
		{model.Domain{Type: model.Int8}, ``},
		{model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, `"C" IS NULL OR ("C" BETWEEN -99999 AND 99999)`},
		{model.Domain{Type: model.Date}, `"C" IS NULL OR ("C" IS date("C"))`},
		{model.Domain{Type: model.Bool}, `"C" IS NULL OR ("C" IN (0, 1))`},
		{model.Domain{Type: model.Blob}, ``},
	}
	for _, c := range cases {
		if got := d.ColumnCheck("C", &c.dom); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.dom.TypeString(), got, c.want)
		}
	}
	ts := d.ColumnCheck("C", &model.Domain{Type: model.Timestamp})
	uuid := d.ColumnCheck("C", &model.Domain{Type: model.UUID})
	if !strings.Contains(ts, "GLOB") || !strings.Contains(ts, "strftime") || !strings.Contains(uuid, "[0-9a-f]") {
		t.Errorf("timestamp %s, uuid %s", ts, uuid)
	}
}

func TestLiteral(t *testing.T) {
	d := New()
	cases := []struct {
		dom       model.Domain
		canonical string
		want      string
	}{
		{model.Domain{Type: model.Char, Length: 5}, "it's", `'it''s'`},
		{model.Domain{Type: model.Char, Length: 5}, "", `''`},
		{model.Domain{Type: model.Int4}, "-5", `-5`},
		{model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, "1.50", `150`},
		{model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, "-0.05", `-5`},
		{model.Domain{Type: model.Dec, Length: 5, Decimals: 0}, "12", `12`},
		{model.Domain{Type: model.Bool}, "true", `1`},
		{model.Domain{Type: model.Bool}, "false", `0`},
		{model.Domain{Type: model.Date}, "2026-01-02", `'2026-01-02'`},
	}
	for _, c := range cases {
		got, err := d.Literal(&c.dom, c.canonical)
		if err != nil || got != c.want {
			t.Errorf("%s %q: %q, %v; want %q", c.dom.TypeString(), c.canonical, got, err, c.want)
		}
	}
	if _, err := d.Literal(&model.Domain{Type: model.Blob}, "x"); err == nil {
		t.Error("BLOB literal accepted")
	}
	if _, err := d.Literal(&model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, "x"); err == nil {
		t.Error("invalid DEC literal accepted")
	}
}

func TestConvert(t *testing.T) {
	dec := func(p, s int) *model.Domain { return &model.Domain{Type: model.Dec, Length: p, Decimals: s} }
	cases := []struct {
		from, to *model.Domain
		want     string
	}{
		{dec(5, 2), dec(5, 2), `"C"`},
		{dec(5, 2), dec(7, 2), `"C"`},
		{dec(5, 2), dec(7, 4), `"C" * 100`},
		{dec(5, 2), dec(5, 1), `CASE WHEN "C" >= 0 THEN ("C" + 5) / 10 ELSE ("C" - 5) / 10 END`},
		{dec(5, 3), dec(5, 0), `CASE WHEN "C" >= 0 THEN ("C" + 500) / 1000 ELSE ("C" - 500) / 1000 END`},
		{&model.Domain{Type: model.Char, Length: 3}, &model.Domain{Type: model.Char, Length: 5}, `"C"`},
		{&model.Domain{Type: model.Int4}, &model.Domain{Type: model.Int8}, `"C"`},
		{&model.Domain{Type: model.Int4}, dec(10, 2), `"C" * 100`},
		{dec(5, 1), &model.Domain{Type: model.Int8}, `CASE WHEN "C" >= 0 THEN ("C" + 5) / 10 ELSE ("C" - 5) / 10 END`},
		{&model.Domain{Type: model.Date}, &model.Domain{Type: model.Timestamp}, `"C" || 'T00:00:00.000000Z'`},
		{&model.Domain{Type: model.Timestamp}, &model.Domain{Type: model.Date}, `substr("C", 1, 10)`},
		{&model.Domain{Type: model.String}, &model.Domain{Type: model.Char, Length: 3}, `"C"`},
		{&model.Domain{Type: model.Int4}, &model.Domain{Type: model.String}, `CAST("C" AS TEXT)`},
		{dec(5, 0), &model.Domain{Type: model.String}, `CAST("C" AS TEXT)`},
		{dec(5, 2), &model.Domain{Type: model.Char, Length: 10},
			`CASE WHEN "C" < 0 THEN '-' ELSE '' END || (abs("C") / 100) || '.' || substr('00' || (abs("C") % 100), -2)`},
		{&model.Domain{Type: model.Bool}, &model.Domain{Type: model.String}, `CASE "C" WHEN 1 THEN 'true' WHEN 0 THEN 'false' END`},
		{&model.Domain{Type: model.Timestamp}, &model.Domain{Type: model.String}, `"C"`},
		{&model.Domain{Type: model.UUID}, &model.Domain{Type: model.Char, Length: 36}, `"C"`},
	}
	for _, c := range cases {
		if got := convert(`"C"`, c.from, c.to); got != c.want {
			t.Errorf("%s -> %s: %s, want %s", c.from.TypeString(), c.to.TypeString(), got, c.want)
		}
	}
}

func TestInValuesAndHasPrefix(t *testing.T) {
	d := New()
	var bound []any
	bind := func(v any) string { bound = append(bound, v); return "?" }
	if got := d.InValues("C", false, []any{"a", "b"}, bind); got != `"C" IN (SELECT value FROM json_each(?))` {
		t.Errorf("InValues = %s", got)
	}
	if got := d.HasPrefix("C", false, "a*b?c[d", bind); got != `"C" GLOB ?` {
		t.Errorf("HasPrefix = %s", got)
	}
	if got := d.HasPrefix("N", true, "12", bind); got != `CAST("N" AS TEXT) GLOB ?` {
		t.Errorf("HasPrefix integer = %s", got)
	}
	want := []any{`["a","b"]`, "a[*]b[?]c[[]d*", "12*"}
	if fmt.Sprint(bound) != fmt.Sprint(want) {
		t.Errorf("bound %q, want %q", bound, want)
	}
}

// TestHasPrefixMatches runs the prefix conditions against a database, so
// the escaping of GLOB characters is checked by SQLite itself.
func TestHasPrefixMatches(t *testing.T) {
	d := New()
	db, err := d.Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (c TEXT) STRICT`); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"a*b", "axb", "a?", "a[1]", "A*b", "ab"} {
		if _, err := db.Exec(`INSERT INTO t VALUES (?)`, v); err != nil {
			t.Fatal(err)
		}
	}
	for prefix, want := range map[string]string{"a*": "a*b", "a?": "a?", "a[": "a[1]", "A": "A*b", "": "A*b,a*b,a?,a[1],ab,axb"} {
		var args []any
		cond := d.HasPrefix("c", false, prefix, func(v any) string { args = append(args, v); return "?" })
		var got string
		if err := db.QueryRow(`SELECT coalesce(group_concat(c, ','), '') FROM (SELECT c FROM t WHERE `+cond+` ORDER BY c)`, args...).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("prefix %q: %q, want %q", prefix, got, want)
		}
	}
}

func TestCompareColumns(t *testing.T) {
	d := New()
	int4, int8 := &model.Domain{Type: model.Int4}, &model.Domain{Type: model.Int8}
	dec2 := &model.Domain{Type: model.Dec, Length: 18, Decimals: 2}
	dec3 := &model.Domain{Type: model.Dec, Length: 18, Decimals: 3}
	boolean := &model.Domain{Type: model.Bool}
	for _, tc := range []struct {
		da, dB *model.Domain
		a, b   string
	}{
		{int4, int8, `"A"`, `"B"`},
		{dec2, dec2, `"A"`, `"B"`},
		{&model.Domain{Type: model.Dec, Length: 10}, int8, `"A"`, `"B"`},
		{int4, dec2, `("A" * 100)`, `"B"`},
		{dec3, dec2, `"A"`, `("B" * 10)`},
		{boolean, boolean, `"A"`, `"B"`},
	} {
		a, b := d.CompareColumns(`"A"`, tc.da, `"B"`, tc.dB)
		if a != tc.a || b != tc.b {
			t.Errorf("%s vs %s: %s, %s; want %s, %s", tc.da.Type, tc.dB.Type, a, b, tc.a, tc.b)
		}
	}
}

// TestCompareColumnsByValue checks that rescaled comparisons hold by value,
// also when the multiplication overflows int64 and SQLite turns it into
// REAL.
func TestCompareColumnsByValue(t *testing.T) {
	d := New()
	db, err := d.Open(filepath.Join(t.TempDir(), "c.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE t (a INTEGER, b INTEGER) STRICT`); err != nil {
		t.Fatal(err)
	}
	int8 := &model.Domain{Type: model.Int8}
	dec3 := &model.Domain{Type: model.Dec, Length: 18, Decimals: 3}
	a, b := d.CompareColumns("a", int8, "b", dec3)
	for _, tc := range []struct {
		a, b int64
		want string
	}{
		{9223372036854775807, 999999999999999999, ">"},
		{-9223372036854775807, 1, "<"},
		{-9223372036854775807, -999999999999999999, "<"},
		{2, 2000, "="},
		{4999, 4999, ">"},
	} {
		if _, err := db.Exec(`DELETE FROM t`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO t VALUES (?, ?)`, tc.a, tc.b); err != nil {
			t.Fatal(err)
		}
		var got string
		for _, op := range []string{"<", "=", ">"} {
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM t WHERE ` + a + ` ` + op + ` ` + b).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 1 {
				got += op
			}
		}
		if got != tc.want {
			t.Errorf("%d vs %d/1000: %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}

// TestOpen checks that every connection enforces foreign keys, also when
// the path carries parameters of its own.
func TestOpen(t *testing.T) {
	d := New()
	for _, path := range []string{
		filepath.Join(t.TempDir(), "a.db"),
		"file:" + filepath.Join(t.TempDir(), "b.db"),
		filepath.Join(t.TempDir(), "c.db") + "?cache=private",
	} {
		db, err := d.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var fk int
		var mode string
		if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if fk != 1 || mode != "wal" {
			t.Errorf("%s: foreign_keys %d, journal_mode %s", path, fk, mode)
		}
	}
}

func TestClassifyErrorPassesOthers(t *testing.T) {
	err := errors.New("other")
	if got := New().ClassifyError(err); got != err {
		t.Errorf("got %v", got)
	}
	if got := New().ClassifyError(nil); got != nil {
		t.Errorf("nil: %v", got)
	}
}
