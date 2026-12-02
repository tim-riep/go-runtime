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

package syntax_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/lang/syntax"
)

var (
	posType      = reflect.TypeOf(syntax.Pos{})
	exprType     = reflect.TypeOf((*syntax.Expr)(nil)).Elem()
	layoutFields = map[reflect.Type]bool{
		reflect.TypeOf(syntax.Break{}):         true,
		reflect.TypeOf(syntax.List{}):          true,
		reflect.TypeOf(syntax.Comments{}):      true,
		reflect.TypeOf(syntax.Leading{}):       true,
		reflect.TypeOf([]syntax.Leading{}):     true,
		reflect.TypeOf([]syntax.Line{}):        true,
		reflect.TypeOf(syntax.EndLine{}):       true,
		reflect.TypeOf((*syntax.Comment)(nil)): true,
	}
)

// diff compares two AST values and returns the path of the first
// difference, or "". Positions are ignored, a nil slice equals an empty
// one, and with layout set line breaks and comments are ignored too.
func diff(path string, a, b reflect.Value, layout bool) string {
	if a.IsValid() != b.IsValid() {
		return path + ": one side is missing"
	}
	if !a.IsValid() {
		return ""
	}
	if a.Type() != b.Type() {
		return fmt.Sprintf("%s: type %s, then %s", path, a.Type(), b.Type())
	}
	t := a.Type()
	if t == posType || layout && layoutFields[t] {
		return ""
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Interface:
		if a.IsNil() || b.IsNil() {
			if a.IsNil() != b.IsNil() {
				return fmt.Sprintf("%s: nil %v, then nil %v", path, a.IsNil(), b.IsNil())
			}
			return ""
		}
		return diff(path, a.Elem(), b.Elem(), layout)
	case reflect.Struct:
		for i := range t.NumField() {
			if s := diff(path+"."+t.Field(i).Name, a.Field(i), b.Field(i), layout); s != "" {
				return s
			}
		}
		return ""
	case reflect.Slice, reflect.Array:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: length %d, then %d", path, a.Len(), b.Len())
		}
		for i := range a.Len() {
			if s := diff(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i), layout); s != "" {
				return s
			}
		}
		return ""
	case reflect.Map:
		if a.Len() != b.Len() {
			return fmt.Sprintf("%s: %d entries, then %d", path, a.Len(), b.Len())
		}
		for _, k := range a.MapKeys() {
			if s := diff(fmt.Sprintf("%s[%v]", path, k), a.MapIndex(k), b.MapIndex(k), layout); s != "" {
				return s
			}
		}
		return ""
	}
	if !a.CanInterface() || !b.CanInterface() {
		return ""
	}
	if a.Interface() != b.Interface() {
		return fmt.Sprintf("%s: %#v, then %#v", path, a.Interface(), b.Interface())
	}
	return ""
}

// canonicalSources returns the source files of the repository without the
// formatter inputs, which are not in canonical form.
func canonicalSources(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for p, src := range sources(t) {
		if filepath.Ext(p) != ".in" {
			out[p] = src
		}
	}
	root := testutil.ModuleRoot(t)
	for _, dir := range []string{"examples", "packages", "kernelpkg", filepath.Join("internal", "kernelsrc")} {
		found := false
		for p := range out {
			if strings.HasPrefix(p, filepath.Join(root, dir)+string(filepath.Separator)) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("no source files under %s", dir)
		}
	}
	return out
}

// TestRoundTripAST requires that printing a parsed file and parsing it
// again gives the same syntax tree, apart from positions.
func TestRoundTripAST(t *testing.T) {
	for p, src := range canonicalSources(t) {
		f1, errs := syntax.Parse(p, src)
		if len(errs) > 0 {
			t.Errorf("%s: %v", p, errs)
			continue
		}
		out := syntax.Print(f1)
		f2, errs := syntax.Parse(p, out)
		if len(errs) > 0 {
			t.Errorf("%s: the printed file does not parse: %v", p, errs)
			continue
		}
		if s := diff("File", reflect.ValueOf(f1), reflect.ValueOf(f2), false); s != "" {
			t.Errorf("%s: the tree changes after printing: %s", p, s)
		}
		if again := syntax.Print(f2); again != out {
			t.Errorf("%s: printing is not stable", p)
		}
	}
}

// collectExprs walks a value with reflect and returns every expression:
// each non-nil value held in a field or element of type syntax.Expr, also
// inside statements and helper nodes. Statements, members and names have
// a Start method too, so the static type decides, not the dynamic one.
func collectExprs(v reflect.Value, out *[]syntax.Expr) {
	if !v.IsValid() {
		return
	}
	if v.Type() == exprType && !v.IsNil() {
		*out = append(*out, v.Interface().(syntax.Expr))
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			collectExprs(v.Elem(), out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				collectExprs(v.Field(i), out)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			collectExprs(v.Index(i), out)
		}
	}
}

// skipExpr tells whether an expression is left out of the expression
// roundtrip: the listed kinds only appear in statement context, where
// their layout spans several lines.
func skipExpr(x syntax.Expr) string {
	switch x := x.(type) {
	case *syntax.QueryExpr, *syntax.UpdateExpr, *syntax.DeleteExpr, *syntax.ReadExpr,
		*syntax.AuthorizedExpr, *syntax.TransformExpr:
		return fmt.Sprintf("%T", x)
	case *syntax.FuncExpr:
		if x.Body != nil {
			return "block function"
		}
	}
	return ""
}

// minExprs is the least number of expressions the expression roundtrip
// must check, so that a broken collector does not pass silently.
const minExprs = 1000

// TestRoundTripExpressions prints every expression of every source file
// on its own, parses it again and compares the trees without layout.
func TestRoundTripExpressions(t *testing.T) {
	checked := 0
	skipped := map[string]int{}
	for p, src := range canonicalSources(t) {
		f, errs := syntax.Parse(p, src)
		if len(errs) > 0 {
			t.Errorf("%s: %v", p, errs)
			continue
		}
		var xs []syntax.Expr
		collectExprs(reflect.ValueOf(f), &xs)
		for _, x := range xs {
			if why := skipExpr(x); why != "" {
				skipped[why]++
				continue
			}
			s := syntax.PrintExpr(x)
			if strings.Contains(s, "\n") {
				skipped["line break"]++
				continue
			}
			y, errs := syntax.ParseExpr(s)
			if len(errs) > 0 {
				t.Errorf("%s:%s: %q does not parse: %v", p, x.Start(), s, errs)
				continue
			}
			if d := diff("Expr", reflect.ValueOf(x), reflect.ValueOf(y), true); d != "" {
				t.Errorf("%s:%s: %q changes after printing: %s", p, x.Start(), s, d)
			}
			checked++
		}
	}
	var kinds []string
	for k, n := range skipped {
		kinds = append(kinds, fmt.Sprintf("%s=%d", k, n))
	}
	sort.Strings(kinds)
	t.Logf("checked %d expressions, skipped %v", checked, kinds)
	if checked < minExprs {
		t.Errorf("only %d expressions checked, want at least %d", checked, minExprs)
	}
}

// TestDiffFindsChanges makes sure the comparer reports a changed tree.
func TestDiffFindsChanges(t *testing.T) {
	for _, c := range [][2]string{
		{"a + b * c", "a + b - c"},
		{"f(x, y)", "f(x)"},
		{"x default 1", "x default 1.0"},
		{`"a{b}c"`, `"a{b}d"`},
	} {
		x, _ := syntax.ParseExpr(c[0])
		y, _ := syntax.ParseExpr(c[1])
		if diff("Expr", reflect.ValueOf(x), reflect.ValueOf(y), true) == "" {
			t.Errorf("%s and %s compare equal", c[0], c[1])
		}
	}
	x, _ := syntax.ParseExpr("a +\n  b")
	y, _ := syntax.ParseExpr("a + b")
	if d := diff("Expr", reflect.ValueOf(x), reflect.ValueOf(y), true); d != "" {
		t.Errorf("a line break counts as a change: %s", d)
	}
}
