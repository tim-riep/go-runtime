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
	"testing"

	"github.com/tim-riep/go-runtime/lang/syntax"
)

func seed(f *testing.F) {
	for _, src := range sources(f) {
		f.Add(src)
	}
	f.Add("public class /X/A\nend\n")
	f.Add(`"{a {"b"}}"`)
}

// FuzzLex requires that the lexer never panics, always ends with EOF and
// keeps the tokens in the order of the source.
func FuzzLex(f *testing.F) {
	seed(f)
	f.Fuzz(func(t *testing.T, src string) {
		toks, _ := syntax.Lex(src)
		if len(toks) == 0 || toks[len(toks)-1].Kind != syntax.EOF {
			t.Fatal("no EOF token")
		}
		// Positions do not go back and stay inside the source, also for
		// bytes that are no UTF-8.
		prev := syntax.Pos{Line: 1, Col: 1}
		for _, tok := range toks {
			p := tok.Pos
			if p.Off < prev.Off || p.Off > len(src) || p.Line < prev.Line || p.Line == prev.Line && p.Col < prev.Col {
				t.Fatalf("token %q at %+v after %+v", tok.Text, p, prev)
			}
			prev = p
		}
	})
}

// FuzzParse requires that every input that parses without errors
// survives formatting and parsing again unchanged.
func FuzzParse(f *testing.F) {
	seed(f)
	f.Fuzz(func(t *testing.T, src string) {
		file, errs := syntax.Parse("fuzz", src)
		if len(errs) > 0 {
			return
		}
		out := syntax.Print(file)
		again, errs := syntax.Parse("fuzz", out)
		if len(errs) > 0 {
			t.Fatalf("formatted output does not parse: %v\ninput:\n%q\noutput:\n%s", errs, src, out)
		}
		if twice := syntax.Print(again); twice != out {
			t.Fatalf("formatting changed again:\n%q\n%q", out, twice)
		}
	})
}

// FuzzParseExpr requires that every expression that parses without errors
// prints as an expression that parses again and prints the same.
func FuzzParseExpr(f *testing.F) {
	for _, src := range []string{
		"a / /X/C.LIMIT / B", "a/2", "a or b and not c = d", "-a * b + c mod d", "x default y + 1", "-a as INT8",
		"o.A is not null and o.B", "f(1, \"x\")", "/X/C.M(a, b)", "a is null", "\"a {b} c {d + 1}\"", "-(-a)",
		"((a + b) * (c - d))", "a.B.C(1).D", "1.50 + 2", "not not a", "a <> b", "x[1]", "\"{\"{a}\"}\"", "- -1",
		"a default b default c", "(a)", "\"\"", "a = b = c", "",
	} {
		f.Add(src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		x, errs := syntax.ParseExpr(src)
		if len(errs) > 0 {
			return
		}
		out := syntax.PrintExpr(x)
		again, errs := syntax.ParseExpr(out)
		if len(errs) > 0 {
			t.Fatalf("printed expression does not parse: %v\ninput: %q\noutput: %q", errs, src, out)
		}
		if twice := syntax.PrintExpr(again); twice != out {
			t.Fatalf("printing changed again:\n%q\n%q", out, twice)
		}
	})
}
