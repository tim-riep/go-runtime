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
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/authorization"
	"github.com/tim-riep/go-runtime/dialect"
	"github.com/tim-riep/go-runtime/dialect/postgres"
	"github.com/tim-riep/go-runtime/dialect/sqlite"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/vm"
)

func TestFitComparison(t *testing.T) {
	dec152 := &model.Domain{Type: model.Dec, Length: 15, Decimals: 2}
	dec32 := &model.Domain{Type: model.Dec, Length: 3, Decimals: 2}
	int4 := &model.Domain{Type: model.Int4}
	int8 := &model.Domain{Type: model.Int8}
	char2 := &model.Domain{Type: model.Char, Length: 2}
	str := &model.Domain{Type: model.String}
	for _, c := range []struct {
		d    *model.Domain
		op   string
		v    any
		want string // op value, never or always
	}{
		{dec152, "=", "10.505", "never"},
		{dec152, "<>", "10.505", "always"},
		{dec152, ">", "10.505", ">= 10.51"},
		{dec152, ">=", "10.505", ">= 10.51"},
		{dec152, "<", "10.505", "<= 10.50"},
		{dec152, "<=", "10.505", "<= 10.50"},
		{dec152, ">", "-10.505", ">= -10.50"},
		{dec152, "<", "-10.505", "<= -10.51"},
		{dec152, "<", "+10.505", "<= 10.50"},
		{dec152, "=", "10.500", "= 10.50"},
		{dec152, "<", "-0.001", "<= -0.01"},
		{dec152, ">", "-0.001", ">= 0.00"},
		{dec152, "<", "10000000000000", "always"},
		{dec152, ">", "-10000000000000", "always"},
		{dec152, ">", "10000000000000", "never"},
		{dec152, "=", "10000000000000", "never"},
		{dec152, "<>", "10000000000000", "always"},
		{dec152, "<", int64(5), "< 5.00"},
		{dec32, ">", "9.995", "never"},
		{dec32, "<", "9.995", "<= 9.99"},
		{dec32, "<", "-9.995", "never"},
		{int4, "<", int64(2147483647), "< 2147483647"},
		{int4, "<", int64(2147483648), "always"},
		{int4, ">=", int64(2147483648), "never"},
		{int4, ">", int64(-2147483649), "always"},
		{int4, "<=", "-2147483649", "never"},
		{int4, "=", "1.5", "never"},
		{int4, "<>", "1.5", "always"},
		{int4, "<", "1.5", "<= 1"},
		{int4, "<=", "1.5", "<= 1"},
		{int4, ">", "1.5", ">= 2"},
		{int4, ">=", "1.5", ">= 2"},
		{int4, "=", "1.00", "= 1"},
		{int4, ">", "-1.5", ">= -1"},
		{int8, "<", "9223372036854775807", "< 9223372036854775807"},
		{int8, "<", "9223372036854775808", "always"},
		{int8, ">", "-9223372036854775809", "always"},
		{int8, "=", "-9223372036854775809", "never"},
		{int8, "<", "99999999999999999999", "always"},
		{int4, "<", "1/3", "< 1/3"},
		{int4, "<", "0x1F", "< 0x1F"},
		{int4, "<", "1e3", "< 1e3"},
		{int4, "<", "abc", "< abc"},
		{dec152, "<", "1.5.5", "< 1.5.5"},
		{&model.Domain{Type: model.Char, Length: 2}, "=", "abc", "= abc"},
		{&model.Domain{Type: model.String}, "<", "10.505", "< 10.505"},
		{&model.Domain{Type: model.Date}, "<", "2026-13-01", "< 2026-13-01"},
		// No stored text holds U+0000; ordering uses the text before it.
		{str, "=", "a\x00b", "never"},
		{str, "<>", "a\x00b", "always"},
		{str, "<", "a\x00b", "<= a"},
		{str, "<=", "a\x00b", "<= a"},
		{str, ">", "a\x00b", "> a"},
		{str, ">=", "a\x00b", "> a"},
		{str, "<", "\x00", "<= "},
		{str, ">=", "\x00", "> "},
		{char2, "=", "a\x00", "never"},
		{char2, "<", "abc\x00", "<= abc"},
		{int4, "<", "1\x00", "< 1\x00"},
		{str, "<", "b", "< b"},
		// No stored text is invalid UTF-8; ordering is left to comparison,
		// which rejects it.
		{str, "=", "A\xff", "never"},
		{str, "<>", "A\xff", "always"},
		{str, "<", "A\xff", "< A\xff"},
		{char2, "=", "\xff\x00", "never"},
		{str, "<", "\xff\x00", "< \xff\x00"},
	} {
		op, v, vd := fitComparison(c.d, c.op, c.v)
		got := fmt.Sprintf("%s %v", op, v)
		switch vd {
		case fitNever:
			got = "never"
		case fitAlways:
			got = "always"
		}
		if got != c.want {
			t.Errorf("%s %s %v: %s, want %s", c.d.TypeString(), c.op, c.v, got, c.want)
		}
	}
}

// TestInvalidTextNeverBound compares a STRING column with a text that is
// not valid UTF-8: no stored text is such, so = matches nothing, <> every
// value, in leaves it out, ordering is an error, a write is a check
// violation, and the text is never bound, on every dialect.
func TestInvalidTextNeverBound(t *testing.T) {
	table := &model.Table{Name: "/TRX/T", Fields: []model.Field{{Name: "NOTE", Domain: "/TRX/TEXT"}}}
	phys := &model.Physical{Domains: map[string]*model.Domain{"/TRX/TEXT": {Type: model.String}}}
	for _, d := range []dialect.Dialect{sqlite.New(), postgres.New()} {
		sb := func() *sqlBuilder { return &sqlBuilder{d: d, table: table, phys: phys} }
		bad := "A\xff"
		for op, want := range map[string]string{"=": " <> ", "<>": " = "} {
			b := sb()
			got, err := b.comparison("NOTE", op, bad)
			if err != nil || !strings.Contains(got, want) || len(b.args) != 0 {
				t.Errorf("%s %s: %q %v %v", d.Name(), op, got, err, b.args)
			}
		}
		for _, op := range []string{"<", "<=", ">", ">="} {
			b := sb()
			if got, err := b.comparison("NOTE", op, bad); err == nil || !strings.Contains(err.Error(), "UTF-8") || len(b.args) != 0 {
				t.Errorf("%s %s: %q %v %v", d.Name(), op, got, err, b.args)
			}
		}
		b := sb()
		if got, err := b.compared("NOTE", bad); err == nil || len(b.args) != 0 {
			t.Errorf("%s compared: %q %v", d.Name(), got, err)
		}
		b = sb()
		phs, err := b.members("NOTE", []any{"B", bad})
		if err != nil || len(phs) != 1 || len(b.args) != 1 || b.args[0] != "B" {
			t.Errorf("%s members: %v %v %v", d.Name(), phs, err, b.args)
		}
		b = sb()
		var dbe *vm.DatabaseError
		if _, err := b.value("NOTE", bad); !errors.As(err, &dbe) || dbe.Class != "/RT/CHECK_VIOLATION" || !strings.Contains(err.Error(), "UTF-8") {
			t.Errorf("%s value: %v", d.Name(), err)
		}
		b = sb()
		m := &authorization.Matcher{Values: map[string]struct{}{"B": {}, bad: {}}, Prefixes: []string{bad}}
		cond, err := b.columnCondition("NOTE", m)
		if err != nil || len(b.args) != 1 || !strings.Contains(fmt.Sprint(b.args), "B") || strings.Contains(fmt.Sprint(b.args), "\xff") {
			t.Errorf("%s columnCondition: %q %v %q", d.Name(), cond, err, b.args)
		}
	}
}
