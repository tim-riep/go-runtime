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
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tim-riep/go-runtime/internal/planner"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/testutil/dialecttest"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
	"github.com/tim-riep/go-runtime/rterr"
)

func TestMain(m *testing.M) {
	testutil.LimitParallel()
	os.Exit(m.Run())
}

func TestShared(t *testing.T) {
	dialecttest.Run(t, New())
}

func TestNormalizeType(t *testing.T) {
	for in, want := range map[string]string{
		"character varying(5)":     "VARCHAR(5)",
		"numeric(5,2)":             "NUMERIC(5,2)",
		"timestamp with time zone": "TIMESTAMPTZ",
		"integer":                  "INTEGER",
		"bigint":                   "BIGINT",
		"text":                     "TEXT",
		"uuid":                     "UUID",
		"bytea":                    "BYTEA",
	} {
		if got := normalizeType(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestColumnTypeAndCheck(t *testing.T) {
	d := New()
	for _, c := range []struct {
		dom       model.Domain
		typ, chk  string
		canonical string
		literal   string
	}{
		{model.Domain{Type: model.Char, Length: 3}, `VARCHAR(3) COLLATE "C"`, ``, "it's", `'it''s'`},
		{model.Domain{Type: model.Char, Length: 3, AllowEmpty: model.Some(false), Values: []model.FixedValue{{Value: "A"}}},
			`VARCHAR(3) COLLATE "C"`, `"C" <> '' AND "C" IN ('A')`, "A", `'A'`},
		{model.Domain{Type: model.String, AllowEmpty: model.Some(false)}, `TEXT COLLATE "C"`, `"C" <> ''`, "", `''`},
		{model.Domain{Type: model.Int4, Values: []model.FixedValue{{Value: "1"}}}, `INTEGER`, `"C" IN (1)`, "-1", `-1`},
		{model.Domain{Type: model.Int8}, `BIGINT`, ``, "8", `8`},
		{model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, `NUMERIC(5,2)`, ``, "1.50", `1.50`},
		{model.Domain{Type: model.Date}, `DATE`, ``, "2026-01-02", `'2026-01-02'`},
		{model.Domain{Type: model.Timestamp}, `TIMESTAMPTZ`, ``, "2026-01-02T00:00:00.000000Z", `'2026-01-02T00:00:00.000000Z'`},
		{model.Domain{Type: model.Bool}, `BOOLEAN`, ``, "true", `TRUE`},
		{model.Domain{Type: model.UUID}, `UUID`, ``, "0b9e5f1c-3c2a-4b8e-9f1a-2d3c4b5a6f70", `'0b9e5f1c-3c2a-4b8e-9f1a-2d3c4b5a6f70'`},
	} {
		if got := d.ColumnType(&c.dom); got != c.typ {
			t.Errorf("%s: type %s, want %s", c.dom.TypeString(), got, c.typ)
		}
		if got := d.ColumnCheck("C", &c.dom); got != c.chk {
			t.Errorf("%s: check %s, want %s", c.dom.TypeString(), got, c.chk)
		}
		if got, err := d.Literal(&c.dom, c.canonical); err != nil || got != c.literal {
			t.Errorf("%s: literal %s, %v, want %s", c.dom.TypeString(), got, err, c.literal)
		}
	}
	if got := d.ColumnType(&model.Domain{Type: model.Blob}); got != "BYTEA" {
		t.Errorf("BLOB: %s", got)
	}
	if _, err := d.Literal(&model.Domain{Type: model.Blob}, ""); err == nil {
		t.Error("BLOB literal accepted")
	}
}

func alterSchema(typ model.BaseType, length int) *model.Schema {
	return dialecttest.Schema([]*model.Domain{dialecttest.Dom("ID", model.Int4, 0, 0), dialecttest.Dom("V", typ, length, 0)},
		dialecttest.Table(dialecttest.TableMain, []string{"ID"}, dialecttest.Field("ID", "ID"), dialecttest.Field("V", "V")))
}

// TestAlterTypeUsing checks that USING is added only when the base type
// changes and never casts to VARCHAR: a cast to a shorter VARCHAR would
// truncate silently.
func TestAlterTypeUsing(t *testing.T) {
	d := New()
	for _, c := range []struct {
		from, to *model.Schema
		want     string
	}{
		{alterSchema(model.Char, 5), alterSchema(model.Char, 3), `ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE VARCHAR(3) COLLATE "C"`},
		{alterSchema(model.Int4, 0), alterSchema(model.Int8, 0), `ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE BIGINT USING "V"::BIGINT`},
		{alterSchema(model.String, 0), alterSchema(model.Char, 3), `ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE VARCHAR(3) COLLATE "C" USING "V"::TEXT`},
		{alterSchema(model.Date, 0), alterSchema(model.Timestamp, 0),
			`ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE TIMESTAMPTZ USING ("V"::TIMESTAMP AT TIME ZONE 'UTC')`},
		{alterSchema(model.Timestamp, 0), alterSchema(model.Date, 0), `ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE DATE USING ("V" AT TIME ZONE 'UTC')::DATE`},
		{alterSchema(model.Dec, 5), alterSchema(model.String, 0), `ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE TEXT COLLATE "C" USING "V"::TEXT`},
		{alterSchema(model.Date, 0), alterSchema(model.String, 0),
			`ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE TEXT COLLATE "C" USING to_char("V", 'YYYY-MM-DD')`},
		{alterSchema(model.Timestamp, 0), alterSchema(model.Char, 27),
			`ALTER TABLE "/TRDT/MAIN" ALTER COLUMN "V" TYPE VARCHAR(27) COLLATE "C" USING to_char("V" AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"')`},
	} {
		p, err := planner.Build(d, plan.Upgrade, c.from, c.to, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Statements(); len(got) != 1 || got[0] != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// TestPlanOrder checks the order of the steps: removed foreign keys, dropped
// tables, created tables, column changes, new foreign keys.
func TestPlanOrder(t *testing.T) {
	d := New()
	doms := func() []*model.Domain {
		return []*model.Domain{dialecttest.Dom("ID", model.Int4, 0, 0), dialecttest.Dom("C", model.Char, 5, 0)}
	}
	old := dialecttest.Table("/TRDT/OLD", []string{"ID"}, dialecttest.Field("ID", "ID"))
	main := dialecttest.Table(dialecttest.TableMain, []string{"ID"}, dialecttest.Field("ID", "ID"), dialecttest.Field("OLD", "ID"))
	main.ForeignKeys = []model.ForeignKey{dialecttest.FK("OLD", "/TRDT/OLD", "OLD", "ID")}
	cur := dialecttest.Schema(doms(), old, main)

	main = dialecttest.Table(dialecttest.TableMain, []string{"ID"}, dialecttest.Field("ID", "ID"), dialecttest.Field("OLD", "ID"),
		dialecttest.Field("NEW", "ID"), dialecttest.Field("NAME", "C"))
	main.ForeignKeys = []model.ForeignKey{dialecttest.FK("NEW", "/TRDT/NEW", "NEW", "ID")}
	a := dialecttest.Table("/TRDT/NEW", []string{"ID"}, dialecttest.Field("ID", "ID"), dialecttest.Field("B", "ID"))
	a.ForeignKeys = []model.ForeignKey{dialecttest.FK("B", "/TRDT/NEW2", "B", "ID")}
	b := dialecttest.Table("/TRDT/NEW2", []string{"ID"}, dialecttest.Field("ID", "ID"), dialecttest.Field("A", "ID"))
	b.ForeignKeys = []model.ForeignKey{dialecttest.FK("A", "/TRDT/NEW", "A", "ID")}
	want := dialecttest.Schema(doms(), main, a, b)

	p, err := planner.Build(d, plan.Upgrade, cur, want, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range p.Steps {
		got = append(got, s.Description)
	}
	wantSteps := []string{
		"drop-foreign-key /TRDT/MAIN.OLD (references /TRDT/OLD)",
		"drop-table /TRDT/OLD",
		// NEW needs NEW2 first; the key of NEW2 that closes the cycle is
		// added at the end.
		"create-table /TRDT/NEW2",
		"create-table /TRDT/NEW",
		"add-column /TRDT/MAIN.NEW (INT4)",
		"add-column /TRDT/MAIN.NAME (CHAR(5))",
		"add-foreign-key /TRDT/NEW2.A",
		"add-foreign-key /TRDT/MAIN.NEW (references /TRDT/NEW)",
	}
	if strings.Join(got, "\n") != strings.Join(wantSteps, "\n") {
		t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantSteps, "\n"))
	}
}

func TestClassifyError(t *testing.T) {
	d := New()
	for code, kind := range map[string]rterr.ViolationKind{
		"23503": rterr.ViolationForeignKey, "23514": rterr.ViolationCheck, "23502": rterr.ViolationNotNull,
		"23505": rterr.ViolationUnique, "22001": rterr.ViolationCheck, "22003": rterr.ViolationCheck,
		"22007": rterr.ViolationCheck, "22008": rterr.ViolationCheck, "22P02": rterr.ViolationCheck,
	} {
		pe := &pgconn.PgError{Code: code, TableName: "/TRDT/T", ConstraintName: "/TRDT/T#CK#X"}
		var cv *rterr.ConstraintViolation
		if !errors.As(d.ClassifyError(fmt.Errorf("wrapped: %w", pe)), &cv) {
			t.Errorf("%s: not classified", code)
			continue
		}
		if cv.Kind != kind || cv.Table != "/TRDT/T" || cv.Constraint != "/TRDT/T#CK#X" || !errors.Is(cv, pe) {
			t.Errorf("%s: %+v", code, cv)
		}
		if cv.OutOfRange != (code == "22003") {
			t.Errorf("%s: out of range %v", code, cv.OutOfRange)
		}
	}
	var lt *rterr.LockTimeout
	if !errors.As(d.ClassifyError(&pgconn.PgError{Code: "55P03"}), &lt) {
		t.Error("55P03 is no lock timeout")
	}
	other := &pgconn.PgError{Code: "42P01"}
	if got := d.ClassifyError(other); got != other {
		t.Errorf("42P01: %v", got)
	}
	plain := errors.New("x")
	if got := d.ClassifyError(plain); got != plain {
		t.Errorf("plain: %v", got)
	}
}

func TestInValuesAndHasPrefix(t *testing.T) {
	d := New()
	var bound []any
	bind := func(v any) string { bound = append(bound, v); return fmt.Sprintf("$%d", len(bound)) }
	if got := d.InValues("C", true, []any{int64(1), int64(2)}, bind); got != `"C" = ANY($1::bigint[])` {
		t.Errorf("integer: %s", got)
	}
	if got := d.InValues("C", false, []any{"a"}, bind); got != `"C" = ANY($2::text[])` {
		t.Errorf("text: %s", got)
	}
	if got := d.HasPrefix("C", false, `a%b_c\`, bind); got != `"C" LIKE $3 ESCAPE '\'` {
		t.Errorf("prefix: %s", got)
	}
	if got := d.HasPrefix("N", true, "1", bind); got != `CAST("N" AS TEXT) LIKE $4 ESCAPE '\'` {
		t.Errorf("integer prefix: %s", got)
	}
	want := []any{[]int64{1, 2}, []string{"a"}, `a\%b\_c\\%`, "1%"}
	if fmt.Sprint(bound) != fmt.Sprint(want) {
		t.Errorf("bound %q, want %q", bound, want)
	}
	if d.Placeholder(3) != "$3" {
		t.Error("Placeholder")
	}
}
