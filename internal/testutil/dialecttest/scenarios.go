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

package dialecttest

import (
	"context"
	"database/sql"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/internal/planner"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
	"github.com/tim-riep/go-runtime/rterr"
)

// Run runs all shared checks against the dialect. Every check works on a
// database of its own.
func Run(t *testing.T, d dialect.Dialect) {
	for _, c := range []struct {
		name string
		fn   func(*Env)
	}{
		{"Types", types},
		{"Defaults", defaults},
		{"DefaultNull", defaultNull},
		{"ForeignKeys", foreignKeys},
		{"ForeignKeyCycle", foreignKeyCycle},
		{"ForeignKeysAfterDDL", foreignKeysAfterDDL},
		{"AddColumns", addColumns},
		{"AddNotNullColumnFails", addNotNullColumnFails},
		{"CharLength", charLength},
		{"FixedValues", fixedValues},
		{"AllowEmpty", allowEmpty},
		{"NotNull", notNull},
		{"IntegerKeyNull", integerKeyNull},
		{"ChangeDefaults", changeDefaults},
		{"DecimalScaleIncrease", decimalScaleIncrease},
		{"DecimalScaleReduction", decimalScaleReduction},
		{"WiderInteger", widerInteger},
		{"BaseTypeChange", baseTypeChange},
		{"DropColumnAndPrimaryKey", dropColumnAndPrimaryKey},
		{"DropTable", dropTable},
		{"Violations", violations},
		{"EncodeRejects", encodeRejects},
		{"TransactPanic", transactPanic},
		{"CachedStatementsAfterDDL", cachedStatementsAfterDDL},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.fn(Open(t, d))
		})
	}
}

// domains returns fresh copies of the domains used by the checks, one per
// base type and a few lengths.
func domains(change ...func(map[string]*model.Domain)) []*model.Domain {
	m := map[string]*model.Domain{}
	for _, d := range []*model.Domain{
		Dom("ID", model.Int4, 0, 0),
		Dom("C3", model.Char, 3, 0),
		Dom("C5", model.Char, 5, 0),
		Dom("STR", model.String, 0, 0),
		Dom("I4", model.Int4, 0, 0),
		Dom("I8", model.Int8, 0, 0),
		Dom("D52", model.Dec, 5, 2),
		Dom("DT", model.Date, 0, 0),
		Dom("TS", model.Timestamp, 0, 0),
		Dom("B", model.Bool, 0, 0),
		Dom("U", model.UUID, 0, 0),
		Dom("BL", model.Blob, 0, 0),
	} {
		m[strings.TrimPrefix(d.Name, "/TRDT/")] = d
	}
	for _, c := range change {
		c(m)
	}
	out := make([]*model.Domain, 0, len(m))
	for _, d := range m {
		out = append(out, d)
	}
	return out
}

// allTypes are the domains of the columns of the table of every type.
var allTypes = []string{"C5", "STR", "I4", "I8", "D52", "DT", "TS", "B", "U", "BL"}

func columnsOf(doms []string, field func(name, dom string) model.Field) []model.Field {
	fs := []model.Field{Field("ID", "ID")}
	for _, d := range doms {
		fs = append(fs, field("V_"+d, d))
	}
	return fs
}

// Accepts checks that a raw value given as canonical text can be inserted
// into the column; the row is deleted again.
func (e *Env) Accepts(table, column, canonical string) {
	e.T.Helper()
	if err := e.probe(table, column, canonical); err != nil {
		e.T.Fatalf("%s.%s rejects %q: %v", table, column, canonical, err)
	}
}

// Rejects checks that inserting a raw value fails with a violation of the
// kind.
func (e *Env) Rejects(table, column, canonical string, kind rterr.ViolationKind) {
	e.T.Helper()
	err := e.probe(table, column, canonical)
	if err == nil {
		e.T.Fatalf("%s.%s accepts %q", table, column, canonical)
	}
	e.AssertViolation(err, kind)
}

// probe inserts the row ID 9999 with the value as SQL literal, bypassing
// Encode, and deletes it again.
func (e *Env) probe(table, column, canonical string) error {
	e.T.Helper()
	lit, err := e.D.Literal(e.Domain(table, column), canonical)
	if err != nil {
		e.T.Fatal(err)
	}
	q := e.D.QuoteIdent(table)
	if err := e.Exec("INSERT INTO " + q + " (" + e.D.QuoteIdent("ID") + ", " + e.D.QuoteIdent(column) + ") VALUES (9999, " + lit + ")"); err != nil {
		return err
	}
	if err := e.Exec("DELETE FROM " + q + " WHERE " + e.D.QuoteIdent("ID") + " = 9999"); err != nil {
		e.T.Fatal(err)
	}
	return nil
}

// types stores and reads values of every base type, including the limits
// and null versus the empty string and the empty BLOB.
func types(e *Env) {
	e.MustApply(Schema(domains(), Table(TableMain, []string{"ID"}, columnsOf(allTypes, Field)...)))
	cols := append([]string{"ID"}, prefixed(allTypes)...)
	e.MustInsert(TableMain, "ID", 1, "V_C5", "äöüßx", "V_STR", "multi\nline 'quoted' \"text\"", "V_I4", int64(-2147483648),
		"V_I8", int64(9223372036854775807), "V_D52", "-999.99", "V_DT", "0001-01-01", "V_TS", "9999-12-31T23:59:59.999999Z",
		"V_B", true, "V_U", "0B9E5F1C-3C2A-4B8E-9F1A-2D3C4B5A6F70", "V_BL", []byte{0, 1, 2})
	e.MustInsert(TableMain, "ID", 2, "V_C5", "", "V_STR", "", "V_I4", 2147483647, "V_I8", int64(-9223372036854775808),
		"V_D52", "999.99", "V_DT", "9999-12-31", "V_TS", "0001-01-01T00:00:00Z", "V_B", false,
		"V_U", "00000000-0000-0000-0000-000000000000", "V_BL", []byte{})
	e.MustInsert(TableMain, "ID", 3)
	e.MustInsert(TableMain, "ID", 4, "V_D52", "0.01", "V_TS", "2026-06-01T12:00:00.5+02:00", "V_I4", 0, "V_BL", "text")
	e.AssertRows([][]string{
		{"1", "äöüßx", "multi\nline 'quoted' \"text\"", "-2147483648", "9223372036854775807", "-999.99", "0001-01-01",
			"9999-12-31T23:59:59.999999Z", "true", "0b9e5f1c-3c2a-4b8e-9f1a-2d3c4b5a6f70", "blob:\x00\x01\x02"},
		{"2", "", "", "2147483647", "-9223372036854775808", "999.99", "9999-12-31", "0001-01-01T00:00:00.000000Z", "false",
			"00000000-0000-0000-0000-000000000000", "blob:"},
		{"3", Null, Null, Null, Null, Null, Null, Null, Null, Null, Null},
		{"4", Null, Null, "0", Null, "0.01", Null, "2026-06-01T10:00:00.500000Z", Null, Null, "blob:text"},
	}, TableMain, cols...)
}

func prefixed(doms []string) []string {
	out := make([]string, len(doms))
	for i, d := range doms {
		out[i] = "V_" + d
	}
	return out
}

// defaultValues are value defaults for every type that has a literal.
var defaultValues = map[string]string{
	"C5": "", "STR": "it's", "I4": "-7", "I8": "8", "D52": "1.50", "DT": "2026-01-02",
	"TS": "2026-01-02T03:04:05.123456Z", "B": "false", "U": "0b9e5f1c-3c2a-4b8e-9f1a-2d3c4b5a6f70",
}

// defaults creates columns with value defaults, declared on the field and
// on the domain, and checks the values of a row that sets none of them.
func defaults(e *Env) {
	doms := []string{"C5", "STR", "I4", "I8", "D52", "DT", "TS", "B", "U"}
	fields := columnsOf(doms, func(name, dom string) model.Field {
		return WithDefault(Field(name, dom), model.ValueDefault(defaultValues[dom]))
	})
	// A NOT NULL column whose default comes from its domain.
	fields = append(fields, NotNull("N_I4", "I4D"))
	ds := domains(func(m map[string]*model.Domain) {
		d := Dom("I4D", model.Int4, 0, 0)
		d.Default = model.ValueDefault("42")
		m["I4D"] = d
	})
	e.MustApply(Schema(ds, Table(TableMain, []string{"ID"}, fields...)))
	e.MustInsert(TableMain, "ID", 1)
	want := []string{"1"}
	for _, d := range doms {
		want = append(want, defaultValues[d])
	}
	want = append(want, "42")
	e.AssertRows([][]string{want}, TableMain, append(append([]string{"ID"}, prefixed(doms)...), "N_I4")...)
}

// defaultNull declares the default null on columns of every type, on the
// field and on the domain, and switches between no default, null and a
// value.
func defaultNull(e *Env) {
	s := func(def model.Default) *model.Schema {
		fields := columnsOf(allTypes, func(name, dom string) model.Field { return WithDefault(Field(name, dom), def) })
		set := func(m map[string]*model.Domain) { m["C3"].Default = def }
		return Schema(domains(set), Table(TableMain, []string{"ID"}, append(fields, Field("DOM", "C3"))...))
	}
	e.MustApply(s(model.NullDefault()))
	e.MustInsert(TableMain, "ID", 1)
	e.MustApply(s(model.NoDefault()))
	e.MustApply(s(model.NullDefault()))
	e.MustInsert(TableMain, "ID", 2)
	want := []string{Null, Null, Null, Null, Null, Null, Null, Null, Null, Null, Null}
	e.AssertRows([][]string{append([]string{"1"}, want...), append([]string{"2"}, want...)},
		TableMain, append(append([]string{"ID"}, prefixed(allTypes)...), "DOM")...)
}

func parentChild(childFKs ...model.ForeignKey) *model.Schema {
	parent := Table(TableParent, []string{"ID", "SUB"}, Field("ID", "ID"), Field("SUB", "C3"), Field("NAME", "STR"))
	child := Table(TableChild, []string{"ID"}, Field("ID", "ID"), Field("P_ID", "ID"), Field("P_SUB", "C3"))
	child.ForeignKeys = childFKs
	return Schema(domains(), parent, child)
}

var childFK = FK("PARENT", TableParent, "P_ID", "ID", "P_SUB", "SUB")

// foreignKeys creates, drops and adds a composite foreign key and checks
// that it is enforced.
func foreignKeys(e *Env) {
	e.MustApply(parentChild(childFK))
	e.MustInsert(TableParent, "ID", 1, "SUB", "A")
	e.MustInsert(TableChild, "ID", 1, "P_ID", 1, "P_SUB", "A")
	e.MustInsert(TableChild, "ID", 2) // null keys reference nothing
	e.AssertViolation(e.Insert(TableChild, "ID", 3, "P_ID", 1, "P_SUB", "B"), rterr.ViolationForeignKey)
	e.AssertViolation(e.Exec("DELETE FROM "+e.D.QuoteIdent(TableParent)), rterr.ViolationForeignKey)

	e.MustApply(parentChild())
	e.MustInsert(TableChild, "ID", 3, "P_ID", 1, "P_SUB", "B")

	// Adding the key again fails for the orphan, and the change is rolled
	// back completely.
	e.AssertViolation(e.Apply(parentChild(childFK)), rterr.ViolationForeignKey)
	e.AssertCatalog()
	e.MustInsert(TableChild, "ID", 4, "P_ID", 7, "P_SUB", "X")

	if err := e.Exec("DELETE FROM " + e.D.QuoteIdent(TableChild) + " WHERE " + e.D.QuoteIdent("ID") + " >= 3"); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(parentChild(childFK))
	e.AssertRows([][]string{{"1", "1", "A"}, {"2", Null, Null}}, TableChild, "ID", "P_ID", "P_SUB")
}

// foreignKeyCycle creates two tables that reference each other in one plan.
func foreignKeyCycle(e *Env) {
	a := Table(TableParent, []string{"ID"}, Field("ID", "ID"), Field("OTHER", "ID"))
	a.ForeignKeys = []model.ForeignKey{FK("CHILD", TableChild, "OTHER", "ID")}
	b := Table(TableChild, []string{"ID"}, Field("ID", "ID"), Field("OTHER", "ID"))
	b.ForeignKeys = []model.ForeignKey{FK("PARENT", TableParent, "OTHER", "ID")}
	self := Table(TableMain, []string{"ID"}, Field("ID", "ID"), Field("UP", "ID"))
	self.ForeignKeys = []model.ForeignKey{FK("UP", TableMain, "UP", "ID")}
	e.MustApply(Schema(domains(), a, b, self))
	e.MustInsert(TableParent, "ID", 1)
	e.MustInsert(TableChild, "ID", 1, "OTHER", 1)
	e.AssertViolation(e.Insert(TableParent, "ID", 2, "OTHER", 2), rterr.ViolationForeignKey)
	e.MustInsert(TableMain, "ID", 1)
	e.MustInsert(TableMain, "ID", 2, "UP", 1)
	e.AssertViolation(e.Insert(TableMain, "ID", 3, "UP", 9), rterr.ViolationForeignKey)
}

// foreignKeysAfterDDL checks that foreign keys are enforced again on the
// connection that ran a DDL transaction. With a single connection the
// insert after the change must run on that connection.
func foreignKeysAfterDDL(e *Env) {
	e.DB.SetMaxOpenConns(1)
	e.MustApply(parentChild(childFK))
	// A change that rebuilds the table on SQLite.
	s := parentChild(childFK)
	s.Tables[TableChild].Fields = append(s.Tables[TableChild].Fields, NotNull("FLAG", "B"))
	e.MustApply(s)
	e.AssertViolation(e.Insert(TableChild, "ID", 1, "P_ID", 5, "P_SUB", "X", "FLAG", true), rterr.ViolationForeignKey)
}

func mainTable(fields ...model.Field) *model.Table {
	return Table(TableMain, []string{"ID"}, append([]model.Field{Field("ID", "ID")}, fields...)...)
}

// addColumns adds columns that ALTER TABLE can add and some that need a
// rebuild on SQLite, and checks the values of the existing rows.
func addColumns(e *Env) {
	e.MustApply(Schema(domains(), mainTable(Field("NAME", "C5")), Table(TableParent, []string{"ID"}, Field("ID", "ID"))))
	e.MustInsert(TableParent, "ID", 1)
	e.MustInsert(TableMain, "ID", 1, "NAME", "one")
	e.MustInsert(TableMain, "ID", 2)

	main := mainTable(Field("NAME", "C5"),
		Field("PLAIN", "STR"),
		WithDefault(NotNull("FLAG", "B"), model.ValueDefault("true")),
		WithDefault(NotNull("EMPTY", "C3"), model.ValueDefault("")),
		WithDefault(Field("AMOUNT", "D52"), model.ValueDefault("2.50")),
	)
	e.MustApply(Schema(domains(), main, Table(TableParent, []string{"ID"}, Field("ID", "ID"))))
	e.AssertRows([][]string{{"1", "one", Null, "true", "", "2.50"}, {"2", Null, Null, "true", "", "2.50"}},
		TableMain, "ID", "NAME", "PLAIN", "FLAG", "EMPTY", "AMOUNT")

	// A column with a foreign key: a rebuild on SQLite.
	main = mainTable(Field("NAME", "C5"), Field("PLAIN", "STR"),
		WithDefault(NotNull("FLAG", "B"), model.ValueDefault("true")),
		WithDefault(NotNull("EMPTY", "C3"), model.ValueDefault("")),
		WithDefault(Field("AMOUNT", "D52"), model.ValueDefault("2.50")),
		Field("PARENT", "ID"))
	main.ForeignKeys = []model.ForeignKey{FK("PARENT", TableParent, "PARENT", "ID")}
	e.MustApply(Schema(domains(), main, Table(TableParent, []string{"ID"}, Field("ID", "ID"))))
	e.AssertRows([][]string{{"1", "one", "true", Null}, {"2", Null, "true", Null}}, TableMain, "ID", "NAME", "FLAG", "PARENT")
	e.AssertViolation(e.Insert(TableMain, "ID", 3, "PARENT", 2), rterr.ViolationForeignKey)
	e.MustInsert(TableMain, "ID", 3, "PARENT", 1)
}

// addNotNullColumnFails adds a NOT NULL column without default to a table
// with rows, which fails and leaves the table as it was.
func addNotNullColumnFails(e *Env) {
	e.MustApply(Schema(domains(), mainTable(Field("NAME", "C5"))))
	e.MustInsert(TableMain, "ID", 1, "NAME", "x")
	e.AssertViolation(e.Apply(Schema(domains(), mainTable(Field("NAME", "C5"), NotNull("REQ", "I4")))), rterr.ViolationNotNull)
	e.AssertCatalog()
	e.AssertRows([][]string{{"1", "x"}}, TableMain, "ID", "NAME")
	// On an empty table the same change succeeds.
	if err := e.Exec("DELETE FROM " + e.D.QuoteIdent(TableMain)); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(Schema(domains(), mainTable(Field("NAME", "C5"), NotNull("REQ", "I4"))))
	e.AssertViolation(e.Insert(TableMain, "ID", 1), rterr.ViolationNotNull)
}

func withLength(name string, n int) func(map[string]*model.Domain) {
	return func(m map[string]*model.Domain) { m[name].Length = n }
}

// charLength makes a CHAR domain longer and shorter and checks that the
// limit counts characters, not bytes.
func charLength(e *Env) {
	s := func(n int) *model.Schema {
		return Schema(domains(withLength("C3", n)), mainTable(Field("NAME", "C3")))
	}
	e.MustApply(s(3))
	e.MustInsert(TableMain, "ID", 1, "NAME", "abc")
	e.MustInsert(TableMain, "ID", 2, "NAME", "")
	e.Accepts(TableMain, "NAME", "äöü")
	e.Rejects(TableMain, "NAME", "äöüx", rterr.ViolationCheck)

	e.MustApply(s(5))
	e.Accepts(TableMain, "NAME", "äöüäö")
	e.Rejects(TableMain, "NAME", "äöüäöx", rterr.ViolationCheck)
	e.MustInsert(TableMain, "ID", 3, "NAME", "abcd")

	// Shorter while a value is too long: fails and changes nothing.
	e.AssertViolation(e.Apply(s(3)), rterr.ViolationCheck)
	e.AssertCatalog()
	e.Accepts(TableMain, "NAME", "äöüäö")

	if err := e.Exec("DELETE FROM " + e.D.QuoteIdent(TableMain) + " WHERE " + e.D.QuoteIdent("ID") + " = 3"); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(s(4))
	e.Accepts(TableMain, "NAME", "äöüä")
	e.Rejects(TableMain, "NAME", "äöüäö", rterr.ViolationCheck)
	e.AssertRows([][]string{{"1", "abc"}, {"2", ""}}, TableMain, "ID", "NAME")
}

func values(name string, vals ...string) func(map[string]*model.Domain) {
	return func(m map[string]*model.Domain) {
		m[name].Values = nil
		for _, v := range vals {
			m[name].Values = append(m[name].Values, model.FixedValue{Value: v})
		}
	}
}

// fixedValues adds and removes fixed values of CHAR and INT4 columns.
func fixedValues(e *Env) {
	s := func(chars, ints []string) *model.Schema {
		return Schema(domains(values("C3", chars...), values("I4", ints...)), mainTable(Field("CODE", "C3"), Field("NUM", "I4")))
	}
	e.MustApply(s([]string{"A", "B"}, []string{"1", "2"}))
	e.MustInsert(TableMain, "ID", 1, "CODE", "B", "NUM", 2)
	e.Accepts(TableMain, "CODE", "A")
	e.Rejects(TableMain, "CODE", "C", rterr.ViolationCheck)
	e.Rejects(TableMain, "NUM", "3", rterr.ViolationCheck)
	e.Rejects(TableMain, "CODE", "", rterr.ViolationCheck)

	e.MustApply(s([]string{"A", "B", "C"}, []string{"1", "2", "3"}))
	e.Accepts(TableMain, "CODE", "C")
	e.Accepts(TableMain, "NUM", "3")

	// Removing a value that is in use fails.
	e.AssertViolation(e.Apply(s([]string{"A", "C"}, []string{"1", "2", "3"})), rterr.ViolationCheck)
	e.AssertCatalog()
	e.Accepts(TableMain, "CODE", "B")

	// Without fixed values every value fits.
	e.MustApply(s(nil, nil))
	e.Accepts(TableMain, "CODE", "Z")
	e.Accepts(TableMain, "NUM", "-5")
	e.AssertRows([][]string{{"1", "B", "2"}}, TableMain, "ID", "CODE", "NUM")
}

// allowEmpty switches allowEmpty of CHAR and STRING domains.
func allowEmpty(e *Env) {
	s := func(allow bool) *model.Schema {
		set := func(m map[string]*model.Domain) {
			m["C3"].AllowEmpty = model.Some(allow)
			m["STR"].AllowEmpty = model.Some(allow)
		}
		return Schema(domains(set), mainTable(Field("CODE", "C3"), Field("TEXT", "STR")))
	}
	e.MustApply(s(true))
	e.MustInsert(TableMain, "ID", 1, "CODE", "", "TEXT", "")
	e.AssertViolation(e.Apply(s(false)), rterr.ViolationCheck)
	e.AssertCatalog()

	if err := e.Exec("UPDATE " + e.D.QuoteIdent(TableMain) + " SET " + e.D.QuoteIdent("CODE") + " = 'x', " + e.D.QuoteIdent("TEXT") + " = NULL"); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(s(false))
	e.Rejects(TableMain, "CODE", "", rterr.ViolationCheck)
	e.Rejects(TableMain, "TEXT", "", rterr.ViolationCheck)
	e.Accepts(TableMain, "TEXT", " ")
	e.MustInsert(TableMain, "ID", 2) // null is no empty string

	e.MustApply(s(true))
	e.Accepts(TableMain, "CODE", "")
	e.Accepts(TableMain, "TEXT", "")
	e.AssertRows([][]string{{"1", "x", Null}, {"2", Null, Null}}, TableMain, "ID", "CODE", "TEXT")
}

// notNull sets and drops NOT NULL.
func notNull(e *Env) {
	s := func(required bool) *model.Schema {
		f := Field("NAME", "C5")
		f.NotNull = required
		return Schema(domains(), mainTable(f))
	}
	e.MustApply(s(false))
	e.MustInsert(TableMain, "ID", 1)
	e.AssertViolation(e.Apply(s(true)), rterr.ViolationNotNull)
	e.AssertCatalog()

	if err := e.Exec("UPDATE " + e.D.QuoteIdent(TableMain) + " SET " + e.D.QuoteIdent("NAME") + " = ''"); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(s(true))
	e.AssertViolation(e.Insert(TableMain, "ID", 2), rterr.ViolationNotNull)
	e.MustInsert(TableMain, "ID", 2, "NAME", "")

	e.MustApply(s(false))
	e.MustInsert(TableMain, "ID", 3)
	e.AssertRows([][]string{{"1", ""}, {"2", ""}, {"3", Null}}, TableMain, "ID", "NAME")
}

// integerKeyNull checks that a null key is rejected in tables whose only
// key column has an integer storage type; SQLite would number it if the
// column were the alias of the rowid. Rebuilds that switch between one and
// two key columns keep the data and the expected layout, and the integer
// key of a tenant-specific table is never the only key.
func integerKeyNull(e *Env) {
	keys := []struct {
		dom   string
		value any
		text  string
	}{{"I4", 1, "1"}, {"I8", int64(2), "2"}, {"D52", "1.50", "1.50"}, {"B", true, "true"}}
	var tables []*model.Table
	for _, k := range keys {
		tables = append(tables, Table("/TRDT/KEY_"+k.dom, []string{"K"}, Field("K", k.dom), Field("NAME", "C5")))
	}
	e.MustApply(Schema(domains(), tables...))
	for _, k := range keys {
		table := "/TRDT/KEY_" + k.dom
		q, key := e.D.QuoteIdent(table), e.D.QuoteIdent("K")
		e.MustInsert(table, "K", k.value, "NAME", "one")
		e.AssertViolation(e.Insert(table, "NAME", "two"), rterr.ViolationNotNull)
		e.AssertViolation(e.Exec("INSERT INTO "+q+" ("+key+") VALUES (NULL)"), rterr.ViolationNotNull)
		e.AssertViolation(e.Exec("UPDATE "+q+" SET "+key+" = NULL"), rterr.ViolationNotNull)
		e.AssertRows([][]string{{k.text, "one"}}, table, "K", "NAME")
	}
	e.AssertCatalog()

	single := func() *model.Schema { return Schema(domains(), mainTable(Field("SUB", "I4"), Field("NAME", "C5"))) }
	e.MustApply(single())
	e.MustInsert(TableMain, "ID", 1, "SUB", 1, "NAME", "a")
	e.AssertViolation(e.Insert(TableMain, "SUB", 2), rterr.ViolationNotNull)
	composite := mainTable(Field("SUB", "I4"), Field("NAME", "C5"))
	composite.PrimaryKey = []string{"ID", "SUB"}
	e.MustApply(Schema(domains(), composite))
	e.MustInsert(TableMain, "ID", 1, "SUB", 2, "NAME", "b")
	e.AssertViolation(e.Insert(TableMain, "SUB", 3), rterr.ViolationNotNull)
	if err := e.Exec("DELETE FROM " + e.D.QuoteIdent(TableMain) + " WHERE " + e.D.QuoteIdent("SUB") + " = 2"); err != nil {
		e.T.Fatal(err)
	}
	e.MustApply(single())
	e.AssertViolation(e.Insert(TableMain, "SUB", 3), rterr.ViolationNotNull)
	e.AssertRows([][]string{{"1", "1", "a"}}, TableMain, "ID", "SUB", "NAME")

	// Becoming tenant-specific recreates the table.
	tenants := Table(model.TenantTable, []string{model.TenantTableKey}, model.Field{Name: model.TenantTableKey, Domain: model.TenantDomain})
	tenant := mainTable(Field("NAME", "C5"))
	tenant.TenantSpecific = true
	tenantDomain := func(m map[string]*model.Domain) {
		m["TENANT"] = &model.Domain{Name: model.TenantDomain, Type: model.Char, Length: 16}
	}
	e.MustApply(Schema(domains(tenantDomain), tenants, tenant))
	e.MustInsert(model.TenantTable, model.TenantTableKey, "T1")
	e.MustInsert(TableMain, model.TenantField, "T1", "ID", 2, "NAME", "c")
	e.AssertViolation(e.Insert(TableMain, model.TenantField, "T1", "NAME", "d"), rterr.ViolationNotNull)
	e.AssertRows([][]string{{"2", "c"}}, TableMain, "ID", "NAME")
}

// changeDefaults switches a default between none, a value, the empty
// string and back, on the field and through the domain.
func changeDefaults(e *Env) {
	s := func(field, domain model.Default) *model.Schema {
		set := func(m map[string]*model.Domain) { m["C5"].Default = domain }
		return Schema(domains(set), mainTable(WithDefault(Field("NAME", "C5"), field), WithDefault(Field("NUM", "I8"), field2(field))))
	}
	id := 0
	check := func(want string, wantNum string) {
		e.T.Helper()
		id++
		e.MustInsert(TableMain, "ID", id)
		got := e.Rows(TableMain, "ID", "NAME", "NUM")
		last := got[len(got)-1]
		if last[1] != want || last[2] != wantNum {
			e.T.Fatalf("defaults %q/%q, want %q/%q", last[1], last[2], want, wantNum)
		}
	}
	e.MustApply(s(model.NoDefault(), model.NoDefault()))
	check(Null, Null)
	e.MustApply(s(model.ValueDefault("abc"), model.NoDefault()))
	check("abc", "12")
	e.MustApply(s(model.ValueDefault(""), model.NoDefault()))
	check("", "0")
	e.MustApply(s(model.NoDefault(), model.ValueDefault("dom")))
	check("dom", Null)
	e.MustApply(s(model.NoDefault(), model.NoDefault()))
	check(Null, Null)
}

// field2 derives the default of the INT8 column from that of the CHAR
// column: a value becomes its length.
func field2(d model.Default) model.Default {
	if d.Kind == model.DefaultValue {
		if d.Value == "" {
			return model.ValueDefault("0")
		}
		return model.ValueDefault(strconv.Itoa(len(d.Value) * 4))
	}
	return d
}

// decimalScaleIncrease makes a DEC domain more precise.
func decimalScaleIncrease(e *Env) {
	s := func(p, sc int) *model.Schema {
		set := func(m map[string]*model.Domain) { m["D52"].Length, m["D52"].Decimals = p, sc }
		return Schema(domains(set), mainTable(Field("AMOUNT", "D52")))
	}
	e.MustApply(s(5, 2))
	e.MustInsert(TableMain, "ID", 1, "AMOUNT", "1.25")
	e.MustInsert(TableMain, "ID", 2, "AMOUNT", "-999.99")
	e.MustApply(s(7, 3))
	e.AssertRows([][]string{{"1", "1.250"}, {"2", "-999.990"}}, TableMain, "ID", "AMOUNT")
	e.Accepts(TableMain, "AMOUNT", "9999.999")
	e.Rejects(TableMain, "AMOUNT", "10000.000", rterr.ViolationCheck)
	e.MustApply(s(9, 3))
	e.Accepts(TableMain, "AMOUNT", "999999.999")
	e.AssertRows([][]string{{"1", "1.250"}, {"2", "-999.990"}}, TableMain, "ID", "AMOUNT")
}

// decimalScaleReduction makes a DEC domain less precise: the values are
// rounded half away from zero, as the language rounds with as.
func decimalScaleReduction(e *Env) {
	s := func(p, sc int) *model.Schema {
		set := func(m map[string]*model.Domain) { m["D52"].Length, m["D52"].Decimals = p, sc }
		return Schema(domains(set), mainTable(Field("AMOUNT", "D52")))
	}
	e.MustApply(s(5, 2))
	for i, v := range []string{"1.25", "-1.25", "1.24", "-1.24", "1.26", "-1.26", "0.05", "-0.05", "0.04", "999.95", "-999.95"} {
		e.MustInsert(TableMain, "ID", i+1, "AMOUNT", v)
	}
	e.MustApply(s(5, 1))
	e.AssertRows([][]string{{"1", "1.3"}, {"2", "-1.3"}, {"3", "1.2"}, {"4", "-1.2"}, {"5", "1.3"}, {"6", "-1.3"},
		{"7", "0.1"}, {"8", "-0.1"}, {"9", "0.0"}, {"10", "1000.0"}, {"11", "-1000.0"}}, TableMain, "ID", "AMOUNT")
	e.MustApply(s(5, 0))
	e.AssertRows([][]string{{"1", "1"}, {"2", "-1"}, {"3", "1"}, {"4", "-1"}, {"5", "1"}, {"6", "-1"},
		{"7", "0"}, {"8", "0"}, {"9", "0"}, {"10", "1000"}, {"11", "-1000"}}, TableMain, "ID", "AMOUNT")
	e.Accepts(TableMain, "AMOUNT", "99999")
	e.Rejects(TableMain, "AMOUNT", "100000", rterr.ViolationCheck)
}

// widerInteger changes the base type of a column from INT4 to INT8.
func widerInteger(e *Env) {
	s := func(t model.BaseType) *model.Schema {
		set := func(m map[string]*model.Domain) { m["I4"].Type = t }
		return Schema(domains(set), mainTable(Field("NUM", "I4")))
	}
	e.MustApply(s(model.Int4))
	e.MustInsert(TableMain, "ID", 1, "NUM", -2147483648)
	e.Rejects(TableMain, "NUM", "2147483648", rterr.ViolationCheck)
	e.MustApply(s(model.Int8))
	e.Accepts(TableMain, "NUM", "2147483648")
	e.MustInsert(TableMain, "ID", 2, "NUM", int64(1)<<40)
	e.AssertRows([][]string{{"1", "-2147483648"}, {"2", "1099511627776"}}, TableMain, "ID", "NUM")
}

// typeChange is the change of the base type of a column with rows.
type typeChange struct {
	from, to *model.Domain
	def      model.Default // default of the field before and after
	values   []string      // canonical values of the old type
	want     []string      // canonical values of the new type, nil if the change fails
	fails    rterr.ViolationKind
	rejected bool // the planner rejects the change
}

// baseTypeChange changes the base type of columns with rows. The values
// must be converted the same way on every database, or the change must
// fail the same way.
func baseTypeChange(e *Env) {
	cases := map[string]typeChange{
		"INT4 to INT8":         {from: Dom("V", model.Int4, 0, 0), to: Dom("V", model.Int8, 0, 0), values: []string{"12", "-5"}, want: []string{"12", "-5"}},
		"INT4 to DEC":          {from: Dom("V", model.Int4, 0, 0), to: Dom("V", model.Dec, 10, 2), values: []string{"12", "-5"}, want: []string{"12.00", "-5.00"}},
		"INT8 to DEC too long": {from: Dom("V", model.Int8, 0, 0), to: Dom("V", model.Dec, 5, 2), values: []string{"1000"}, fails: rterr.ViolationCheck},
		"DEC to INT8":          {from: Dom("V", model.Dec, 5, 2), to: Dom("V", model.Int8, 0, 0), values: []string{"12.34", "-12.50", "0.50", "999.99"}, want: []string{"12", "-13", "1", "1000"}},
		"DEC to INT4":          {from: Dom("V", model.Dec, 4, 0), to: Dom("V", model.Int4, 0, 0), values: []string{"9999"}, want: []string{"9999"}},
		"DEC scale overflow":   {from: Dom("V", model.Dec, 18, 0), to: Dom("V", model.Dec, 18, 1), values: []string{"999999999999999999"}, fails: rterr.ViolationCheck},
		"DEC to DEC scale":     {from: Dom("V", model.Dec, 5, 0), to: Dom("V", model.Dec, 7, 2), values: []string{"12"}, want: []string{"12.00"}},
		"INT4 with default to DEC": {from: Dom("V", model.Int4, 0, 0), to: Dom("V", model.Dec, 10, 2), def: model.ValueDefault("7"),
			values: []string{"12"}, want: []string{"12.00"}},
		"CHAR to STRING":          {from: Dom("V", model.Char, 5, 0), to: Dom("V", model.String, 0, 0), values: []string{"äöü", ""}, want: []string{"äöü", ""}},
		"STRING to CHAR":          {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Char, 3, 0), values: []string{"äöü", ""}, want: []string{"äöü", ""}},
		"STRING to CHAR too long": {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Char, 3, 0), values: []string{"äöüx"}, fails: rterr.ViolationCheck},
		"DATE to TIMESTAMP": {from: Dom("V", model.Date, 0, 0), to: Dom("V", model.Timestamp, 0, 0), values: []string{"2026-01-02"},
			want: []string{"2026-01-02T00:00:00.000000Z"}},
		"TIMESTAMP to DATE": {from: Dom("V", model.Timestamp, 0, 0), to: Dom("V", model.Date, 0, 0), values: []string{"2026-01-02T23:30:00.000000Z"},
			want: []string{"2026-01-02"}},
		"INT4 to STRING": {from: Dom("V", model.Int4, 0, 0), to: Dom("V", model.String, 0, 0), values: []string{"1234", "-5", "0"},
			want: []string{"1234", "-5", "0"}},
		"INT8 to CHAR too long": {from: Dom("V", model.Int8, 0, 0), to: Dom("V", model.Char, 3, 0), values: []string{"1234"}, fails: rterr.ViolationCheck},
		"DEC to STRING": {from: Dom("V", model.Dec, 5, 2), to: Dom("V", model.String, 0, 0), values: []string{"12.34", "-12.30", "0.05", "-0.05", "0.00", "999.99"},
			want: []string{"12.34", "-12.30", "0.05", "-0.05", "0.00", "999.99"}},
		"DEC to CHAR": {from: Dom("V", model.Dec, 18, 3), to: Dom("V", model.Char, 20, 0), values: []string{"123456789012345.678", "-123456789012345.678", "-0.001"},
			want: []string{"123456789012345.678", "-123456789012345.678", "-0.001"}},
		"DEC without decimals to STRING": {from: Dom("V", model.Dec, 5, 0), to: Dom("V", model.String, 0, 0), values: []string{"12", "-7"}, want: []string{"12", "-7"}},
		"DEC to CHAR too long":           {from: Dom("V", model.Dec, 5, 2), to: Dom("V", model.Char, 4, 0), values: []string{"12.34"}, fails: rterr.ViolationCheck},
		"BOOL to STRING":                 {from: Dom("V", model.Bool, 0, 0), to: Dom("V", model.String, 0, 0), values: []string{"true", "false"}, want: []string{"true", "false"}},
		"DATE to STRING": {from: Dom("V", model.Date, 0, 0), to: Dom("V", model.String, 0, 0), values: []string{"2026-01-02", "0001-01-01"},
			want: []string{"2026-01-02", "0001-01-01"}},
		"TIMESTAMP to CHAR": {from: Dom("V", model.Timestamp, 0, 0), to: Dom("V", model.Char, 27, 0),
			values: []string{"2026-01-02T23:30:00.000000Z", "0001-01-01T00:00:00.000001Z"},
			want:   []string{"2026-01-02T23:30:00.000000Z", "0001-01-01T00:00:00.000001Z"}},
		"UUID to CHAR": {from: Dom("V", model.UUID, 0, 0), to: Dom("V", model.Char, 36, 0), values: []string{"0f8fad5b-d9cb-469f-a165-70867728950e"},
			want: []string{"0f8fad5b-d9cb-469f-a165-70867728950e"}},
		"CHAR to INT4":      {from: Dom("V", model.Char, 5, 0), to: Dom("V", model.Int4, 0, 0), rejected: true},
		"STRING to DEC":     {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Dec, 10, 2), rejected: true},
		"STRING to BOOL":    {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Bool, 0, 0), rejected: true},
		"STRING to DATE":    {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Date, 0, 0), rejected: true},
		"CHAR to UUID":      {from: Dom("V", model.Char, 36, 0), to: Dom("V", model.UUID, 0, 0), rejected: true},
		"BOOL to INT4":      {from: Dom("V", model.Bool, 0, 0), to: Dom("V", model.Int4, 0, 0), rejected: true},
		"INT4 to BOOL":      {from: Dom("V", model.Int4, 0, 0), to: Dom("V", model.Bool, 0, 0), rejected: true},
		"DATE to INT8":      {from: Dom("V", model.Date, 0, 0), to: Dom("V", model.Int8, 0, 0), rejected: true},
		"BLOB to STRING":    {from: Dom("V", model.Blob, 0, 0), to: Dom("V", model.String, 0, 0), rejected: true},
		"STRING to BLOB":    {from: Dom("V", model.String, 0, 0), to: Dom("V", model.Blob, 0, 0), rejected: true},
		"TIMESTAMP to INT8": {from: Dom("V", model.Timestamp, 0, 0), to: Dom("V", model.Int8, 0, 0), rejected: true},
	}
	for name, c := range cases {
		e.T.Run(name, func(t *testing.T) {
			t.Parallel()
			e := Open(t, e.D)
			s := func(d *model.Domain) *model.Schema {
				doms := []*model.Domain{Dom("ID", model.Int4, 0, 0), d}
				f := Field("V", "V")
				if c.def.Kind == model.DefaultValue {
					// The default in the form of each type.
					v := c.def.Value
					if d.Type == model.Dec {
						v += "." + strings.Repeat("0", d.Decimals)
					}
					f.Default = model.ValueDefault(strings.TrimSuffix(v, "."))
				}
				return Schema(doms, mainTable(f))
			}
			from, to := *c.from, *c.to
			e.MustApply(s(&from))
			if c.rejected {
				_, err := planner.Build(e.D, plan.Upgrade, e.Schema, s(&to), nil)
				if errs := rterr.All[*rterr.ValidationError](err); len(errs) != 1 || errs[0].Code != rterr.CodeTypeChange {
					t.Fatalf("planning %s: got %v, want a %s error", name, err, rterr.CodeTypeChange)
				}
				return
			}
			for i, v := range c.values {
				e.MustInsert(TableMain, "ID", i+1, "V", v)
			}
			if c.want == nil {
				e.AssertViolation(e.Apply(s(&to)), c.fails)
				e.AssertCatalog()
				return
			}
			e.MustApply(s(&to))
			var want [][]string
			for i, v := range c.want {
				want = append(want, []string{strconv.Itoa(i + 1), v})
			}
			e.AssertRows(want, TableMain, "ID", "V")
		})
	}
}

// dropColumnAndPrimaryKey drops a column and extends the primary key.
func dropColumnAndPrimaryKey(e *Env) {
	e.MustApply(Schema(domains(), mainTable(Field("NAME", "C5"), Field("OLD", "STR"), Field("SUB", "C3"))))
	e.MustInsert(TableMain, "ID", 1, "NAME", "a", "OLD", "gone", "SUB", "x")
	e.MustInsert(TableMain, "ID", 2, "NAME", "b", "SUB", "y")
	t := mainTable(Field("NAME", "C5"), Field("SUB", "C3"))
	t.PrimaryKey = []string{"ID", "SUB"}
	e.MustApply(Schema(domains(), t))
	e.AssertRows([][]string{{"1", "a", "x"}, {"2", "b", "y"}}, TableMain, "ID", "NAME", "SUB")
	e.MustInsert(TableMain, "ID", 1, "NAME", "c", "SUB", "z")
	e.AssertViolation(e.Insert(TableMain, "ID", 1, "SUB", "z"), rterr.ViolationUnique)
	e.AssertViolation(e.Insert(TableMain, "ID", 5), rterr.ViolationNotNull)
}

// dropTable drops a table that another one references, together with the
// reference.
func dropTable(e *Env) {
	e.MustApply(parentChild(childFK))
	e.MustInsert(TableParent, "ID", 1, "SUB", "A")
	e.MustInsert(TableChild, "ID", 1, "P_ID", 1, "P_SUB", "A")
	s := parentChild()
	delete(s.Tables, TableParent)
	e.MustApply(s)
	e.MustInsert(TableChild, "ID", 2, "P_ID", 9, "P_SUB", "Z")
	e.AssertRows([][]string{{"1", "1"}, {"2", "9"}}, TableChild, "ID", "P_ID")
}

// violations inserts raw values past the limits of every type, bypassing
// Encode, and checks how the database errors are classified.
func violations(e *Env) {
	e.MustApply(Schema(domains(), Table(TableMain, []string{"ID"}, columnsOf(allTypes, Field)...),
		Table(TableParent, []string{"ID"}, Field("ID", "ID"), NotNull("NAME", "C5"))))
	e.Rejects(TableMain, "V_C5", "abcdef", rterr.ViolationCheck)
	e.Accepts(TableMain, "V_C5", "äöüäö")
	e.Rejects(TableMain, "V_I4", "2147483648", rterr.ViolationCheck)
	e.Rejects(TableMain, "V_I4", "-2147483649", rterr.ViolationCheck)
	e.Rejects(TableMain, "V_D52", "1000.00", rterr.ViolationCheck)
	e.Accepts(TableMain, "V_D52", "-999.99")
	e.Rejects(TableMain, "V_DT", "2026-02-30", rterr.ViolationCheck)
	e.Accepts(TableMain, "V_DT", "2024-02-29")
	e.MustInsert(TableMain, "ID", 1)
	e.AssertViolation(e.Insert(TableMain, "ID", 1), rterr.ViolationUnique)
	e.AssertViolation(e.Exec("INSERT INTO "+e.D.QuoteIdent(TableParent)+" ("+e.D.QuoteIdent("ID")+") VALUES (1)"), rterr.ViolationNotNull)
	e.AssertRows([][]string{{"1"}}, TableMain, "ID")
}

// encodeRejects checks that Encode rejects values before they reach the
// database.
func encodeRejects(e *Env) {
	e.MustApply(Schema(domains(), Table(TableMain, []string{"ID"}, columnsOf(allTypes, Field)...)))
	for _, c := range []struct {
		col string
		v   any
	}{
		{"V_C5", "abcdef"},
		{"V_I4", int64(1) << 31},
		{"V_I4", "x"},
		{"V_I8", "9223372036854775808"},
		{"V_D52", "1000"},
		{"V_D52", "1.234"},
		{"V_DT", "2026-02-30"},
		{"V_TS", "2026-01-01"},
		{"V_B", "yes"},
		{"V_U", "not-a-uuid"},
		{"V_BL", 5},
		{"V_STR", 1.5},
	} {
		if _, err := e.D.Encode(e.Domain(TableMain, c.col), c.v); err == nil {
			e.T.Errorf("Encode %s %#v: no error", c.col, c.v)
		}
	}
	if v, err := e.D.Encode(e.Domain(TableMain, "V_C5"), nil); err != nil || v != nil {
		e.T.Errorf("Encode nil = %#v, %v", v, err)
	}
}

// transactPanic panics in the function of Transact, with and without DDL:
// the panic reaches the caller, the transaction is rolled back, and it
// released its locks and its connection at once, so that the next
// transaction that writes finishes. The context of the panicking call
// stays open until then: database/sql would otherwise roll back on its
// cancellation and hide a leak. The timeouts turn a regression into a
// failure instead of a hang.
func transactPanic(e *Env) {
	e.DB.SetMaxOpenConns(1)
	e.MustApply(Schema(domains(), mainTable()))
	insert := func(tx *sql.Tx, ctx context.Context, id int) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO "+e.D.QuoteIdent(TableMain)+" ("+e.D.QuoteIdent("ID")+") VALUES ("+e.D.Placeholder(1)+")", id)
		return err
	}
	for i, ddl := range []bool{false, true} {
		panicCtx, cancelPanic := context.WithTimeout(e.Ctx, 20*time.Second)
		start := time.Now()
		got := func() (r any) {
			defer func() { r = recover() }()
			_ = e.D.Transact(panicCtx, e.DB, dialect.TxOptions{DDL: ddl}, func(tx *sql.Tx) error {
				if err := insert(tx, panicCtx, 1); err != nil {
					e.T.Errorf("inserting: %v", err)
				}
				panic("defect")
			})
			return nil
		}()
		if got != "defect" {
			e.T.Fatalf("DDL %v: recovered %v, want the panic of the function", ddl, got)
		}
		if d := time.Since(start); d > 5*time.Second {
			e.T.Fatalf("DDL %v: the panic took %v to leave Transact", ddl, d)
		}
		ctx, cancel := context.WithTimeout(e.Ctx, 5*time.Second)
		err := e.D.Transact(ctx, e.DB, dialect.TxOptions{}, func(tx *sql.Tx) error { return insert(tx, ctx, 10+i) })
		cancel()
		cancelPanic()
		if err != nil {
			e.T.Fatalf("DDL %v: the transaction after the panic: %v", ddl, err)
		}
	}
	e.AssertRows([][]string{{"10"}, {"11"}}, TableMain, "ID")
}

// cachedStatementsAfterDDL runs the same statement texts on several
// connections of the pool held at the same time, before and after schema
// changes that change the types of the columns they use, and after a schema
// change that fails. On PostgreSQL the connections cache prepared
// statements, which must not outlive the layout they describe.
func cachedStatementsAfterDDL(e *Env) {
	const conns = 3
	e.DB.SetMaxIdleConns(2 * conns)
	s := func(id, v *model.Domain) *model.Schema {
		return Schema([]*model.Domain{id, v}, mainTable(Field("V", "V")))
	}
	tab, id, v := e.D.QuoteIdent(TableMain), e.D.QuoteIdent("ID"), e.D.QuoteIdent("V")
	insert := "INSERT INTO " + tab + " (" + id + ", " + v + ") VALUES (" + e.D.Placeholder(1) + ", " + e.D.Placeholder(2) + ")"
	byID := "SELECT " + v + ", " + id + " FROM " + tab + " WHERE " + id + " = " + e.D.Placeholder(1)
	all := "SELECT " + id + ", " + v + " FROM " + tab + " ORDER BY " + id

	var want [][]string
	// use inserts a row on each of the held connections and reads it back
	// by its key and with all rows, always with the same texts.
	use := func(phase string, row func(i int) (any, any)) {
		e.T.Helper()
		idDom, vDom := e.Domain(TableMain, "ID"), e.Domain(TableMain, "V")
		held := make([]*sql.Conn, conns)
		for i := range held {
			c, err := e.DB.Conn(e.Ctx)
			if err != nil {
				e.T.Fatal(err)
			}
			defer c.Close()
			held[i] = c
		}
		for i, c := range held {
			k, x := row(i)
			encK, err := e.D.Encode(idDom, k)
			if err != nil {
				e.T.Fatal(err)
			}
			encX, err := e.D.Encode(vDom, x)
			if err != nil {
				e.T.Fatal(err)
			}
			if _, err := c.ExecContext(e.Ctx, insert, encK, encX); err != nil {
				e.T.Fatalf("%s, connection %d: insert: %v", phase, i, err)
			}
			want = append(want, []string{e.text(idDom, encK), e.text(vDom, encX)})
			var rawV, rawID any
			if err := c.QueryRowContext(e.Ctx, byID, encK).Scan(&rawV, &rawID); err != nil {
				e.T.Fatalf("%s, connection %d: select by key: %v", phase, i, err)
			}
			if got := e.text(vDom, rawV); got != want[len(want)-1][1] {
				e.T.Fatalf("%s, connection %d: select by key: %s", phase, i, got)
			}
			rows, err := c.QueryContext(e.Ctx, all)
			if err != nil {
				e.T.Fatalf("%s, connection %d: select all: %v", phase, i, err)
			}
			var got [][]string
			for rows.Next() {
				if err := rows.Scan(&rawID, &rawV); err != nil {
					e.T.Fatalf("%s, connection %d: select all: %v", phase, i, err)
				}
				got = append(got, []string{e.text(idDom, rawID), e.text(vDom, rawV)})
			}
			if err := rows.Close(); err != nil {
				e.T.Fatal(err)
			}
			if err := rows.Err(); err != nil {
				e.T.Fatalf("%s, connection %d: select all: %v", phase, i, err)
			}
			if !reflect.DeepEqual(got, want) {
				e.T.Fatalf("%s, connection %d: select all:\ngot  %q\nwant %q", phase, i, got, want)
			}
		}
	}

	e.MustApply(s(Dom("ID", model.Int4, 0, 0), Dom("V", model.Int4, 0, 0)))
	use("INT4", func(i int) (any, any) { return i + 1, 10 + i })

	e.MustApply(s(Dom("ID", model.Int8, 0, 0), Dom("V", model.Int8, 0, 0)))
	use("INT8", func(i int) (any, any) { return int64(1)<<40 + int64(i), int64(1)<<33 + int64(i) })

	// The change fails on the values of the rows and is rolled back.
	e.AssertViolation(e.Apply(s(Dom("ID", model.Int8, 0, 0), Dom("V", model.Dec, 5, 2))), rterr.ViolationCheck)
	e.AssertCatalog()
	use("after the failed change", func(i int) (any, any) { return int64(1)<<41 + int64(i), int64(1)<<34 + int64(i) })

	// The converted values keep the texts of the numbers.
	e.MustApply(s(Dom("ID", model.Int8, 0, 0), Dom("V", model.String, 0, 0)))
	use("STRING", func(i int) (any, any) { return int64(1)<<42 + int64(i), "v" + strconv.Itoa(i) })
}
