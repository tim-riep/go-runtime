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

package vm_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/vm"
)

// TestLongDecimalInput reads JSON numbers with more decimals than the
// table of powers of ten holds; they used to read as zero.
func TestLongDecimalInput(t *testing.T) {
	zeros := strings.Repeat("0", 80)
	members := `
public static method RUN(a: /TRV/AMOUNT) returns /TRV/AMOUNT
  return a
end`
	for in, want := range map[string]string{
		`"1.` + zeros + `"`:     `"1.00"`,
		`"0.005` + zeros + `"`:  `"0.01"`,
		`"-0.5` + zeros + `"`:   `"-0.50"`,
		`"2.994` + zeros + `9"`: `"2.99"`,
	} {
		expect(t, members, want, in)
	}
}

// row is a case of the language table: RUN of /TRV/C with JSON
// arguments, and either the JSON result or an uncaught exception.
type row struct {
	name    string
	members string
	args    []string
	want    string
	raise   string // class of the expected exception
	text    string // part of its text
}

func runRows(t *testing.T, rows []row) {
	t.Helper()
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			if r.raise != "" {
				expectRaise(t, r.members, r.raise, r.text, r.args...)
				return
			}
			expect(t, r.members, r.want, r.args...)
		})
	}
}

// fn wraps a body into RUN with the given parameters and result type.
func fn(params, returns, body string) string {
	return "public static method RUN(" + params + ") returns " + returns + "\n" + body + "\nend"
}

func TestExpressionTable(t *testing.T) {
	runRows(t, []row{
		{name: "default binds weakest", members: fn("a: INT4?", "INT4", "return a default 1 + 2"), args: []string{"null"}, want: "3"},
		{name: "default keeps a value", members: fn("a: INT4?", "INT4", "return a default 1 + 2"), args: []string{"5"}, want: "5"},
		{name: "default chain", members: fn("a: STRING?, b: STRING?", "STRING", `return a default b default "c"`), args: []string{"null", "null"}, want: `"c"`},
		{name: "default chain second", members: fn("a: STRING?, b: STRING?", "STRING", `return a default b default "c"`), args: []string{"null", `"b"`}, want: `"b"`},
		{name: "default keeps the empty string", members: fn("a: STRING?", "STRING", `return a default "x"`), args: []string{`""`}, want: `""`},
		{name: "not binds weaker than comparison", members: fn("a: INT4", "BOOL", "return not a = 1"), args: []string{"1"}, want: "false"},
		{name: "as binds tighter than minus", members: fn("a: INT4", "INT8", "return -a as INT8"), args: []string{"2147483647"}, want: "-2147483647"},
		{name: "and short circuit", members: fn("a: INT4", "BOOL", "return a <> 0 and 10 / a > 1"), args: []string{"0"}, want: "false"},
		{name: "or short circuit", members: fn("a: INT4", "BOOL", "return a = 0 or 10 / a > 1"), args: []string{"0"}, want: "true"},
		{name: "and evaluates the right side", members: fn("a: INT4", "BOOL", "return a = 0 and 10 / a > 1"), args: []string{"0"}, raise: "/RT/DIVISION_BY_ZERO"},
		{name: "INT4 min divided by minus one", members: fn("a: INT4, b: INT4", "INT4", "return a / b"), args: []string{"-2147483648", "-1"}, raise: "/RT/OVERFLOW"},
		{name: "INT4 min times minus one", members: fn("a: INT4, b: INT4", "INT4", "return a * b"), args: []string{"-2147483648", "-1"}, raise: "/RT/OVERFLOW"},
		{name: "INT4 min mod minus one", members: fn("a: INT4, b: INT4", "INT4", "return a mod b"), args: []string{"-2147483648", "-1"}, want: "0"},
		{name: "INT8 min divided by minus one", members: fn("a: INT8, b: INT8", "INT8", "return a / b"), args: []string{"-9223372036854775808", "-1"}, raise: "/RT/OVERFLOW"},
		{name: "INT8 min mod minus one", members: fn("a: INT8, b: INT8", "INT8", "return a mod b"), args: []string{"-9223372036854775808", "-1"}, want: "0"},
		{name: "INT4 negate min", members: fn("a: INT4", "INT4", "return -a"), args: []string{"-2147483648"}, raise: "/RT/OVERFLOW"},
		{name: "INT8 negate min", members: fn("a: INT8", "INT8", "return -a"), args: []string{"-9223372036854775808"}, raise: "/RT/OVERFLOW"},
		{name: "mod signs", members: fn("", "array of INT4", "return [7 mod 3, -7 mod 3, 7 mod -3, -7 mod -3]"), want: "[1,-1,1,-1]"},
		{name: "integer division truncates", members: fn("", "array of INT4", "return [7 / 2, -7 / 2, 7 / -2]"), want: "[3,-3,-3]"},
		{name: "mod by zero", members: fn("a: INT4", "INT4", "return 5 mod a"), args: []string{"0"}, raise: "/RT/DIVISION_BY_ZERO"},
		{name: "decimal to integer", members: fn("a: DEC(15,2)", "array of INT4", "return [a as INT4, -a as INT4]"), args: []string{`"2.50"`}, want: "[3,-3]"},
		{name: "decimal to integer below half", members: fn("a: DEC(15,2)", "INT4", "return a as INT4"), args: []string{`"2.49"`}, want: "2"},
		{name: "decimal to INT4 overflow", members: fn("a: DEC(15,2)", "INT4", "return a as INT4"), args: []string{`"3000000000.00"`}, raise: "/RT/OVERFLOW"},
		{name: "string to decimal", members: fn("s: STRING", "DEC(15,2)", "return s as DEC(15,2)"), args: []string{`" -1.005 "`}, want: `"-1.01"`},
		{name: "invalid string to decimal", members: fn("s: STRING", "DEC(15,2)", "return s as DEC(15,2)"), args: []string{`"1,5"`}, raise: "/RT/CONVERSION_ERROR"},
		{name: "empty string to decimal", members: fn("s: STRING", "DEC(15,2)", "return s as DEC(15,2)"), args: []string{`""`}, raise: "/RT/CONVERSION_ERROR"},
		{name: "doubled sign to decimal", members: fn("s: STRING", "DEC(15,2)", "return s as DEC(15,2)"), args: []string{`"-+5"`}, raise: "/RT/CONVERSION_ERROR"},
		{name: "long fraction to decimal", members: fn("s: STRING", "DEC(15,2)", "return s as DEC(15,2)"), args: []string{`"0.5` + strings.Repeat("0", 80) + `"`}, want: `"0.50"`},
		{name: "string to bool", members: fn("s: STRING", "BOOL", "return s as BOOL"), args: []string{`"true"`}, want: "true"},
		{name: "invalid string to bool", members: fn("s: STRING", "BOOL", "return s as BOOL"), args: []string{`"yes"`}, raise: "/RT/CONVERSION_ERROR"},
		{name: "uuid roundtrip", members: fn("s: STRING", "STRING", "return (s as UUID) as STRING"), args: []string{`"0f8fad5b-d9cb-469f-a165-70867728950e"`}, want: `"0f8fad5b-d9cb-469f-a165-70867728950e"`},
		{name: "invalid uuid", members: fn("s: STRING", "UUID", "return s as UUID"), args: []string{`"0f8fad5b"`}, raise: "/RT/CONVERSION_ERROR"},
		{name: "compare decimals of other scales", members: fn("a: DEC(15,2), b: DEC(15,4)", "array of BOOL", "return [a = b, a < b, a >= b]"), args: []string{`"1.50"`, `"1.5000"`}, want: "[true,false,true]"},
		{name: "string comparison", members: fn("", "array of BOOL", `return ["a" < "b", "B" < "a", "" < "a", "" = ""]`), want: "[true,true,true,true]"},
	})
}

func TestControlFlowTable(t *testing.T) {
	runRows(t, []row{
		{name: "nested loops", members: fn("", "array of STRING", `var out: array of STRING = []
for i from 1 to 3
  for j from 1 to 3
    if j = 2
      continue
    end
    if i = 2
      break
    end
    out.APPEND("{i}{j}")
  end
end
return out`), want: `["11","13","31","33"]`},
		{name: "count down", members: fn("", "array of INT4", "var out: array of INT4 = []\nfor i from 3 to 1 step -1\n  out.APPEND(i)\nend\nreturn out"), want: "[3,2,1]"},
		{name: "no iteration", members: fn("", "INT4", "var n = 0\nfor i from 3 to 1\n  n = n + 1\nend\nreturn n"), want: "0"},
		{name: "step zero", members: fn("s: INT4", "INT4", "var n = 0\nfor i from 1 to 3 step s\n  n = n + 1\nend\nreturn n"), args: []string{"0"}, raise: "/RT/VALUE_ERROR"},
		{name: "loop variable after change", members: fn("", "array of INT4", "var out: array of INT4 = []\nvar a = [1, 2, 3]\nfor x in a\n  a.APPEND(x)\n  out.APPEND(x)\nend\nreturn out"), want: "[1,2,3]"},
		{name: "while with break", members: fn("", "INT4", "var n = 0\nwhile n < 100\n  n = n + 7\n  if n mod 5 = 0\n    break\n  end\nend\nreturn n"), want: "35"},
		{name: "return from a loop through finally", members: `private static attribute TRACE: array of STRING
private static method FIND() returns INT4
  for i from 1 to 10
    try
      if i = 3
        return i
      end
    finally
      TRACE.APPEND("f{i}")
    end
  end
  return 0
end
` + fn("", "array of STRING", "var n = FIND()\nTRACE.APPEND(\"{n}\")\nreturn TRACE"), want: `["f1","f2","f3","3"]`},
	})
}

func TestExceptionTable(t *testing.T) {
	sub := `
public static method RISKY(n: INT4) raises /TRV/ERR
  if n = 1
    raise /TRV/SUB with "sub"
  end
  if n = 2
    raise /TRV/ERR with "failed", 2
  end
end`
	sources := func(members string) map[string]string {
		return map[string]string{
			"src/ERR.class": "public open class /TRV/ERR extends /RT/EXCEPTION\npublic attribute CODE: INT4\npublic constructor(text: STRING, code: INT4)\nsuper(text)\nCODE = code\nend\nend\n",
			"src/SUB.class": "public class /TRV/SUB extends /TRV/ERR\npublic constructor(text: STRING)\nsuper(text, 7)\nend\nend\n",
			"src/C.class":   "public class /TRV/C\n" + sub + "\n" + members + "\nend\n",
		}
	}
	for _, c := range []struct {
		name, members, want string
		args                []string
	}{
		{"catch a subclass", fn("n: INT4", "STRING", "try\n  RISKY(n)\ncatch e: /TRV/ERR\n  return \"{e.MESSAGE()} {e.CODE}\"\nend\nreturn \"none\""), `"sub 7"`, []string{"1"}},
		{"first matching catch", fn("n: INT4", "STRING", "try\n  RISKY(n)\ncatch e: /TRV/SUB\n  return \"sub\"\ncatch e: /TRV/ERR\n  return \"failed\"\nend\nreturn \"none\""), `"failed"`, []string{"2"}},
		{"catch order with subclass", fn("n: INT4", "STRING", "try\n  RISKY(n)\ncatch e: /TRV/SUB\n  return \"sub\"\ncatch e: /TRV/ERR\n  return \"failed\"\nend\nreturn \"none\""), `"sub"`, []string{"1"}},
		{"base class first", fn("n: INT4", "STRING", "try\n  RISKY(n)\ncatch e: /RT/EXCEPTION\n  return \"exception\"\ncatch e: /TRV/SUB\n  return \"sub\"\nend\nreturn \"none\""), `"exception"`, []string{"1"}},
		{"runtime error catches index error", fn("a: array of INT4", "STRING", "try\n  return \"{a[5]}\"\ncatch e: /RT/RUNTIME_ERROR\n  return e.MESSAGE()\nend"), `"index 5 is outside of 1 to 1"`, []string{"[1]"}},
		{"runtime error catches key error", fn("m: map of STRING to INT4", "STRING", "try\n  return \"{m[\"x\"]}\"\ncatch e: /RT/RUNTIME_ERROR\n  return \"key\"\nend"), `"key"`, []string{"{}"}},
		{"runtime error catches overflow", fn("a: INT4", "STRING", "try\n  return \"{a + 1}\"\ncatch e: /RT/RUNTIME_ERROR\n  return \"overflow\"\nend"), `"overflow"`, []string{"2147483647"}},
		{"raise inside catch", fn("n: INT4", "STRING", "try\n  try\n    RISKY(n)\n  catch e: /TRV/SUB\n    raise /TRV/ERR with \"again {e.MESSAGE()}\", 9\n  end\ncatch e: /TRV/ERR\n  return \"{e.MESSAGE()} {e.CODE}\"\nend\nreturn \"none\""), `"again sub 9"`, []string{"1"}},
		{"raise in finally replaces", fn("n: INT4", "STRING", "try\n  try\n    RISKY(n)\n  finally\n    raise /TRV/ERR with \"from finally\", 3\n  end\ncatch e: /TRV/ERR\n  return \"{e.MESSAGE()} {e.CODE}\"\nend"), `"from finally 3"`, []string{"1"}},
		{"through two calls", "public static method MIDDLE(n: INT4) raises /TRV/ERR\n  RISKY(n)\nend\n" + fn("n: INT4", "STRING", "try\n  MIDDLE(n)\ncatch e: /TRV/ERR\n  return \"{e.MESSAGE()} {e.CODE}\"\nend\nreturn \"none\""), `"failed 2"`, []string{"2"}},
		{"no exception", fn("n: INT4", "STRING", "try\n  RISKY(n)\ncatch e: /TRV/ERR\n  return \"caught\"\nend\nreturn \"none\""), `"none"`, []string{"3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := call(t, sources(c.members), "/TRV/C", "RUN", c.args...)
			if err != nil || got != c.want {
				t.Fatalf("got %s, %v; want %s", got, err, c.want)
			}
		})
	}
}

func TestStructureTable(t *testing.T) {
	order := `new /TRV/ORDER_INFO(ID: "A", AMOUNT: 1, PAID: false)`
	runRows(t, []row{
		{name: "array of structs copies", members: fn("", "array of STRING", "var a = ["+order+"]\nvar b = a\nb[1].NOTE = \"b\"\nreturn [a[1].NOTE default \"null\", \"{b[1].NOTE}\"]"), want: `["null","b"]`},
		{name: "struct in a map copies", members: fn("", "array of STRING", "var m: map of STRING to /TRV/ORDER_INFO = [\"a\": "+order+"]\nvar o = m[\"a\"]\no.NOTE = \"x\"\nreturn [m[\"a\"].NOTE default \"null\", \"{o.NOTE}\"]"), want: `["null","x"]`},
		{name: "returned array copies", members: "private static attribute LIST: array of INT4\nprivate static method GET() returns array of INT4\n  return LIST\nend\n" + fn("", "array of INT8", "LIST.APPEND(1)\nvar a = GET()\na.APPEND(2)\nreturn [a.LENGTH(), LIST.LENGTH()]"), want: "[2,1]"},
		{name: "nested array copies", members: fn("", "array of INT8", "var a = [[1], [2]]\nvar b = a\nb[1].APPEND(3)\nreturn [a[1].LENGTH(), b[1].LENGTH()]"), want: "[1,2]"},
		{name: "struct equality", members: fn("", "array of BOOL", "var a = "+order+"\nvar b = "+order+"\nvar c = b\nc.NOTE = \"\"\nreturn [a = b, b = c, a <> c]"), want: "[true,false,true]"},
		{name: "array equality", members: fn("", "array of BOOL", `return [[1, 2] = [1, 2], [1, 2] = [2, 1], [""] = [""]]`), want: "[true,false,true]"},
		{name: "map equality", members: fn("", "array of BOOL", `return [["a": 1] = ["a": 1], ["a": 1] = ["a": 2]]`), want: "[true,false]"},
		{name: "map overwrite keeps order", members: fn("", "array of STRING", "var m: map of STRING to INT4 = [\"a\": 1, \"b\": 2, \"c\": 3]\nm[\"a\"] = 10\nm.REMOVE(\"b\")\nm.SET(\"b\", 20)\nvar out: array of STRING = []\nfor k, v in m\n  out.APPEND(\"{k}{v}\")\nend\nreturn out"), want: `["a10","c3","b20"]`},
		{name: "map get of a missing key", members: fn("", "BOOL", "var m: map of STRING to INT4 = [\"a\": 1]\nreturn m.GET(\"b\") is null"), want: "true"},
		{name: "map index of a missing key", members: fn("", "INT4", "var m: map of STRING to INT4 = [\"a\": 1]\nreturn m[\"b\"]"), raise: "/RT/KEY_ERROR", text: "no key b"},
		{name: "insert at the end", members: fn("", "array of INT4", "var a = [1, 2]\na.INSERT(3, 3)\na.INSERT(1, 0)\nreturn a"), want: "[0,1,2,3]"},
		{name: "insert at position 0", members: fn("", "array of INT4", "var a = [1, 2]\na.INSERT(0, 3)\nreturn a"), raise: "/RT/INDEX_ERROR"},
		{name: "join", members: fn("", "array of STRING", `return [["a", "b"].JOIN(","), ["x"].JOIN(",")]`), want: `["a,b","x"]`},
		{name: "map keys", members: fn("", "array of STRING", "var m: map of STRING to INT4 = [\"a\": 1, \"b\": 2]\nreturn m.KEYS()"), want: `["a","b"]`},
		{name: "map values", members: fn("", "array of INT4", "var m: map of STRING to INT4 = [\"a\": 1, \"b\": 2]\nreturn m.VALUES()"), want: "[1,2]"},
		{name: "insert past the end", members: fn("", "array of INT4", "var a = [1, 2]\na.INSERT(4, 3)\nreturn a"), raise: "/RT/INDEX_ERROR"},
		{name: "remove the last", members: fn("", "array of INT4", "var a = [1, 2]\na.REMOVE(2)\nreturn a"), want: "[1]"},
		{name: "remove outside", members: fn("", "array of INT4", "var a = [1, 2]\na.REMOVE(0)\nreturn a"), raise: "/RT/INDEX_ERROR"},
		{name: "slice", members: fn("", "array of INT4", "return [1, 2, 3, 4].SLICE(2, 3)"), want: "[2,3]"},
		{name: "slice empty", members: fn("", "array of INT4", "return [1, 2, 3].SLICE(4, 3)"), want: "[]"},
		{name: "slice out of range", members: fn("", "array of INT4", "return [1, 2, 3].SLICE(2, 5)"), raise: "/RT/INDEX_ERROR"},
		{name: "index of", members: fn("", "array of INT8?", "return [[1, 2, 1].INDEX_OF(1), [1].INDEX_OF(5)]"), want: "[1,null]"},
		{name: "empty arrays", members: fn("", "array of STRING", "var a: array of STRING = []\nvar found = a.FIND(function (s: STRING) => true)\nreturn [a.JOIN(\",\"), \"{a.SORT().LENGTH()}\", \"{found is null}\", \"{a.ANY(function (s: STRING) => true)} {a.ALL(function (s: STRING) => false)}\"]"), want: `["","0","true","false true"]`},
		{name: "sort strings", members: fn("", "array of STRING", `return ["b", "", "a", "B"].SORT()`), want: `["","B","a","b"]`},
	})
}

func TestDecimalTable(t *testing.T) {
	runRows(t, []row{
		{name: "half away from zero negative", members: fn("a: DEC(15,3)", "array of STRING", "return [\"{a as DEC(15,2)}\", \"{-a as DEC(15,2)}\"]"), args: []string{`"-0.005"`}, want: `["-0.01","0.01"]`},
		{name: "division scale at least six", members: fn("a: DEC(15,2), b: DEC(15,2)", "STRING", "return \"{a / b}\""), args: []string{`"1.00"`, `"3.00"`}, want: `"0.333333"`},
		{name: "division keeps the larger scale", members: fn("a: DEC(30,8), b: DEC(15,2)", "STRING", "return \"{a / b}\""), args: []string{`"1.00000000"`, `"3.00"`}, want: `"0.33333333"`},
		{name: "division by a fraction", members: fn("a: DEC(15,2), b: DEC(15,2)", "STRING", "return \"{a / b}\""), args: []string{`"1.00"`, `"0.25"`}, want: `"4.000000"`},
		{name: "decimal in a placeholder", members: fn("a: DEC(15,2)", "STRING", "return \"x{a}y{-a}\""), args: []string{`"0.05"`}, want: `"x0.05y-0.05"`},
		{name: "input with more decimals", members: fn("a: DEC(15,2)", "/TRV/AMOUNT", "return a"), args: []string{`"1.005"`}, want: `"1.01"`},
		{name: "input as number", members: fn("a: DEC(15,2)", "/TRV/AMOUNT", "return a"), args: []string{"2.5"}, want: `"2.50"`},
		{name: "38 digits", members: fn("a: DEC(38,0)", "DEC(38,0)", "return a + 1"), args: []string{`"` + strings.Repeat("9", 37) + `"`}, want: `"1` + strings.Repeat("0", 37) + `"`},
		{name: "overflow at 38 digits", members: fn("a: DEC(38,0)", "DEC(38,0)", "return a + 1"), args: []string{`"` + strings.Repeat("9", 38) + `"`}, raise: "/RT/OVERFLOW"},
		{name: "integer plus decimal", members: fn("a: INT4, b: DEC(15,2)", "STRING", "return \"{a + b}\""), args: []string{"2", `"0.50"`}, want: `"2.50"`},
		{name: "decimal mod", members: fn("a: DEC(15,2), b: DEC(15,2)", "STRING", "return \"{a mod b}\""), args: []string{`"-7.50"`, `"2.00"`}, want: `"-1.50"`},
	})
	// Invalid input is an error of the call, not an exception.
	_, err := call(t, map[string]string{"src/C.class": "public class /TRV/C\n" + fn("a: DEC(15,2)", "/TRV/AMOUNT", "return a") + "\nend\n"}, "/TRV/C", "RUN", `"1.2.3"`)
	var e *vm.Exception
	if err == nil || errors.As(err, &e) || !strings.Contains(err.Error(), "expected a decimal") {
		t.Fatalf("invalid input: %v", err)
	}
}

func TestStringTable(t *testing.T) {
	runRows(t, []row{
		{name: "empty is not null", members: fn("s: STRING?", "array of BOOL", "return [s is null, s is not null and s is empty]"), args: []string{`""`}, want: "[false,true]"},
		{name: "null stays null", members: fn("s: STRING?", "STRING?", "return s"), args: []string{"null"}, want: "null"},
		{name: "empty stays empty", members: fn("s: STRING?", "STRING?", "return s"), args: []string{`""`}, want: `""`},
		{name: "empty equals empty", members: fn("a: STRING, b: STRING", "BOOL", "return a = b"), args: []string{`""`, `""`}, want: "true"},
		{name: "lengths in characters", members: fn("s: STRING", "array of INT8", `return [s.LENGTH(), "".LENGTH(), s.INDEX_OF("ü") default 0, s.SUBSTRING(2, 2).LENGTH()]`), args: []string{`"äöü"`}, want: "[3,0,3,2]"},
		{name: "substring of non ASCII", members: fn("s: STRING", "STRING", "return s.SUBSTRING(2, 1)"), args: []string{`"äöü"`}, want: `"ö"`},
		{name: "substring of the empty string", members: fn("s: STRING", "STRING", "return s.SUBSTRING(1, 0)"), args: []string{`""`}, want: `""`},
		{name: "substring out of range", members: fn("s: STRING", "STRING", "return s.SUBSTRING(3, 2)"), args: []string{`"abc"`}, raise: "/RT/INDEX_ERROR"},
		{name: "substring with huge bounds", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, maxInt8, maxInt8}, raise: "/RT/INDEX_ERROR"},
		{name: "substring with a huge length", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, "1", maxInt8}, raise: "/RT/INDEX_ERROR"},
		{name: "substring with a huge start", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, maxInt8, "0"}, raise: "/RT/INDEX_ERROR"},
		{name: "substring starting two past the end", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, "5", "0"}, raise: "/RT/INDEX_ERROR"},
		{name: "substring at the end", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, "4", "0"}, want: `""`},
		{name: "substring of everything", members: fn("s: STRING, a: INT8, n: INT8", "STRING", "return s.SUBSTRING(a, n)"), args: []string{`"abc"`, "1", "3"}, want: `"abc"`},
		{name: "index of the empty string", members: fn("s: STRING", "INT8?", `return s.INDEX_OF("")`), args: []string{`"abc"`}, want: "1"},
		{name: "index of missing", members: fn("s: STRING", "INT8?", `return s.INDEX_OF("x")`), args: []string{`""`}, want: "null"},
		{name: "split the empty string", members: fn("s: STRING", "array of STRING", `return s.SPLIT(",")`), args: []string{`""`}, want: `[""]`},
		{name: "split keeps empty parts", members: fn("s: STRING", "array of STRING", `return s.SPLIT(",")`), args: []string{`",a,"`}, want: `["","a",""]`},
		{name: "split by the empty string", members: fn("s: STRING", "array of STRING", `return s.SPLIT("")`), args: []string{`"abc"`}, raise: "/RT/VALUE_ERROR"},
		{name: "replace the empty string", members: fn("s: STRING", "STRING", `return s.REPLACE("", "x")`), args: []string{`"abc"`}, raise: "/RT/VALUE_ERROR"},
		{name: "replace all", members: fn("s: STRING", "STRING", `return s.REPLACE("a", "")`), args: []string{`"banana"`}, want: `"bnn"`},
		{name: "split with a trailing separator", members: fn("s: STRING", "array of STRING", `return s.SPLIT(",")`), args: []string{`"a,b,"`}, want: `["a","b",""]`},
		{name: "replace by the empty string", members: fn("s: STRING", "STRING", `return s.REPLACE("XX", "")`), args: []string{`"aXXb"`}, want: `"ab"`},
		{name: "replace without a match", members: fn("s: STRING", "STRING", `return s.REPLACE("x", "yy")`), args: []string{`"abc"`}, want: `"abc"`},
		{name: "replace by a longer text", members: fn("s: STRING", "STRING", `return s.REPLACE("-", "--")`), args: []string{`"a-b-"`}, want: `"a--b--"`},
		{name: "upper and lower change the length", members: fn("s: STRING, t: STRING", "array of STRING", "return [s.UPPER(), t.LOWER()]"), args: []string{`"ɐ"`, `"Ⱥ"`}, want: `["Ɐ","ⱥ"]`},
		{name: "upper and lower", members: fn("s: STRING", "array of STRING", "return [s.UPPER(), s.LOWER()]"), args: []string{`"Straße"`}, want: `["STRAßE","straße"]`},
		{name: "trim", members: fn("s: STRING", "array of STRING", `return [s.TRIM(), "".TRIM()]`), args: []string{`"  a b \t"`}, want: `["a b",""]`},
		{name: "join with null text", members: fn("s: STRING?", "STRING", `return "[{s default ""}]"`), args: []string{"null"}, want: `"[]"`},
		{name: "char keeps trailing spaces", members: fn("s: STRING", "/TRV/ID", "var id: /TRV/ID = s\nreturn id"), args: []string{`"ab  "`}, want: `"ab  "`},
		{name: "char counts characters", members: fn("s: STRING", "/TRV/ID", "var id: /TRV/ID = s\nreturn id"), args: []string{`"äöüßé"`}, want: `"äöüßé"`},
		{name: "char too long", members: fn("s: STRING", "/TRV/ID", "var id: /TRV/ID = s\nreturn id"), args: []string{`"äöüßéx"`}, raise: "/RT/VALUE_ERROR", text: "allows 5 characters"},
		{name: "map of optional strings", members: fn("m: map of STRING to STRING?", "map of STRING to STRING?", `m.SET("c", "")`+"\nreturn m"), args: []string{`{"a":null,"b":""}`}, want: `{"a":null,"b":"","c":""}`},
		{name: "array of optional strings", members: fn("a: array of STRING?", "array of BOOL", "return a.MAP(function (s: STRING?) => s is null)"), args: []string{`[null,"",null]`}, want: "[true,false,true]"},
	})
}

// maxInt8 is the largest INT8 value as a JSON number.
const maxInt8 = "9223372036854775807"

// TestDateRangeTable keeps DATE and TIMESTAMP values within the years 0001
// to 9999.
func TestDateRangeTable(t *testing.T) {
	addDays := fn("d: DATE, n: INT8", "DATE", "return d.ADD_DAYS(n)")
	toDate := fn("s: STRING", "DATE", "return s as DATE")
	toTS := fn("s: STRING", "TIMESTAMP", "return s as TIMESTAMP")
	roundTrip := fn("d: DATE", "array of STRING", "var ts = d as TIMESTAMP\nreturn [\"{ts}\", \"{ts as DATE}\"]")
	runRows(t, []row{
		{name: "add days past 9999", members: addDays, args: []string{`"9999-12-31"`, "1"}, raise: "/RT/OVERFLOW", text: "out of range"},
		{name: "add days before 0001", members: addDays, args: []string{`"0001-01-01"`, "-1"}, raise: "/RT/OVERFLOW", text: "out of range"},
		{name: "add many days", members: addDays, args: []string{`"2026-01-01"`, "200000000"}, raise: "/RT/OVERFLOW", text: "out of range"},
		{name: "add the largest INT8 of days", members: addDays, args: []string{`"2026-01-01"`, maxInt8}, raise: "/RT/OVERFLOW", text: "out of range"},
		{name: "add days up to 9999-12-31", members: addDays, args: []string{`"9999-12-30"`, "1"}, want: `"9999-12-31"`},
		{name: "add days down to 0001-01-01", members: addDays, args: []string{`"0001-01-02"`, "-1"}, want: `"0001-01-01"`},
		{name: "add the whole range of days", members: addDays, args: []string{`"0001-01-01"`, "3652058"}, want: `"9999-12-31"`},
		{name: "days of the whole range", members: fn("a: DATE, b: DATE", "INT8", "return a.DAYS_UNTIL(b)"), args: []string{`"0001-01-01"`, `"9999-12-31"`}, want: "3652058"},
		{name: "date in the year 0", members: toDate, args: []string{`"0000-01-01"`}, raise: "/RT/CONVERSION_ERROR", text: "0001 to 9999"},
		{name: "date in the year 10000", members: toDate, args: []string{`"10000-01-01"`}, raise: "/RT/CONVERSION_ERROR", text: "is not a date"},
		{name: "first date", members: toDate, args: []string{`"0001-01-01"`}, want: `"0001-01-01"`},
		{name: "timestamp in the year 0", members: toTS, args: []string{`"0000-01-01T00:00:00Z"`}, raise: "/RT/CONVERSION_ERROR", text: "0001 to 9999"},
		{name: "timestamp in the year 10000 in UTC", members: toTS, args: []string{`"9999-12-31T23:00:00-05:00"`}, raise: "/RT/CONVERSION_ERROR", text: "0001 to 9999"},
		{name: "timestamp in the year 0 in UTC", members: toTS, args: []string{`"0001-01-01T00:00:00+01:00"`}, raise: "/RT/CONVERSION_ERROR", text: "0001 to 9999"},
		{name: "last timestamp", members: toTS, args: []string{`"9999-12-31T23:59:59.999999Z"`}, want: `"9999-12-31T23:59:59.999999Z"`},
		{name: "first timestamp", members: toTS, args: []string{`"0001-01-01T00:00:00Z"`}, want: `"0001-01-01T00:00:00Z"`},
		{name: "first date as timestamp and back", members: roundTrip, args: []string{`"0001-01-01"`}, want: `["0001-01-01T00:00:00Z","0001-01-01"]`},
		{name: "last date as timestamp and back", members: roundTrip, args: []string{`"9999-12-31"`}, want: `["9999-12-31T00:00:00Z","9999-12-31"]`},
		{name: "last timestamp as date", members: fn("s: STRING", "DATE", "return s as TIMESTAMP as DATE"), args: []string{`"9999-12-31T23:59:59.999999Z"`}, want: `"9999-12-31"`},
	})
	// JSON input outside of the range is an error of the call, not an exception.
	for _, c := range []struct{ params, arg string }{
		{"d: DATE", `"0000-01-01"`},
		{"t: TIMESTAMP", `"9999-12-31T23:00:00-05:00"`},
	} {
		_, err := call(t, map[string]string{"src/C.class": "public class /TRV/C\n" + fn(c.params, "BOOL", "return true") + "\nend\n"}, "/TRV/C", "RUN", c.arg)
		var e *vm.Exception
		if err == nil || errors.As(err, &e) || !strings.Contains(err.Error(), "0001 to 9999") {
			t.Errorf("input %s: %v", c.arg, err)
		}
	}
}

// TestNullAndEmptyEcho passes null and "" through a struct in both
// directions.
func TestNullAndEmptyEcho(t *testing.T) {
	members := fn("o: /TRV/ORDER_INFO", "/TRV/ORDER_INFO", "return o")
	for _, in := range []string{
		`{"ID":"A1","AMOUNT":"1.50","NOTE":null,"COUPON":"","PAID":true}`,
		`{"ID":"A1","AMOUNT":"1.50","NOTE":"","COUPON":null,"PAID":false}`,
	} {
		expect(t, members, in, in)
	}
}

// callWith runs a static method with options and JSON arguments.
func callWith(t testing.TB, image *vm.Image, opts vm.Options, class, method string, args ...string) (string, error) {
	t.Helper()
	m, err := vm.New(image, opts)
	if err != nil {
		t.Fatal(err)
	}
	var raw []json.RawMessage
	for _, a := range args {
		raw = append(raw, json.RawMessage(a))
	}
	out, err := m.CallJSON(context.Background(), class, method, raw)
	return string(out), err
}

// TestLimitsBuiltins checks that built-in methods that build strings or
// arrays count against the memory and collection length limits. The JOIN
// case would build a result of about 100 MB; the limit ends it before
// anything is allocated.
func TestLimitsBuiltins(t *testing.T) {
	image := program(t, map[string]string{"src/C.class": `public class /TRV/C
public static method JOIN_EMPTY(n: INT8, sep: STRING) returns INT8
  var a: array of STRING = []
  for i from 1 to n
    a.APPEND("")
  end
  return a.JOIN(sep).LENGTH()
end
public static method SPLIT(s: STRING, sep: STRING) returns INT8
  return s.SPLIT(sep).LENGTH()
end
public static method REPLACE(s: STRING, old: STRING, repl: STRING) returns INT8
  return s.REPLACE(old, repl).LENGTH()
end
public static method UPPER(s: STRING) returns INT8
  return s.UPPER().LENGTH()
end
public static method LOWER(s: STRING) returns INT8
  return s.LOWER().LENGTH()
end
public static method INSERT_N(n: INT8) returns INT8
  var a: array of INT8 = []
  for i from 1 to n
    a.INSERT(1, i)
  end
  return a.LENGTH()
end
end
`})
	q := func(s string) string { return `"` + s + `"` }
	as := strings.Repeat("a", 10240)
	for _, c := range []struct {
		name, method, limit string
		opts                vm.Options
		args                []string
	}{
		{"join length", "JOIN_EMPTY", "collection length", vm.Options{MaxCollectionLength: 1_000_000}, []string{"100000", q(strings.Repeat("x", 1000))}},
		{"join memory", "JOIN_EMPTY", "memory", vm.Options{MaxMemory: 1 << 20}, []string{"2000", q(strings.Repeat("x", 1024))}},
		{"split memory", "SPLIT", "memory", vm.Options{MaxMemory: 64 << 10}, []string{q(as), q("a")}},
		{"split length", "SPLIT", "collection length", vm.Options{MaxCollectionLength: 100}, []string{q(strings.Repeat(",", 100)), q(",")}},
		{"replace memory", "REPLACE", "memory", vm.Options{MaxMemory: 1 << 20}, []string{q(as), q("a"), q(strings.Repeat("b", 128))}},
		{"replace length", "REPLACE", "collection length", vm.Options{MaxCollectionLength: 100_000}, []string{q(as), q("a"), q(strings.Repeat("b", 128))}},
		{"upper length", "UPPER", "collection length", vm.Options{MaxCollectionLength: 100}, []string{q(strings.Repeat("ɐ", 40))}},
		{"lower length", "LOWER", "collection length", vm.Options{MaxCollectionLength: 100}, []string{q(strings.Repeat("Ⱥ", 40))}},
		{"upper memory", "UPPER", "memory", vm.Options{MaxMemory: 64 << 10}, []string{q(strings.Repeat("a", 100000))}},
		{"insert length", "INSERT_N", "collection length", vm.Options{MaxCollectionLength: 100}, []string{"101"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, err := callWith(t, image, c.opts, "/TRV/C", c.method, c.args...)
			var le *vm.LimitError
			if !errors.As(err, &le) || le.Limit != c.limit {
				t.Fatalf("got %s, %v, want the limit %s", out, err, c.limit)
			}
		})
	}
	// Below the limits the same methods work.
	for _, c := range []struct {
		method string
		opts   vm.Options
		args   []string
		want   string
	}{
		{"JOIN_EMPTY", vm.Options{MaxCollectionLength: 1_000_000}, []string{"1000", q(strings.Repeat("x", 1000))}, "999000"},
		{"SPLIT", vm.Options{MaxCollectionLength: 101}, []string{q(strings.Repeat(",", 100)), q(",")}, "101"},
		{"UPPER", vm.Options{MaxCollectionLength: 120}, []string{q(strings.Repeat("ɐ", 40))}, "40"},
		{"INSERT_N", vm.Options{MaxCollectionLength: 100}, []string{"100"}, "100"},
	} {
		t.Run("within "+c.method, func(t *testing.T) {
			out, err := callWith(t, image, c.opts, "/TRV/C", c.method, c.args...)
			if err != nil || out != c.want {
				t.Fatalf("got %s, %v, want %s", out, err, c.want)
			}
		})
	}
}

// TestLimitsSkipFinally checks that a limit ends the execution: no catch
// sees it and no finally runs.
func TestLimitsSkipFinally(t *testing.T) {
	image := program(t, map[string]string{"src/C.class": `public class /TRV/C
public static method DEEP(n: INT8) returns INT8
  try
    return DEEP(n + 1)
  catch e: /RT/RUNTIME_ERROR
    log info "caught"
    return -1
  finally
    log info "finally"
  end
end
public static method LOOP() returns INT8
  var n: INT8 = 0
  try
    while true
      n = n + 1
    end
  catch e: /RT/RUNTIME_ERROR
    log info "caught"
  finally
    log info "finally"
  end
  return n
end
end
`})
	for _, c := range []struct {
		method, limit string
		opts          vm.Options
		args          []string
	}{
		{"DEEP", "call depth", vm.Options{MaxCallDepth: 30}, []string{"0"}},
		{"LOOP", "budget", vm.Options{Budget: 5000}, nil},
	} {
		t.Run(c.limit, func(t *testing.T) {
			rec := &vm.LogRecorder{}
			c.opts.Log = rec
			_, err := callWith(t, image, c.opts, "/TRV/C", c.method, c.args...)
			var le *vm.LimitError
			if !errors.As(err, &le) || le.Limit != c.limit {
				t.Fatalf("got %v, want the limit %s", err, c.limit)
			}
			if len(rec.Entries) > 0 {
				t.Fatalf("catch or finally ran: %v", rec.Entries)
			}
		})
	}
}
