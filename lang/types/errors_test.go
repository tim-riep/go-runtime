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

package types_test

import (
	"testing"

	"github.com/tim-riep/go-runtime/lang/types"
)

// method wraps a body into a static method M with parameters params.
func method(params, returns, body string) string {
	head := "public static method M(" + params + ")"
	if returns != "" {
		head += " returns " + returns
	}
	return head + "\n" + body + "\nend"
}

// TestErrorTable checks the diagnostics of the type checker for small
// methods: each row compiles with its code and message, or compiles
// without error when code is "".
func TestErrorTable(t *testing.T) {
	for _, c := range []struct {
		name     string
		members  string
		code     string
		contains string
	}{
		// Expressions.
		{"number and string", method("a: INT4, s: STRING", "INT4", "return a * s"), types.CodeType, "needs numbers"},
		{"plus with number", method("a: INT4, s: STRING", "STRING", "return s + a"), types.CodeType, "+ joins two strings"},
		{"compare string and number", method("a: INT4, s: STRING", "BOOL", "return a < s"), types.CodeType, "cannot compare"},
		{"convert bool to date", method("b: BOOL", "DATE", "return b as DATE"), types.CodeType, "cannot be converted"},
		{"narrowing without as", method("a: INT8", "INT4", "return a"), types.CodeType, "is INT8, but INT4 is needed"},
		{"narrowing decimal", method("a: DEC(15,4)", "DEC(15,2)", "return a"), types.CodeType, "but DEC(15,2) is needed"},
		{"too many digits", method("", "DEC(38,0)", "return 1234567890123456789012345678901234567890.0"), types.CodeType, "has more than 38 digits"},
		{"integer beyond INT8", method("", "", "var x = 9223372036854775808"), types.CodeType, "does not fit into INT8"},
		{"large integer as decimal", method("", "DEC(38,0)", "return 9223372036854775808"), "", ""},
		{"product scale", method("a: DEC(38,30), b: DEC(38,30)", "", "var x = a * b"), types.CodeType, "the product has more than"},
		{"unknown variable", method("", "INT4", "return y"), types.CodeUnknown, "unknown variable y"},
		{"unknown component", method("o: /TRT/ORDER_INFO", "STRING", "return o.NAME"), types.CodeUnknown, "has no component NAME"},
		{"unknown method", method("s: STRING", "STRING", "return s.SHOUT()"), types.CodeUnknown, "has no method SHOUT"},
		{"too few arguments", method("s: STRING", "STRING", "return s.SUBSTRING()"), types.CodeType, "arguments given"},
		{"named argument to a positional method", method("s: STRING", "STRING", "return s.SUBSTRING(FROM: 1, LENGTH: 2)"), types.CodeType, "given by position"},
		{"unknown named argument", method("", "/TRT/ORDER_INFO", `return new /TRT/ORDER_INFO(ID: "1", AMOUNT: 1.00, PAID: true, COLOR: 1)`), types.CodeUnknown, "has no component COLOR"},
		{"call of a non function", method("a: INT4", "INT4", "return a(1)"), types.CodeType, "is not a function"},
		{"enum ordering", method("a: /TRT/RATING, b: /TRT/RATING", "BOOL", "return a < b"), types.CodeType, "enum constants are compared with = and <> only"},
		{"enum equality", method("a: /TRT/RATING", "BOOL", "return a = /TRT/RATING.HIGH"), "", ""},
		{"mixed case", method("", "INT4", "var Count = 1\nreturn Count"), types.CodeCase, "mixes upper and lower case"},
		{"string times number", method("s: STRING", "STRING", `return s * 2`), types.CodeType, "needs numbers"},
		{"unary minus on string", method("s: STRING", "STRING", "return -s"), types.CodeType, "- needs a number"},
		{"condition not bool", method("a: INT4", "", "if a\nend"), types.CodeType, "BOOL is needed"},
		{"show a function as text", method("", "STRING", "var f = function (x: INT4) => x\nreturn \"{f}\""), types.CodeType, "cannot be shown as text"},
		{"implicit widening", method("a: INT4, d: DEC(15,2)", "DEC(15,4)", "var b: INT8 = a\nreturn d"), "", ""},

		// Control flow.
		{"missing return", method("a: INT4", "INT4", "if a > 0\n  return 1\nend"), types.CodeReturn, "must return a"},
		{"break outside a loop", method("", "", "break"), types.CodeStatement, "break and continue are only allowed in loops"},
		{"continue outside a loop", method("", "", "continue"), types.CodeStatement, "break and continue are only allowed in loops"},
		{"code after return", method("", "INT4", "return 1\nvar x = 2"), types.CodeStatement, "this statement is never reached"},
		{"code after raise", method("", "", "raise /TRT/FAILED with \"x\"\nvar x = 2"), types.CodeStatement, "never reached"},
		{"unused value", method("a: INT4", "", "a"), types.CodeStatement, "the value of the expression is not used"},
		{"return without value", method("", "INT4", "return"), types.CodeReturn, "return needs a value"},
		{"return a value from a procedure", method("", "", "return 1"), types.CodeReturn, "this method returns no value"},
		{"assign a constant", "public constant LIMIT: INT4 = 1\n" + method("", "", "LIMIT = 2"), types.CodeStatement, "is a constant"},
		{"assign a method", method("", "", "M = 2"), types.CodeStatement, "cannot assign to the method"},
		{"closure assigns", method("", "", "var n = 1\nvar f = function (x: INT4) returns INT4\n  n = x\n  return x\nend"), types.CodeStatement, "cannot assign n of the enclosing method"},
		{"closure reads", method("", "INT4", "var n = 1\nvar f = function (x: INT4) => x + n\nreturn f(2)"), "", ""},
		{"loop over a number", method("a: INT4", "", "for x in a\nend"), types.CodeType, "cannot loop over"},
		{"count with decimals", method("", "", "for i from 1.5 to 3\nend"), types.CodeType, "counts with INT4 or INT8"},
		{"map loop with one name", method("m: map of STRING to INT4", "", "for x in m\nend"), types.CodeType, "loops over maps name key and value"},
		{"assert outside a test class", method("", "", "assert true"), types.CodeTest, "assert is only allowed in test classes"},
		{"declared twice", method("", "", "var a = 1\nvar a = 2"), types.CodeDuplicate, "a is already declared"},

		// null and the empty string.
		{"empty string to a non optional", method("", "STRING", `var s: STRING = ""`+"\nreturn s"), "", ""},
		{"null to a non optional", method("", "STRING", "var s: STRING = null\nreturn s"), types.CodeNullCheck, "null"},
		{"null as argument", method("s: STRING", "INT8", "return s.INDEX_OF(null) default 0"), types.CodeNullCheck, "argument 1 cannot be null; it is STRING"},
		{"null in a placeholder", method("", "STRING", `return "{null}"`), types.CodeNullCheck, "null cannot be used here"},
		{"optional without check", method("s: STRING?", "INT8", "return s.LENGTH()"), types.CodeNullCheck, "may be null; check it"},
		{"optional to non optional", method("s: STRING?", "STRING", "return s"), types.CodeNullCheck, "is not optional"},
		{"is empty unchecked", method("s: STRING?", "BOOL", "return s is empty"), types.CodeEmpty, "check is not null first"},
		{"is empty checked", method("s: STRING?", "BOOL", "return s is not null and s is empty"), "", ""},
		{"is empty on a number", method("a: INT4", "BOOL", "return a is empty"), types.CodeType, "is empty applies to"},
		{"default on a non optional", method("s: STRING", "STRING", `return s default "x"`), types.CodeNullCheck, "default is not needed"},
		{"default of another type", method("s: STRING?", "STRING", "return s default 1"), types.CodeType, "the default is"},
		{"compare with null", method("s: STRING?", "BOOL", "return s = null"), types.CodeNullCheck, "compare with is null"},
		{"check ends with assignment", method("s: STRING?", "INT8", "if s is not null\n  s = null\n  return s.LENGTH()\nend\nreturn 0"), types.CodeNullCheck, "may be null"},
		{"attribute check ends with a call", "private attribute NOTE: STRING?\npublic method N()\nend\npublic method M() returns INT8\n  if NOTE is not null\n    N()\n    return NOTE.LENGTH()\n  end\n  return 0\nend", types.CodeNullCheck, "may be null"},
		{"attribute check holds without a call", "private attribute NOTE: STRING?\npublic method M() returns INT8\n  if NOTE is not null\n    return NOTE.LENGTH()\n  end\n  return 0\nend", "", ""},
		{"is null on a non optional", method("s: STRING", "BOOL", "return s is null"), types.CodeNullCheck, "is never null"},
		{"missing required component", method("", "/TRT/ORDER_INFO", `return new /TRT/ORDER_INFO(ID: "1", PAID: true)`), types.CodeNullCheck, "AMOUNT is not optional and must be given"},
		{"optional component may be left out", method("", "/TRT/ORDER_INFO", `return new /TRT/ORDER_INFO(ID: "1", AMOUNT: 1.00, PAID: true)`), "", ""},
		{"var from null", method("", "", "var x = null"), types.CodeType, "cannot be derived from null"},
		{"function returning null", method("", "", "var f = function () => null"), types.CodeType, "cannot be derived from null"},
		{"optional var without value", method("", "", "var x: INT4?\nvar y = x default 1"), "", ""},

		// Exceptions.
		{"raise not declared", method("", "", `raise /TRT/FAILED with "x"`), types.CodeException, "neither caught nor declared"},
		{"raise declared", "public static method M() raises /TRT/FAILED\n  raise /TRT/FAILED with \"x\"\nend", "", ""},
		{"raise caught", method("", "", "try\n  raise /TRT/FAILED with \"x\"\ncatch e: /TRT/FAILED\nend"), "", ""},
		{"raise caught by base class", method("", "", "try\n  raise /TRT/FAILED with \"x\"\ncatch e: /RT/EXCEPTION\nend"), "", ""},
		{"new runtime error", method("", "", `var e = new /RT/OVERFLOW("x")`), types.CodeException, "only the kernel creates runtime errors"},
		{"raise runtime error", method("", "", `raise /RT/OVERFLOW with "x"`), types.CodeException, "only the kernel raises runtime errors"},
		// A catch of an exception that the block cannot raise is accepted.
		{"catch of an exception never raised", method("", "", "try\n  var x = 1\ncatch e: /TRT/FAILED\nend"), "", ""},
		{"raise a non exception", method("", "", "raise /TRT/C"), types.CodeException, "is not an exception class"},
		{"catch a non exception", method("", "", "try\n  var x = 1\ncatch e: /TRT/C\nend"), types.CodeException, "is not an exception class"},
		{"declare a runtime error", "public static method M() raises /RT/OVERFLOW\nend", types.CodeException, "needs no declaration"},
		{"catch a runtime error", method("a: INT4", "INT4", "try\n  return 1 / a\ncatch e: /RT/RUNTIME_ERROR\n  return 0\nend"), "", ""},

		// Structures, arrays and maps.
		{"component given twice", method("", "/TRT/ORDER_INFO", `return new /TRT/ORDER_INFO(ID: "1", ID: "2", AMOUNT: 1.00, PAID: true)`), types.CodeDuplicate, "ID is given twice"},
		{"positional struct argument", method("", "/TRT/ORDER_INFO", `return new /TRT/ORDER_INFO("1", 1.00, true)`), types.CodeType, "are given by name"},
		{"index on a number", method("a: INT4", "INT4", "return a[1]"), types.CodeType, "applies to arrays and maps"},
		{"bytes as map key", method("", "", "var m = new map of BYTES to INT4"), types.CodeType, "cannot be a map key"},
		{"optional map key", method("", "", "var m = new map of STRING? to INT4"), types.CodeType, "cannot be a map key"},
		{"empty array literal", method("", "", "var a = []"), types.CodeType, "the element type of [] cannot be derived"},
		{"empty map literal", method("", "", "var m = [:]"), types.CodeType, "the types of [:] cannot be derived"},
		{"typed empty literals", method("", "", "var a: array of INT4 = []\nvar m: map of STRING to INT4 = [:]"), "", ""},
		{"array of mixed types", method("", "", `var a = [1, "x"]`), types.CodeType, ""},
		{"lookup unknown field", method("a: /TRT/ORDER_ARRAY", "", `var o = a.LOOKUP(NAME: "1")`), types.CodeUnknown, "NAME"},
		{"lookup wrong type", method("a: /TRT/ORDER_ARRAY", "", "var o = a.LOOKUP(ID: true)"), types.CodeType, "BOOL"},
		{"lookup", method("a: /TRT/ORDER_ARRAY", "STRING", `var o = a.LOOKUP(ID: "1")`+"\nif o is null\n  return \"\"\nend\nreturn o.ID"), "", ""},
		{"append wrong type", method("", "", `var a: array of INT4 = []`+"\na.APPEND(\"x\")"), types.CodeType, "is needed"},
		{"new of a kernel exception", method("", "", "var x = new /RT/EXCEPTION(\"x\")"), "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			sources := class(c.members)
			if c.code == "" {
				expectOK(t, sources)
				return
			}
			expectError(t, sources, c.code, c.contains)
		})
	}
}
