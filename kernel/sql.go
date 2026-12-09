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
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tim-riep/go-runtime/authorization"
	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/lang/bytecode"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/vm"
)

// statement is a database statement of code translated into SQL for one
// dialect, with its bound arguments.
type statement struct {
	text    string
	args    []any
	columns []string        // columns of the rows of select
	domains []*model.Domain // their domains, for decoding
	filters []filterUse     // authorization filters, for the trace
	sums    bool            // the select list has sum columns
}

// filterUse is an authorization filter as the statement used it.
type filterUse struct {
	check     authorization.Check
	columns   map[string]string
	condition string
}

// sqlBuilder writes SQL with numbered placeholders.
type sqlBuilder struct {
	d     dialect.Dialect
	b     strings.Builder
	args  []any
	table *model.Table
	phys  *model.Physical
	// auth are the effective authorizations for filters; nil without user.
	auth    *authorization.Effective
	filters []filterUse
}

func (sb *sqlBuilder) q(name string) string { return sb.d.QuoteIdent(name) }

func (sb *sqlBuilder) domain(column string) (*model.Domain, error) {
	for i := range sb.table.Fields {
		if f := &sb.table.Fields[i]; f.Name == column {
			if d := sb.phys.Domain(f); d != nil {
				return d, nil
			}
		}
	}
	return nil, fmt.Errorf("kernel: %s has no column %s", sb.table.Name, column)
}

// columnPair returns the quoted columns a and b for a comparison of the
// two with each other, rescaled by the dialect so that numbers of different
// scales compare by their value.
func (sb *sqlBuilder) columnPair(a, b string) (string, string, error) {
	da, err := sb.domain(a)
	if err != nil {
		return "", "", err
	}
	dB, err := sb.domain(b)
	if err != nil {
		return "", "", err
	}
	l, r := sb.d.CompareColumns(sb.q(a), da, sb.q(b), dB)
	return l, r, nil
}

// nullable reports whether a column may hold null, as Property.Nullable
// of the OData path does; an unknown column counts as nullable.
func (sb *sqlBuilder) nullable(column string) bool {
	for i := range sb.table.Fields {
		if f := &sb.table.Fields[i]; f.Name == column {
			return !f.NotNull
		}
	}
	return true
}

// value binds a value written into a column. A value the column cannot
// hold is a check violation.
func (sb *sqlBuilder) value(column string, v any) (string, error) {
	d, err := sb.domain(column)
	if err != nil {
		return "", err
	}
	enc, err := sb.d.Encode(d, v)
	if err != nil {
		return "", &vm.DatabaseError{Class: "/RT/CHECK_VIOLATION", Text: fmt.Sprintf("%s.%s: %v", sb.table.Name, column, err), Table: sb.table.Name}
	}
	return sb.bind(enc), nil
}

// compared binds a value compared with a column. A value the column
// cannot hold is bound unchanged. Comparisons with a value go through
// comparison, which compares a number outside the domain by its value.
func (sb *sqlBuilder) compared(column string, v any) (string, error) {
	d, err := sb.domain(column)
	if err != nil {
		return "", err
	}
	enc, err := sb.d.Encode(d, v)
	if err != nil {
		if invalidText(d, v) {
			return "", fmt.Errorf("kernel: %s.%s: a text that is not valid UTF-8 cannot be compared", sb.table.Name, column)
		}
		if _, nul := nulPrefix(d, v); nul {
			return "", fmt.Errorf("kernel: %s.%s: a text with U+0000 cannot be compared", sb.table.Name, column)
		}
		enc = v
	}
	return sb.bind(enc), nil
}

// invalidText reports whether v is a text that is not valid UTF-8 compared
// with a CHAR or STRING column. No stored text is such, since Canonical
// rejects it, and it is never bound: PostgreSQL rejects it with an error.
func invalidText(d *model.Domain, v any) bool {
	s, ok := v.(string)
	return ok && d.Type.IsString() && !utf8.ValidString(s)
}

// nulPrefix reports whether v is a text with the character U+0000 compared
// with a CHAR or STRING column, and returns the text before the first
// U+0000. No stored text holds U+0000, since Canonical rejects it.
func nulPrefix(d *model.Domain, v any) (string, bool) {
	s, ok := v.(string)
	if !ok || !d.Type.IsString() {
		return "", false
	}
	i := strings.IndexByte(s, 0)
	if i < 0 {
		return "", false
	}
	return s[:i], true
}

// verdict is the outcome of fitting a comparison to the domain of a
// column.
type verdict int

const (
	fitBound  verdict = iota // compare with the bound value
	fitNever                 // holds for no row
	fitAlways                // holds for every non-null value
)

var numberPattern = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

func pow10(n int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
}

// fitComparison fits the comparison of a column of domain d with a number
// v outside the domain, so that it gives the mathematical result on every
// database: an integer out of range or a decimal with more places or
// digits than the domain holds becomes a comparison with the nearest
// value the domain can hold, or a constant. op is one of =, <>, <, <=, >
// and >=. Values that are no numbers, and columns of other types, are
// returned unchanged with fitBound.
//
// A text with the character U+0000 compared with a CHAR or STRING column
// is compared by the rule that no stored text holds U+0000: = holds for no
// row, <> for every non-null value, and with P the text before the first
// U+0000, < and <= become <= P, > and >= become > P. This is exact in byte
// order, which every supported database uses for text.
//
// A text that is not valid UTF-8 follows the same rule for = and <>; other
// operators return it unchanged with fitBound, and comparison rejects
// them, so that it is never bound.
func fitComparison(d *model.Domain, op string, v any) (string, any, verdict) {
	if invalidText(d, v) {
		switch op {
		case "=":
			return op, v, fitNever
		case "<>":
			return op, v, fitAlways
		}
		return op, v, fitBound
	}
	if p, ok := nulPrefix(d, v); ok {
		switch op {
		case "=":
			return op, v, fitNever
		case "<>":
			return op, v, fitAlways
		case "<", "<=":
			return "<=", p, fitBound
		case ">", ">=":
			return ">", p, fitBound
		}
		return op, v, fitBound
	}
	scale := 0
	var lo, hi *big.Int
	switch d.Type {
	case model.Int4:
		lo, hi = big.NewInt(math.MinInt32), big.NewInt(math.MaxInt32)
	case model.Int8:
		lo, hi = big.NewInt(math.MinInt64), big.NewInt(math.MaxInt64)
	case model.Dec:
		scale = d.Decimals
		hi = new(big.Int).Sub(pow10(d.Length), big.NewInt(1))
		lo = new(big.Int).Neg(hi)
	default:
		return op, v, fitBound
	}
	var r *big.Rat
	switch x := v.(type) {
	case int:
		r = new(big.Rat).SetInt64(int64(x))
	case int32:
		r = new(big.Rat).SetInt64(int64(x))
	case int64:
		r = new(big.Rat).SetInt64(x)
	case string:
		if !numberPattern.MatchString(x) {
			return op, v, fitBound
		}
		var ok bool
		if r, ok = new(big.Rat).SetString(x); !ok {
			return op, v, fitBound
		}
	default:
		return op, v, fitBound
	}
	r.Mul(r, new(big.Rat).SetInt(pow10(scale)))
	floor, rem := new(big.Int).DivMod(r.Num(), r.Denom(), new(big.Int))
	exact := rem.Sign() == 0
	ceil := floor
	if !exact {
		ceil = new(big.Int).Add(floor, big.NewInt(1))
	}
	var n *big.Int
	switch op {
	case "=":
		if !exact {
			return op, v, fitNever
		}
		n = floor
	case "<>":
		if !exact {
			return op, v, fitAlways
		}
		n = floor
	case ">", ">=":
		if !exact {
			op = ">="
		}
		n = ceil
	case "<", "<=":
		if !exact {
			op = "<="
		}
		n = floor
	default:
		return op, v, fitBound
	}
	above, below := n.Cmp(hi) > 0, n.Cmp(lo) < 0
	switch {
	case above || below:
		switch {
		case op == "=":
			return op, v, fitNever
		case op == "<>":
			return op, v, fitAlways
		case (op == "<" || op == "<=") == above:
			return op, v, fitAlways
		}
		return op, v, fitNever
	case d.Type != model.Dec:
		return op, n.Int64(), fitBound
	}
	return op, new(big.Rat).SetFrac(n, pow10(scale)).FloatString(scale), fitBound
}

// comparison writes the comparison of a column with a value, "col op ph"
// without parentheses. A number outside the domain of the column is
// compared by its value (see fitComparison): a comparison that holds for
// no row is "col <> col", one that holds for every non-null value is
// "col = col". A text with U+0000 follows the rule of fitComparison and is
// never bound, and so is a text that is not valid UTF-8: compared with an
// ordering operator, it is an error. Other values the column cannot hold
// are bound unchanged.
func (sb *sqlBuilder) comparison(column, op string, v any) (string, error) {
	d, err := sb.domain(column)
	if err != nil {
		return "", err
	}
	col := sb.q(column)
	if enc, err := sb.d.Encode(d, v); err == nil {
		return col + " " + op + " " + sb.bind(enc), nil
	}
	fop, fv, vd := fitComparison(d, op, v)
	switch vd {
	case fitNever:
		return col + " <> " + col, nil
	case fitAlways:
		return col + " = " + col, nil
	}
	if invalidText(d, v) {
		return "", fmt.Errorf("kernel: %s.%s: a text that is not valid UTF-8 cannot be compared", sb.table.Name, column)
	}
	enc, err := sb.d.Encode(d, fv)
	if err != nil {
		if _, nul := nulPrefix(d, v); nul {
			// The prefix may be longer than a CHAR column holds; it is
			// still the right bound in byte order.
			enc = fv
		} else {
			fop, enc = op, v
		}
	}
	return col + " " + fop + " " + sb.bind(enc), nil
}

// members binds the values of an IN list compared with a column and
// returns their placeholders. Values that no row can equal are left out.
func (sb *sqlBuilder) members(column string, vals []any) ([]string, error) {
	d, err := sb.domain(column)
	if err != nil {
		return nil, err
	}
	var phs []string
	for _, v := range vals {
		enc, err := sb.d.Encode(d, v)
		if err != nil {
			_, fv, vd := fitComparison(d, "=", v)
			if vd == fitNever {
				continue
			}
			if enc, err = sb.d.Encode(d, fv); err != nil {
				enc = v
			}
		}
		phs = append(phs, sb.bind(enc))
	}
	return phs, nil
}

func (sb *sqlBuilder) bind(v any) string {
	sb.args = append(sb.args, v)
	return sb.d.Placeholder(len(sb.args))
}

func (sb *sqlBuilder) write(parts ...string) {
	for _, p := range parts {
		sb.b.WriteString(p)
	}
}

// tenantFilter restricts statements on tables of tenants to the tenant of
// the execution.
func (sb *sqlBuilder) tenantFilter(tenant string) []string {
	if !sb.table.TenantSpecific {
		return nil
	}
	return []string{sb.q(model.TenantField) + " = " + sb.bind(tenant)}
}

var sqlOps = map[bytecode.CondOp]string{bytecode.CEq: " = ", bytecode.CNe: " <> ", bytecode.CLt: " < ", bytecode.CLe: " <= ", bytecode.CGt: " > ", bytecode.CGe: " >= "}

// cond writes a condition; null never satisfies a comparison, also below
// not. Two number fields compare by their value, whatever their scales.
func (sb *sqlBuilder) cond(q *bytecode.Query, i int, params []any) (string, error) {
	c := &q.Conds[i]
	switch c.Op {
	case bytecode.CAnd, bytecode.COr:
		a, err := sb.cond(q, c.Kids[0], params)
		if err != nil {
			return "", err
		}
		b, err := sb.cond(q, c.Kids[1], params)
		if err != nil {
			return "", err
		}
		op := " AND "
		if c.Op == bytecode.COr {
			op = " OR "
		}
		return "(" + a + op + b + ")", nil
	case bytecode.CNot:
		a, err := sb.cond(q, c.Kids[0], params)
		if err != nil {
			return "", err
		}
		return "NOT " + a, nil
	case bytecode.CAuth:
		return sb.authFilter(&q.Auths[c.Auth], params)
	case bytecode.CIsNull:
		return "(" + sb.q(c.Field) + " IS NULL)", nil
	case bytecode.CIsEmpty:
		ph, err := sb.compared(c.Field, "")
		return "(" + sb.q(c.Field) + " = " + ph + ")", err
	case bytecode.CIn:
		vals, _ := params[c.Param].([]any)
		if len(vals) == 0 {
			return "(1 = 0)", nil
		}
		phs, err := sb.members(c.Field, vals)
		if err != nil {
			return "", err
		}
		if len(phs) == 0 {
			// Unlike (1 = 0), this stays false for null below not.
			return "(" + sb.q(c.Field) + " <> " + sb.q(c.Field) + ")", nil
		}
		return "(" + sb.q(c.Field) + " IN (" + strings.Join(phs, ", ") + "))", nil
	}
	op := sqlOps[c.Op]
	if c.Param < 0 {
		l, r, err := sb.columnPair(c.Field, c.Other)
		if err != nil {
			return "", err
		}
		return "(" + l + op + r + ")", nil
	}
	if params[c.Param] == nil {
		return "(1 = 0)", nil
	}
	cmp, err := sb.comparison(c.Field, strings.TrimSpace(op), params[c.Param])
	return "(" + cmp + ")", err
}

// where writes the condition. Placeholders are bound in the order of the
// text, as SQLite numbers them by position.
func (sb *sqlBuilder) where(q *bytecode.Query, tenant string, params []any, key []keyValue) error {
	conds := sb.tenantFilter(tenant)
	for _, k := range key {
		cmp, err := sb.comparison(k.column, "=", k.value)
		if err != nil {
			return err
		}
		conds = append(conds, cmp)
	}
	if q.Where >= 0 {
		c, err := sb.cond(q, q.Where, params)
		if err != nil {
			return err
		}
		conds = append(conds, c)
	}
	if len(conds) > 0 {
		sb.write(" WHERE ", strings.Join(conds, " AND "))
	}
	return nil
}

// selectList writes select with a list of fields and aggregates, grouped
// by fields. columns are the names of the result columns. Sums over DEC
// keep their scale with 38 digits, sums over integers are INT8. A sum that
// its result type (INT8 or DEC(38,s)) cannot hold raises /RT/OVERFLOW on
// every database; under SQLite, which sums the scaled integers, a DEC sum
// already overflows beyond 18 digits.
func (sb *sqlBuilder) selectList(st *statement, q *bytecode.Query, columns []string, tenant string, args []any, limit int64) error {
	pg := sb.d.Name() == "postgres"
	var exprs []string
	var nulls []bool
	for _, c := range q.Columns {
		switch c.Func {
		case "":
			nulls = append(nulls, sb.nullable(c.Field))
		case "count":
			nulls = append(nulls, false)
		default:
			nulls = append(nulls, true)
		}
		var dom *model.Domain
		if c.Field != "" {
			d, err := sb.domain(c.Field)
			if err != nil {
				return err
			}
			dom = d
		}
		switch c.Func {
		case "":
			exprs = append(exprs, sb.q(c.Field))
		case "count":
			exprs = append(exprs, "COUNT(*)")
			dom = &model.Domain{Type: model.Int8}
		case "sum":
			st.sums = true
			sum := "SUM(" + sb.q(c.Field) + ")"
			if dom.Type == model.Dec {
				dom = &model.Domain{Type: model.Dec, Length: 38, Decimals: dom.Decimals}
				if pg {
					sum = fmt.Sprintf("CAST(%s AS NUMERIC(38,%d))", sum, dom.Decimals)
				}
			} else {
				dom = &model.Domain{Type: model.Int8}
				if pg {
					sum = "CAST(" + sum + " AS BIGINT)"
				}
			}
			exprs = append(exprs, sum)
		default:
			exprs = append(exprs, strings.ToUpper(c.Func)+"("+sb.q(c.Field)+")")
		}
		st.domains = append(st.domains, dom)
	}
	st.columns = columns
	sb.write("SELECT ", strings.Join(exprs, ", "), " FROM ", sb.q(q.Table))
	if err := sb.where(q, tenant, args, nil); err != nil {
		return err
	}
	var groups []string
	for _, g := range q.GroupBy {
		groups = append(groups, sb.q(g))
	}
	if len(groups) > 0 {
		sb.write(" GROUP BY ", strings.Join(groups, ", "))
	}
	// Order by names columns of the result, written as their positions;
	// without it the groups come in the order of their fields. Null comes
	// last ascending and first descending on both databases: the null term
	// repeats the expression, since a position in it would be a constant.
	var order []string
	for _, o := range q.Order {
		dir := " ASC"
		if o.Descending {
			dir = " DESC"
		}
		i := slices.Index(columns, o.Field)
		if nulls[i] {
			order = append(order, "("+exprs[i]+" IS NULL)"+dir)
		}
		order = append(order, fmt.Sprint(i+1)+dir)
	}
	if len(order) == 0 {
		for _, g := range q.GroupBy {
			if sb.nullable(g) {
				order = append(order, "("+sb.q(g)+" IS NULL) ASC")
			}
			order = append(order, sb.q(g)+" ASC")
		}
	}
	if len(order) > 0 {
		sb.write(" ORDER BY ", strings.Join(order, ", "))
	}
	switch {
	case q.Kind == bytecode.QSingle:
		sb.write(" LIMIT 1")
	case q.Limit:
		sb.write(" LIMIT ", sb.bind(limit))
	}
	return nil
}

type keyValue struct {
	column string
	value  any
}

// buildStatement translates a statement of code. args are the parameters
// of the code, or the values of all fields for row statements.
func buildStatement(d dialect.Dialect, phys *model.Physical, tenant string, auth *authorization.Effective, p *bytecode.Program, q *bytecode.Query, args []any, limit int64) (*statement, error) {
	table := phys.Tables[q.Table]
	if table == nil {
		return nil, fmt.Errorf("kernel: table %s does not exist", q.Table)
	}
	if table.TenantSpecific && tenant == "" {
		return nil, &vm.DatabaseError{Class: "/RT/SESSION_ERROR", Text: fmt.Sprintf("the execution has no tenant, so it cannot access the table %s of tenants", q.Table)}
	}
	sb := &sqlBuilder{d: d, table: table, phys: phys, auth: auth}
	layout := &p.Layouts[p.Types[q.Row].Layout]
	var columns []string
	for _, f := range layout.Fields {
		columns = append(columns, f.Name)
	}
	quoted := make([]string, len(columns))
	for i, c := range columns {
		quoted[i] = sb.q(c)
	}
	st := &statement{}
	switch q.Kind {
	case bytecode.QSelect, bytecode.QSingle:
		if len(q.Columns) > 0 {
			if err := sb.selectList(st, q, columns, tenant, args, limit); err != nil {
				return nil, err
			}
			break
		}
		fallthrough
	case bytecode.QCount:
		if q.Kind == bytecode.QCount {
			sb.write("SELECT COUNT(*) FROM ", sb.q(q.Table))
		} else {
			sb.write("SELECT ", strings.Join(quoted, ", "), " FROM ", sb.q(q.Table))
			st.columns = columns
			for _, c := range columns {
				dom, err := sb.domain(c)
				if err != nil {
					return nil, err
				}
				st.domains = append(st.domains, dom)
			}
		}
		if err := sb.where(q, tenant, args, nil); err != nil {
			return nil, err
		}
		if q.Kind != bytecode.QCount {
			// Without order by the rows come in the order of the primary key,
			// so that results do not depend on the database. Null comes last
			// ascending and first descending on both databases.
			var order []string
			for _, o := range q.Order {
				dir := " ASC"
				if o.Descending {
					dir = " DESC"
				}
				if sb.nullable(o.Field) {
					order = append(order, "("+sb.q(o.Field)+" IS NULL)"+dir)
				}
				order = append(order, sb.q(o.Field)+dir)
			}
			if len(order) == 0 {
				for _, k := range table.PrimaryKey {
					if k != model.TenantField {
						order = append(order, sb.q(k))
					}
				}
			}
			if len(order) > 0 {
				sb.write(" ORDER BY ", strings.Join(order, ", "))
			}
		}
		switch {
		case q.Kind == bytecode.QSingle:
			sb.write(" LIMIT 1")
		case q.Limit:
			sb.write(" LIMIT ", sb.bind(limit))
		}
	case bytecode.QInsert:
		cols, phs := []string{}, []string{}
		if table.TenantSpecific {
			cols = append(cols, sb.q(model.TenantField))
			phs = append(phs, sb.bind(tenant))
		}
		for i, c := range columns {
			ph, err := sb.value(c, args[i])
			if err != nil {
				return nil, err
			}
			cols = append(cols, quoted[i])
			phs = append(phs, ph)
		}
		sb.write("INSERT INTO ", sb.q(q.Table), " (", strings.Join(cols, ", "), ") VALUES (", strings.Join(phs, ", "), ")")
	case bytecode.QUpdateRow, bytecode.QDeleteRow:
		var sets []string
		var key []keyValue
		if q.Kind == bytecode.QUpdateRow {
			for i, c := range columns {
				if slices.Contains(q.Key, c) {
					continue
				}
				ph, err := sb.value(c, args[i])
				if err != nil {
					return nil, err
				}
				sets = append(sets, quoted[i]+" = "+ph)
			}
		}
		for i, c := range columns {
			if slices.Contains(q.Key, c) {
				key = append(key, keyValue{c, args[i]})
			}
		}
		if q.Kind == bytecode.QDeleteRow {
			sb.write("DELETE FROM ", sb.q(q.Table))
		} else {
			if len(sets) == 0 {
				// Only key fields: the statement still reports whether the
				// row exists.
				sets = append(sets, sb.q(q.Key[0])+" = "+sb.q(q.Key[0]))
			}
			sb.write("UPDATE ", sb.q(q.Table), " SET ", strings.Join(sets, ", "))
		}
		if err := sb.where(&bytecode.Query{Where: -1}, tenant, nil, key); err != nil {
			return nil, err
		}
	case bytecode.QUpdateWhere:
		var sets []string
		for i, c := range q.Sets {
			ph, err := sb.value(c, args[i])
			if err != nil {
				return nil, err
			}
			if i < len(q.SetOps) && q.SetOps[i] != "" {
				// The database changes the field by the value, atomically.
				sets = append(sets, sb.q(c)+" = "+sb.q(c)+" "+q.SetOps[i]+" "+ph)
				continue
			}
			sets = append(sets, sb.q(c)+" = "+ph)
		}
		sb.write("UPDATE ", sb.q(q.Table), " SET ", strings.Join(sets, ", "))
		if err := sb.where(q, tenant, args, nil); err != nil {
			return nil, err
		}
	case bytecode.QDeleteWhere:
		sb.write("DELETE FROM ", sb.q(q.Table))
		if err := sb.where(q, tenant, args, nil); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("kernel: unknown statement %d", q.Kind)
	}
	st.text, st.args, st.filters = sb.b.String(), sb.args, sb.filters
	return st, nil
}
