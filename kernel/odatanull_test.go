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

package kernel_test

import (
	"net/url"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
)

// TestODataNullAndEmptyString sends and reads null and "" in the nullable
// STRING NOTE of Items: the seed has I1 "it's", I2 "" and I3 null.
func TestODataNullAndEmptyString(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		c := itemsKernel(t, k)
		eva := basicAuth("eva", "secret")
		note := func(id, query string) string {
			t.Helper()
			a := c.do("GET", itemsRoot+"Items('"+id+"')"+query, eva, "")
			if a.status != 200 {
				t.Fatalf("GET %s%s: %d %s", id, query, a.status, a.body)
			}
			switch {
			case strings.Contains(a.body, `"NOTE":""`):
				return `""`
			case strings.Contains(a.body, `"NOTE":null`):
				return "null"
			}
			return a.body
		}

		// Reads.
		for _, query := range []string{"", "?$select=NOTE", "?$format=" + url.QueryEscape("application/json;odata.metadata=none")} {
			if got := note("I2", query); got != `""` {
				t.Errorf("I2%s: NOTE %s, want \"\"", query, got)
			}
			if got := note("I3", query); got != "null" {
				t.Errorf("I3%s: NOTE %s, want null", query, got)
			}
		}
		for _, f := range []struct{ filter, want string }{
			{"NOTE eq ''", "I2"},
			{"NOTE eq null", "I3"},
			{"NOTE ne ''", "I1,I3"},
			{"contains(NOTE,'')", "I1,I2"},
			{"startswith(NOTE,'')", "I1,I2"},
			{"endswith(NOTE,'')", "I1,I2"},
			{"contains(NAME,NOTE)", "I2"},
			{"startswith(NAME,NOTE)", "I2"},
			{"endswith(NAME,NOTE)", "I2"},
			{"not contains(NAME,NOTE)", "I1,I3"},
			{"not endswith(NAME,NOTE)", "I1,I3"},
			{"tolower(NOTE) eq ''", "I2"},
			{"NOTE in ('')", "I2"},
			{"NOTE in ('', null)", "I2,I3"},
			{"NOTE in (null)", "I3"},
			{"not (NOTE in ('', null))", "I1"},
			{"not (NOTE eq '')", "I1,I3"},
		} {
			if _, ids := get(t, c, eva, filtered(f.filter)); strings.Join(ids, ",") != f.want {
				t.Errorf("$filter=%s: %v, want %s", f.filter, ids, f.want)
			}
		}
		if a := c.do("GET", itemsRoot+"Items/$count?$filter="+url.QueryEscape("NOTE eq ''"), eva, ""); a.body != "1" {
			t.Errorf("$count of NOTE eq '': %d %s", a.status, a.body)
		}
		// $filter= is no filter left out, here as through COUNT of
		// /TRBASE/ODATA.
		for _, path := range []string{"Items?$filter=", "Items/$count?$filter=", "Items?$top=", "Items?$format=", "$metadata?$format="} {
			if a := c.do("GET", itemsRoot+path, eva, ""); a.status != 400 && a.status != 406 {
				t.Errorf("GET %s: %d %s, want an error", path, a.status, a.body)
			}
		}
		// SQL sorts null last in ascending order.
		if _, ids := get(t, c, eva, itemsRoot+"Items?$orderby="+url.QueryEscape("NOTE,ITEM_ID")); strings.Join(ids, ",") != "I2,I1,I3" {
			t.Errorf("$orderby=NOTE: %v", ids)
		}
		if _, ids := get(t, c, eva, itemsRoot+"Items?$orderby="+url.QueryEscape("NOTE desc,ITEM_ID")); strings.Join(ids, ",") != "I3,I1,I2" {
			t.Errorf("$orderby=NOTE desc: %v", ids)
		}

		// Writes, each read again.
		for id, body := range map[string]string{
			"E1": `{"ITEM_ID":"E1","NAME":"Empty","REGION":"NORTH","NOTE":""}`,
			"N1": `{"ITEM_ID":"N1","NAME":"Null","REGION":"NORTH","NOTE":null}`,
			"N2": `{"ITEM_ID":"N2","NAME":"Missing","REGION":"NORTH"}`,
		} {
			a := c.do("POST", itemsRoot+"Items", with(eva), body)
			want := "null"
			if id == "E1" {
				want = `""`
			}
			if a.status != 201 || !strings.Contains(a.body, `"NOTE":`+want) {
				t.Errorf("POST %s: %d %s", id, a.status, a.body)
			}
			if got := note(id, ""); got != want {
				t.Errorf("after POST %s: NOTE %s, want %s", id, got, want)
			}
		}
		patch := func(id, body, want string) {
			t.Helper()
			etag := c.do("GET", itemsRoot+"Items('"+id+"')", eva, "").header.Get("ETag")
			if a := c.do("PATCH", itemsRoot+"Items('"+id+"')", with(eva, "If-Match", etag), body); a.status != 204 {
				t.Fatalf("PATCH %s %s: %d %s", id, body, a.status, a.body)
			}
			if got := note(id, ""); got != want {
				t.Errorf("after PATCH %s %s: NOTE %s, want %s", id, body, got, want)
			}
		}
		patch("I2", `{"NOTE":null}`, "null")
		patch("I3", `{"NOTE":""}`, `""`)

		etag := c.do("GET", itemsRoot+"Items('E1')", eva, "").header.Get("ETag")
		if a := c.do("PUT", itemsRoot+"Items('E1')", with(eva, "If-Match", etag), `{"NAME":"Still empty","NOTE":""}`); a.status != 204 {
			t.Fatalf("PUT: %d %s", a.status, a.body)
		}
		if got := note("E1", ""); got != `""` {
			t.Errorf("after PUT: NOTE %s, want \"\"", got)
		}

		// CLOSE writes its TEXT into NOTE: E1 holds "", N1 null.
		for _, x := range []struct{ id, body, want string }{
			{"E1", `{"TEXT":null}`, "null"},
			{"N1", `{"TEXT":""}`, `""`},
		} {
			if a := c.do("POST", itemsRoot+"Items('"+x.id+"')/TRODATA.CLOSE", with(eva), x.body); a.status != 200 || !strings.Contains(a.body, `"NOTE":`+x.want) {
				t.Errorf("CLOSE %s %s: %d %s", x.id, x.body, a.status, a.body)
			}
			if got := note(x.id, ""); got != x.want {
				t.Errorf("after CLOSE %s %s: NOTE %s, want %s", x.id, x.body, got, x.want)
			}
		}
	})
}
