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
	"strings"
	"testing"
)

// TestJSONDuplicates checks that code never reads JSON in which a member
// name or a map key appears twice: no value is dropped silently.
func TestJSONDuplicates(t *testing.T) {
	const order = `"ID":"A1","AMOUNT":"1.00","PAID":true`
	rows := []struct {
		name, params, returns, arg, want, err string
	}{
		{name: "struct empty then null", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"NOTE":"","NOTE":null}`, err: "NOTE appears twice"},
		{name: "struct null then empty", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"NOTE":null,"NOTE":""}`, err: "NOTE appears twice"},
		{name: "struct key twice", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"ID":"B2"}`, err: "ID appears twice"},
		{name: "struct escaped name", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"NOTE":"","N\u004fTE":null}`, err: "NOTE appears twice"},
		{name: "duplicate before unknown", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"X":1,"NOTE":"","NOTE":""}`, err: "NOTE appears twice"},
		{name: "struct trailing object", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `} {}`, err: "expected an object for /TRV/ORDER_INFO"},
		{name: "struct trailing text", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `}x`, err: "expected an object for /TRV/ORDER_INFO"},
		{name: "string map key twice", params: "o: map of STRING to INT4", returns: "map of STRING to INT4",
			arg: `{"a":1,"b":2,"a":3}`, err: `the key "a" appears twice`},
		{name: "string map empty key twice", params: "o: map of STRING to INT4", returns: "map of STRING to INT4",
			arg: `{"":1,"":2}`, err: `the key "" appears twice`},
		{name: "string map trailing data", params: "o: map of STRING to INT4", returns: "map of STRING to INT4",
			arg: `{"a":1}x`, err: "expected an object"},
		{name: "int map pair twice", params: "o: map of INT4 to STRING", returns: "map of INT4 to STRING",
			arg: `[[1,"x"],[2,"y"],[1,"z"]]`, err: "the key of pair 3 appears twice"},
		{name: "dec map equal keys", params: "o: map of DEC(5,2) to STRING", returns: "map of DEC(5,2) to STRING",
			arg: `[["1.0","a"],["1.00","b"]]`, err: "the key of pair 2 appears twice"},
		{name: "timestamp map same instant", params: "o: map of TIMESTAMP to STRING", returns: "map of TIMESTAMP to STRING",
			arg: `[["2026-01-01T00:00:00Z","a"],["2026-01-01T01:00:00+01:00","b"]]`, err: "the key of pair 2 appears twice"},
		{name: "array element", params: "o: array of /TRV/ORDER_INFO", returns: "array of /TRV/ORDER_INFO",
			arg: `[{` + order + `},{` + order + `,"NOTE":"x","NOTE":null}]`, err: "element 2: NOTE appears twice"},
		{name: "struct in a map", params: "o: map of STRING to /TRV/ORDER_INFO", returns: "map of STRING to /TRV/ORDER_INFO",
			arg: `{"k":{` + order + `,"NOTE":"x","NOTE":null}}`, err: "k: NOTE appears twice"},
		{name: "map in a map", params: "o: map of STRING to map of STRING to INT4", returns: "map of STRING to map of STRING to INT4",
			arg: `{"o":{"a":1,"a":2}}`, err: `o: the key "a" appears twice`},

		{name: "distinct members", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"NOTE":"","COUPON":null}`, want: `{"ID":"A1","AMOUNT":"1.00","NOTE":"","COUPON":null,"PAID":true}`},
		{name: "string map order", params: "o: map of STRING to INT4", returns: "map of STRING to INT4",
			arg: `{"b":1,"a":2,"c":3}`, want: `{"b":1,"a":2,"c":3}`},
		{name: "pair map order", params: "o: map of INT4 to STRING", returns: "map of INT4 to STRING",
			arg: `[[2,"y"],[1,"x"]]`, want: `[[2,"y"],[1,"x"]]`},
		{name: "unknown component", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{` + order + `,"X":1}`, err: "has no component X"},
		{name: "missing component", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `{"AMOUNT":"1.00","PAID":true}`, err: "needs ID"},
		{name: "no object", params: "o: /TRV/ORDER_INFO", returns: "/TRV/ORDER_INFO",
			arg: `[1]`, err: "expected an object for /TRV/ORDER_INFO"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			src := "public class /TRV/C\n" + fn(r.params, r.returns, "return o") + "\nend\n"
			got, err := call(t, map[string]string{"src/C.class": src}, "/TRV/C", "RUN", r.arg)
			if r.err != "" {
				if err == nil || !strings.Contains(err.Error(), r.err) {
					t.Fatalf("got %s, %v; want an error with %q", got, err, r.err)
				}
				return
			}
			if err != nil || got != r.want {
				t.Fatalf("got %s, %v; want %s", got, err, r.want)
			}
		})
	}
}
