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
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

const measuresRoot = "/rt/odata/tragg/measures/"

// measures creates the rows of /TRAGG/MEASURES: INT4, INT8, DEC(18,2) and
// DEC(18,3) values, some of whose products by the difference of scales
// overflow int64, and null.
func measures(t *testing.T, k *kernel.Kernel) {
	t.Helper()
	for _, m := range [][]string{
		{`"M1"`, "2", "2", `"2.00"`, `"2.000"`},
		{`"M2"`, "6", "4999", `"5.00"`, `"4.999"`},
		{`"M3"`, "null", "9223372036854775807", "null", `"999999999999999.999"`},
		{`"M4"`, "-3", "-9223372036854775807", `"-2.99"`, `"-2.990"`},
		{`"M5"`, "null", "null", "null", "null"},
	} {
		mustSums(t, k, "MEASURE", m...)
	}
}

// TestFieldComparison compares number fields of different scales with
// each other in code: each comparison holds by value, the same on every
// database, and null satisfies none, also below not.
func TestFieldComparison(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		measures(t, k)
		var got []string
		if err := json.Unmarshal([]byte(mustSums(t, k, "FIELDS")), &got); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"PIECES=PRICE: M1",
			"PIECES<>PRICE: M2 M4",
			"PIECES<PRICE: M4",
			"PIECES<=PRICE: M1 M4",
			"PIECES>PRICE: M2",
			"PIECES>=PRICE: M1 M2",
			"not PIECES<PRICE: M1 M2",
			"PRICE=RATE: M1 M4",
			"PRICE<>RATE: M2",
			"PRICE<RATE:",
			"PRICE<=RATE: M1 M4",
			"PRICE>RATE: M2",
			"PRICE>=RATE: M1 M2 M4",
			"not PRICE=RATE: M2",
			"RATE>PRICE:",
			"RATE<PRICE: M2",
			"BIG<RATE: M4",
			"BIG>RATE: M2 M3",
			"BIG=RATE: M1",
			"single PRICE>RATE: M2",
			"count PRICE<=RATE: 2",
		}
		if strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("FIELDS:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}

		got = nil
		if err := json.Unmarshal([]byte(mustSums(t, k, "CHANGE", `"same"`)), &got); err != nil {
			t.Fatal(err)
		}
		want = []string{"updated:2", "deleted:1", "M1:same", "M3:null", "M4:same", "M5:null"}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("CHANGE: %v, want %v", got, want)
		}
	})
}

// TestODataFieldComparison filters with comparisons of two DEC properties
// of different scales: they hold by value, and null compares as a value.
func TestODataFieldComparison(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		aggregateKernel(t, k)
		measures(t, k)
		if _, err := k.Users().Create(ctx, "mia", "secret", kernel.UserOptions{Tenant: model.Some("ACME")}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := k.Roles().Assign(ctx, kernel.Assignment{User: "mia", Role: "/TRAGG/MEASURE_READER", Tenant: "ACME"}, kernel.RoleOptions{By: "test"}); err != nil {
			t.Fatal(err)
		}
		if err := k.ActivateService(ctx, "/TRAGG/MEASURES", "test"); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(k.HTTPHandler())
		t.Cleanup(srv.Close)
		c := client{t, srv.URL}
		mia := basicAuth("mia", "secret")
		ids := func(query string) (collection, string) {
			t.Helper()
			a := c.do("GET", measuresRoot+"Measures?"+query, mia, "")
			if a.status != 200 {
				t.Fatalf("%s: %d %s", query, a.status, a.body)
			}
			var col collection
			if err := json.Unmarshal([]byte(a.body), &col); err != nil {
				t.Fatalf("%s: %v %s", query, err, a.body)
			}
			var out []string
			for _, v := range col.Value {
				id, _ := v["MEASURE_ID"].(string)
				out = append(out, id)
			}
			return col, strings.Join(out, ",")
		}
		for _, tc := range []struct{ filter, want string }{
			{"PRICE eq RATE", "M1,M4,M5"},
			{"PRICE ne RATE", "M2,M3"},
			{"PRICE lt RATE", ""},
			{"RATE lt PRICE", "M2"},
			{"RATE gt PRICE", ""},
			{"PRICE gt RATE", "M2"},
			{"PRICE le RATE", "M1,M4"},
			{"PRICE ge RATE", "M1,M2,M4"},
			{"not (PRICE eq RATE)", "M2,M3"},
			{"not (PRICE lt RATE)", "M1,M2,M3,M4,M5"},
		} {
			if _, got := ids("$filter=" + url.QueryEscape(tc.filter) + "&$orderby=MEASURE_ID"); got != tc.want {
				t.Errorf("%s: %s, want %s", tc.filter, got, tc.want)
			}
		}
		col, got := ids("$filter=" + url.QueryEscape("PRICE ne RATE") + "&$count=true")
		if got != "M2,M3" || col.Count == nil || *col.Count != 2 {
			t.Errorf("$count of PRICE ne RATE: %s %+v", got, col)
		}
		if a := c.do("GET", measuresRoot+"Measures/$count?$filter="+url.QueryEscape("PRICE eq RATE"), mia, ""); a.body != "3" {
			t.Errorf("Measures/$count: %d %s", a.status, a.body)
		}
	})
}
