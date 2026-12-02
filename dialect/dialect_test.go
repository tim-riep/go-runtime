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

package dialect

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
)

func TestQuoting(t *testing.T) {
	if got := QuoteIdent(`/T/A"B`); got != `"/T/A""B"` {
		t.Errorf("QuoteIdent = %s", got)
	}
	if got := QuoteString(`it's`); got != `'it''s'` {
		t.Errorf("QuoteString = %s", got)
	}
	if got := QuoteString(""); got != `''` {
		t.Errorf("QuoteString empty = %s", got)
	}
	if got := QuoteList([]string{"A", `B"C`}); got != `"A", "B""C"` {
		t.Errorf("QuoteList = %s", got)
	}
	if got := QuoteList(nil); got != "" {
		t.Errorf("QuoteList(nil) = %q", got)
	}
}

func TestValueList(t *testing.T) {
	char := &model.Domain{Type: model.Char, Length: 3, Values: []model.FixedValue{{Value: "A"}, {Value: "O'K"}}}
	if got := ValueList(char); got != `'A', 'O''K'` {
		t.Errorf("CHAR values = %s", got)
	}
	ints := &model.Domain{Type: model.Int4, Values: []model.FixedValue{{Value: "1"}, {Value: "-2"}}}
	if got := ValueList(ints); got != `1, -2` {
		t.Errorf("INT4 values = %s", got)
	}
}

func TestForeignKeyClause(t *testing.T) {
	fk := &model.ForeignKey{Name: "PARENT", Target: "/T/PARENT", Columns: []model.ColumnPair{
		{Field: "A", References: "X"}, {Field: "B", References: "Y"},
	}}
	want := `FOREIGN KEY ("A", "B") REFERENCES "/T/PARENT" ("X", "Y")`
	if got := ForeignKeyClause(fk); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestDefaultClause(t *testing.T) {
	dom := &model.Domain{Type: model.Char, Length: 5}
	lit := func(_ *model.Domain, s string) (string, error) { return QuoteString(s), nil }
	cases := []struct {
		def  model.Default
		want string
	}{
		{model.NoDefault(), ""},
		{model.NullDefault(), " DEFAULT NULL"},
		{model.ValueDefault(""), " DEFAULT ''"},
		{model.ValueDefault("X"), " DEFAULT 'X'"},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		got, err := DefaultClause(lit, dom, c.def)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%v: got %q, want %q", c.def, got, c.want)
		}
		if seen[got] {
			t.Errorf("%v: clause %q is not distinct", c.def, got)
		}
		seen[got] = true
	}
	boom := errors.New("boom")
	failing := func(*model.Domain, string) (string, error) { return "", boom }
	if _, err := DefaultClause(failing, dom, model.ValueDefault("X")); !errors.Is(err, boom) {
		t.Errorf("literal error not passed on: %v", err)
	}
	if got, err := DefaultClause(failing, dom, model.NullDefault()); err != nil || got != " DEFAULT NULL" {
		t.Errorf("null default must not call literal: %q, %v", got, err)
	}
}

func physical(tables ...*model.Table) *model.Physical {
	p := &model.Physical{Tables: map[string]*model.Table{}}
	for _, t := range tables {
		p.Tables[t.Name] = t
	}
	return p
}

func table(name string, targets ...string) *model.Table {
	t := &model.Table{Name: name}
	for _, tg := range targets {
		t.ForeignKeys = append(t.ForeignKeys, model.ForeignKey{Name: "TO_" + tg, Target: tg})
	}
	return t
}

func TestCreationOrder(t *testing.T) {
	t.Run("chain", func(t *testing.T) {
		p := physical(table("A", "B"), table("B", "C"), table("C"))
		order, late := CreationOrder(p, []string{"A", "B", "C"})
		if !slices.Equal(order, []string{"C", "B", "A"}) {
			t.Errorf("order = %v", order)
		}
		if len(late) != 0 {
			t.Errorf("late = %v", late)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		p := physical(table("A", "B"), table("B", "A"))
		order, late := CreationOrder(p, []string{"B", "A"})
		if !slices.Equal(order, []string{"B", "A"}) {
			t.Errorf("order = %v", order)
		}
		// A is visited first, so B is created before A; B's key to A
		// can only be added later.
		if len(late) != 1 || !late["B|TO_A"] {
			t.Errorf("late = %v", late)
		}
	})
	t.Run("self reference", func(t *testing.T) {
		p := physical(table("A", "A"))
		order, late := CreationOrder(p, []string{"A"})
		if !slices.Equal(order, []string{"A"}) || len(late) != 0 {
			t.Errorf("order = %v, late = %v", order, late)
		}
	})
	t.Run("target not pending", func(t *testing.T) {
		p := physical(table("A", "Z"), table("Z"))
		order, late := CreationOrder(p, []string{"A"})
		if !slices.Equal(order, []string{"A"}) || len(late) != 0 {
			t.Errorf("order = %v, late = %v", order, late)
		}
	})
	t.Run("deterministic", func(t *testing.T) {
		p := physical(table("D"), table("C"), table("B", "D"), table("A"))
		first, _ := CreationOrder(p, []string{"D", "C", "B", "A"})
		for range 20 {
			again, _ := CreationOrder(p, []string{"A", "B", "C", "D"})
			if !slices.Equal(first, again) {
				t.Fatalf("order changed: %v vs %v", first, again)
			}
		}
		if !slices.Equal(first, []string{"A", "D", "B", "C"}) {
			t.Errorf("order = %v", first)
		}
	})
}

func TestChangesByTable(t *testing.T) {
	changes := []plan.Change{
		{Kind: plan.CreateDomain, Name: "/T/D"},
		{Kind: plan.AddColumn, Table: "/T/A", Column: "X"},
		{Kind: plan.AlterDataClass, Table: "/T/A", Notice: true},
		{Kind: plan.AlterFieldReference, Table: "/T/A", Column: "X"},
		{Kind: plan.DropColumn, Table: "/T/A", Column: "Y", Destructive: true},
		{Kind: plan.CreateTable, Table: "/T/B"},
		// DeleteRows is a physical kind, so it is grouped with the table
		// changes. The kernel appends it only after the dialect has
		// planned the layout, so no dialect ever sees it.
		{Kind: plan.DeleteRows, Table: "/T/C"},
	}
	got := ChangesByTable(changes)
	if len(got) != 3 {
		t.Fatalf("tables = %v", got)
	}
	if a := got["/T/A"]; len(a) != 2 || a[0].Kind != plan.AddColumn || a[1].Kind != plan.DropColumn {
		t.Errorf("/T/A = %v", a)
	}
	if b := got["/T/B"]; len(b) != 1 || b[0].Kind != plan.CreateTable {
		t.Errorf("/T/B = %v", b)
	}
	if c := got["/T/C"]; len(c) != 1 || c[0].Kind != plan.DeleteRows {
		t.Errorf("/T/C = %v", c)
	}
	if !HasDestructive(changes) || HasDestructive(changes[:2]) {
		t.Error("HasDestructive")
	}
	if got := Describe(changes[1:3]); got != "add-column /T/A.X; alter-data-class /T/A" {
		t.Errorf("Describe = %q", got)
	}
	if got := Describe(nil); got != "" {
		t.Errorf("Describe(nil) = %q", got)
	}
}

func TestCatalogForeignKeyKey(t *testing.T) {
	a := CatalogForeignKey{Target: "/T/P", Columns: []model.ColumnPair{{Field: "A", References: "X"}, {Field: "B", References: "Y"}}}
	b := CatalogForeignKey{Target: "/T/P", Columns: []model.ColumnPair{{Field: "B", References: "Y"}, {Field: "A", References: "X"}}}
	if a.Key() != "/T/P|A=X|B=Y" {
		t.Errorf("Key = %q", a.Key())
	}
	if a.Key() == b.Key() {
		t.Error("column order must be part of the key")
	}
}

func TestCanonicalize(t *testing.T) {
	int4 := &model.Domain{Type: model.Int4}
	int8 := &model.Domain{Type: model.Int8}
	dec := &model.Domain{Type: model.Dec, Length: 5, Decimals: 2}
	char := &model.Domain{Type: model.Char, Length: 3}
	boolean := &model.Domain{Type: model.Bool}
	date := &model.Domain{Type: model.Date}
	ts := &model.Domain{Type: model.Timestamp}
	moment := time.Date(2026, 3, 4, 5, 6, 7, 891234000, time.FixedZone("X", 3600))
	ok := []struct {
		d    *model.Domain
		v    any
		want string
	}{
		{int4, 42, "42"},
		{int4, int32(-7), "-7"},
		{int8, int64(1) << 40, "1099511627776"},
		{int4, "0012", "12"},
		{dec, 12, "12.00"},
		{dec, "1.5", "1.50"},
		{char, "äöü", "äöü"},
		{char, "", ""},
		{boolean, true, "true"},
		{boolean, false, "false"},
		{date, moment, "2026-03-04"},
		{ts, moment, "2026-03-04T04:06:07.891234Z"},
	}
	for _, c := range ok {
		got, err := Canonicalize(c.d, c.v)
		if err != nil {
			t.Errorf("%s %#v: %v", c.d.TypeString(), c.v, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s %#v = %q, want %q", c.d.TypeString(), c.v, got, c.want)
		}
	}
	bad := []struct {
		d *model.Domain
		v any
	}{
		{int4, int64(1) << 31},
		{int4, 1.5},
		{int4, true},
		{dec, 1000},
		{char, "abcd"},
		{char, true},
		{date, "2026-02-30"},
		{date, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		{date, time.Date(0, 12, 31, 0, 0, 0, 0, time.UTC)},
		{ts, time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)},
		{int4, moment},
		{ts, time.Date(2026, 1, 1, 0, 0, 0, 1, time.UTC)},
		{char, []byte("x")},
	}
	for _, c := range bad {
		if got, err := Canonicalize(c.d, c.v); err == nil {
			t.Errorf("%s %#v accepted as %q", c.d.TypeString(), c.v, got)
		}
	}
	_, err := Canonicalize(char, 1.5)
	if err == nil || !strings.Contains(err.Error(), "cannot store float64 in a CHAR(3) field") {
		t.Errorf("error = %v", err)
	}
}

func TestEncodeBlob(t *testing.T) {
	if v, err := EncodeBlob([]byte{0, 1}); err != nil || !bytes.Equal(v.([]byte), []byte{0, 1}) {
		t.Errorf("bytes: %v, %v", v, err)
	}
	if v, err := EncodeBlob("ab"); err != nil || !bytes.Equal(v.([]byte), []byte("ab")) {
		t.Errorf("string: %v, %v", v, err)
	}
	if v, err := EncodeBlob([]byte{}); err != nil || v.([]byte) == nil || len(v.([]byte)) != 0 {
		t.Errorf("empty bytes must stay empty, not nil: %#v, %v", v, err)
	}
	if _, err := EncodeBlob(1); err == nil {
		t.Error("int accepted")
	}
}
