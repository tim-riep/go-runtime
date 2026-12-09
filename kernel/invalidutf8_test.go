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
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/model"
)

// TestODataInvalidUTF8 sends texts that are not valid UTF-8 in keys,
// $filter literals, other system query options and bodies: every database
// answers 400, never 404, 500 or 201, and nothing is stored. Valid
// non-ASCII text works the same on every database and is stored
// unchanged.
func TestODataInvalidUTF8(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		aggregateKernel(t, k)
		for _, r := range [][]string{{`"A"`, `"A"`}, {`"E"`, `""`}, {`"N"`, "null"}, {`"Ä"`, `"ö"`}} {
			mustSums(t, k, "NOTED", r...)
		}
		if _, err := k.Users().Create(ctx, "mia", "secret", kernel.UserOptions{Tenant: model.Some("ACME")}); err != nil {
			t.Fatal(err)
		}
		for _, role := range []string{"/TRAGG/MEASURE_READER", "/TRAGG/LOCKED_WRITER"} {
			if _, _, err := k.Roles().Assign(ctx, kernel.Assignment{User: "mia", Role: role, Tenant: "ACME"}, kernel.RoleOptions{By: "test"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := k.ActivateService(ctx, "/TRAGG/MEASURES", "test"); err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(k.HTTPHandler())
		t.Cleanup(srv.Close)
		c := client{t, srv.URL}
		mia := basicAuth("mia", "secret")
		if a := c.do("POST", measuresRoot+"Locked", mia, `{"ACCOUNT":"L1","NOTE":""}`); a.status != 201 {
			t.Fatalf("POST L1: %d %s", a.status, a.body)
		}
		for _, x := range []struct{ method, path, body string }{
			{"GET", "Measures('A%FFB')", ""},
			{"GET", "Locked('A%FFB')", ""},
			{"GET", "Locked(ACCOUNT='A%FFB')", ""},
			{"GET", "Measures('%C3')", ""},
			{"GET", "Measures?$orderby=MEASURE_ID%FF", ""},
			{"GET", "Measures?$select=MEASURE_ID,%FF", ""},
			{"GET", "Measures?$expand=%FF", ""},
			{"GET", "Measures?$skiptoken=%FF", ""},
			{"GET", "Measures?$search=%FF", ""},
			{"GET", "Measures?$format=%FF", ""},
			{"POST", "Locked", "{\"ACCOUNT\":\"A\xffB\"}"},
			{"POST", "Locked", `{"ACCOUNT":"L2","NOTE":"\ud800"}`},
			{"PATCH", "Locked('L1')", "{\"NOTE\":\"x\xffy\"}"},
			{"PATCH", "Locked('L1')?$format=%FF", `{"NOTE":"z"}`},
		} {
			if a := c.do(x.method, measuresRoot+x.path, mia, x.body); a.status != 400 {
				t.Errorf("%s %s %q: %d %s", x.method, x.path, x.body, a.status, a.body)
			} else if strings.Contains(a.body, "\xff") {
				t.Errorf("%s %s: the answer repeats the bytes: %s", x.method, x.path, a.body)
			}
		}
		for _, f := range []string{
			"MEASURE_ID eq 'A\xff'", "NOTE eq 'A\xff'", "contains(MEASURE_ID,'\xff')", "NOTE lt '\xc3'",
			"MEASURE_ID in ('A','\xff')", "tolower(NOTE) eq '\xed\xa0\x80'",
		} {
			for _, set := range []string{"Measures", "Locked"} {
				if a := c.do("GET", measuresRoot+set+"?$filter="+url.QueryEscape(f), mia, ""); a.status != 400 {
					t.Errorf("%s %q: %d %s", set, f, a.status, a.body)
				}
			}
		}
		if a := c.do("GET", measuresRoot+"Locked('A%EF%BF%BDB')", mia, ""); a.status != 404 {
			t.Errorf("A�B: %d %s", a.status, a.body)
		}
		a := c.do("GET", measuresRoot+"Locked", mia, "")
		if a.status != 200 || strings.Contains(a.body, "�") || strings.Contains(a.body, `"L2"`) || strings.Count(a.body, `"ACCOUNT"`) != 1 {
			t.Errorf("Locked: %d %s", a.status, a.body)
		}
		if a := c.do("GET", measuresRoot+"Locked('L1')", mia, ""); !strings.Contains(a.body, `"NOTE":""`) {
			t.Errorf("Locked('L1'): %s", a.body)
		}

		// Valid non-ASCII text.
		if a := c.do("POST", measuresRoot+"Locked", mia, `{"ACCOUNT":"Ä1","NOTE":"Grüße"}`); a.status != 201 {
			t.Errorf("POST Ä1: %d %s", a.status, a.body)
		}
		if a := c.do("GET", measuresRoot+"Locked('%C3%841')", mia, ""); a.status != 200 || !strings.Contains(a.body, `"ACCOUNT":"Ä1"`) || !strings.Contains(a.body, `"NOTE":"Grüße"`) {
			t.Errorf("Locked('Ä1'): %d %s", a.status, a.body)
		}
		if a := c.do("GET", measuresRoot+"Measures('%C3%84')", mia, ""); a.status != 200 || !strings.Contains(a.body, `"NOTE":"ö"`) {
			t.Errorf("Measures('Ä'): %d %s", a.status, a.body)
		}
		for _, f := range []string{"MEASURE_ID eq 'Ä'", "NOTE eq 'ö'"} {
			a := c.do("GET", measuresRoot+"Measures?$filter="+url.QueryEscape(f), mia, "")
			if a.status != 200 || !strings.Contains(a.body, `"MEASURE_ID":"Ä"`) || strings.Count(a.body, `"MEASURE_ID"`) != 1 {
				t.Errorf("%s: %d %s", f, a.status, a.body)
			}
		}
	})
}

// TestInvalidUTF8RunArguments runs code with arguments that are not valid
// UTF-8 or hold a lone surrogate escape: they are rejected before the code
// runs and nothing is stored.
func TestInvalidUTF8RunArguments(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		for _, arg := range []string{"\"A\xffB\"", `"\ud800"`, `"A\udc00"`} {
			_, err := runSums(k, "", "NOTED", arg, "null")
			if err == nil || !strings.Contains(err.Error(), "UTF-8") && !strings.Contains(err.Error(), "surrogate") {
				t.Errorf("NOTED %q: %v", arg, err)
			}
		}
		mustSums(t, k, "NOTED", `"Ä"`, `""`)
		if got := entry(t, texts(t, k, `"Z"`), "MEASURE_ID<>"); got != "MEASURE_ID<>: Ä" {
			t.Errorf("stored: %s", got)
		}
	})
}

// TestInvalidUTF8FromNative passes a query parameter that is not valid
// UTF-8 to code: the native method QUERY raises /RT/VALUE_ERROR, which the
// handler catches, and nothing is written; uncaught, it is an internal
// error on every database.
func TestInvalidUTF8FromNative(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		c := httpKernel(t, k)
		if err := k.ActivateHTTPService(context.Background(), "/trhttp"); err != nil {
			t.Fatal(err)
		}
		anna := basicAuth("anna", "secret")
		if a := c.do("POST", "/trhttp/notes?text=A%FFB", anna, ""); a.status != 400 || a.body != "VALUE_ERROR" {
			t.Errorf("invalid text: %d %s", a.status, a.body)
		}
		if a := c.do("GET", "/trhttp/notes", anna, ""); a.body != "0" {
			t.Errorf("notes stored: %s", a.body)
		}
		if a := c.do("POST", "/trhttp/notes?text=%C3%84", anna, ""); a.status != 201 {
			t.Errorf("valid text: %d %s", a.status, a.body)
		}
		if a := c.do("GET", "/trhttp/notes", anna, ""); a.body != "1" {
			t.Errorf("notes stored: %s", a.body)
		}
		a := c.do("GET", "/trhttp/echo?q=%FF", anna, "")
		if code, _ := errorCode(t, a); a.status != 500 || code != "internal-error" {
			t.Errorf("echo: %d %s", a.status, a.body)
		}
	})
}
