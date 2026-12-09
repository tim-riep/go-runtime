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

// texts runs TEXTS with x and returns its entries.
func texts(t *testing.T, k *kernel.Kernel, x string) []string {
	t.Helper()
	var got []string
	if err := json.Unmarshal([]byte(mustSums(t, k, "TEXTS", x)), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// entry returns the entry of TEXTS with the label.
func entry(t *testing.T, got []string, label string) string {
	t.Helper()
	for _, e := range got {
		if strings.HasPrefix(e, label+":") {
			return e
		}
	}
	t.Fatalf("no entry %s in %v", label, got)
	return ""
}

// TestNulInTextWrites writes CHAR and STRING values with U+0000 from code:
// they fail with a check violation on every database and store nothing,
// while "" and null stay distinct values.
func TestNulInTextWrites(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		for _, c := range []struct {
			method string
			args   []string
		}{
			{"NOTED", []string{`"A\u0000B"`, "null"}},
			{"NOTED", []string{`"M9"`, `"x\u0000y"`}},
		} {
			_, err := runSums(k, "", c.method, c.args...)
			if err == nil || !strings.Contains(err.Error(), "/RT/CHECK_VIOLATION") || !strings.Contains(err.Error(), "U+0000") {
				t.Errorf("%s %v: %v", c.method, c.args, err)
			}
		}
		if got := entry(t, texts(t, k, `"M9"`), "MEASURE_ID="); got != "MEASURE_ID=:" {
			t.Errorf("stored: %s", got)
		}
		mustSums(t, k, "NOTED", `"E"`, `""`)
		mustSums(t, k, "NOTED", `"N"`, "null")
		if _, err := runSums(k, "", "RENOTE", `"E"`, `"x\u0000y"`); err == nil || !strings.Contains(err.Error(), "/RT/CHECK_VIOLATION") {
			t.Errorf("RENOTE: %v", err)
		}
		got := texts(t, k, `""`)
		if e := entry(t, got, "NOTE="); e != "NOTE=: E" {
			t.Errorf(`NOTE = "": %s`, e)
		}
		if e := entry(t, got, "NOTE<>"); e != "NOTE<>:" {
			t.Errorf(`NOTE <> "": %s`, e)
		}
	})
}

// TestNulInTextSelects compares text fields with a text containing
// U+0000 in code: no stored text holds it, so every database gives the
// same rows, without an error.
func TestNulInTextSelects(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		aggregateKernel(t, k)
		for _, r := range [][]string{{`"A"`, `"A"`}, {`"AB"`, `"AB"`}, {`"B"`, `"B"`}, {`"E"`, `""`}, {`"N"`, "null"}} {
			mustSums(t, k, "NOTED", r...)
		}
		for _, c := range []struct {
			x    string
			want []string
		}{
			{`"A\u0000Z"`, []string{
				"MEASURE_ID=:",
				"MEASURE_ID<>: A AB B E N",
				"MEASURE_ID<: A",
				"MEASURE_ID<=: A",
				"MEASURE_ID>: AB B E N",
				"MEASURE_ID>=: AB B E N",
				"MEASURE_ID in: B",
				"not MEASURE_ID=: A AB B E N",
				"NOTE=:",
				"NOTE<>: A AB B E",
				"NOTE<: A E",
				"NOTE<=: A E",
				"NOTE>: AB B",
				"NOTE>=: AB B",
				"NOTE in: B",
				"not NOTE=: A AB B E",
				"updated:0",
				"deleted:0",
			}},
			{`"\u0000"`, []string{
				"MEASURE_ID=:",
				"MEASURE_ID<>: A AB B E N",
				"MEASURE_ID<:",
				"MEASURE_ID<=:",
				"MEASURE_ID>: A AB B E N",
				"MEASURE_ID>=: A AB B E N",
				"MEASURE_ID in: B",
				"not MEASURE_ID=: A AB B E N",
				"NOTE=:",
				"NOTE<>: A AB B E",
				"NOTE<: E",
				"NOTE<=: E",
				"NOTE>: A AB B",
				"NOTE>=: A AB B",
				"NOTE in: B",
				"not NOTE=: A AB B E",
				"updated:0",
				"deleted:0",
			}},
		} {
			got := texts(t, k, c.x)
			if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("TEXTS %s:\n%s\nwant:\n%s", c.x, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		}
	})
}

// TestODataNul sends texts with U+0000 in bodies, keys and $filter
// literals: every database answers 400, never 500.
func TestODataNul(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		aggregateKernel(t, k)
		for _, r := range [][]string{{`"A"`, `"A"`}, {`"E"`, `""`}, {`"N"`, "null"}} {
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
		for _, x := range []struct {
			method, path, body string
			status             int
		}{
			{"POST", "Locked", `{"ACCOUNT":"A\u0000B"}`, 400},
			{"POST", "Locked", `{"ACCOUNT":"L1","NOTE":"x\u0000y"}`, 400},
			{"POST", "Locked", `{"ACCOUNT":"L1","NOTE":""}`, 201},
			{"PATCH", "Locked('L1')", `{"NOTE":"x\u0000y"}`, 400},
			{"GET", "Locked('L1')", "", 200},
			{"GET", "Measures('A%00B')", "", 400},
			{"GET", "Locked('A%00B')", "", 400},
			{"GET", "Locked(ACCOUNT='A%00B')", "", 400},
		} {
			if a := c.do(x.method, measuresRoot+x.path, mia, x.body); a.status != x.status {
				t.Errorf("%s %s %s: %d %s, want %d", x.method, x.path, x.body, a.status, a.body, x.status)
			}
		}
		if a := c.do("GET", measuresRoot+"Locked('L1')", mia, ""); !strings.Contains(a.body, `"NOTE":""`) {
			t.Errorf("Locked('L1'): %s", a.body)
		}
		for _, f := range []string{
			"NOTE eq 'x\x00'", "MEASURE_ID lt 'A\x00'", "contains(NOTE,'\x00')", "tolower(NOTE) eq 'a\x00'",
			"MEASURE_ID in ('B','\x00')",
		} {
			for _, set := range []string{"Measures", "Locked"} {
				if a := c.do("GET", measuresRoot+set+"?$filter="+url.QueryEscape(f), mia, ""); a.status != 400 {
					t.Errorf("%s %q: %d %s", set, f, a.status, a.body)
				}
			}
		}
		for f, want := range map[string]string{"NOTE eq ''": `"E"`, "NOTE eq null": `"N"`} {
			a := c.do("GET", measuresRoot+"Measures?$filter="+url.QueryEscape(f), mia, "")
			if a.status != 200 || !strings.Contains(a.body, `"MEASURE_ID":`+want) || strings.Count(a.body, `"MEASURE_ID"`) != 1 {
				t.Errorf("%s: %d %s", f, a.status, a.body)
			}
		}
	})
}

// TestBusinessObjectNulKey reads and changes a business object by a key
// with U+0000: no instance has it, on every database.
func TestBusinessObjectNulKey(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		aggregateKernel(t, k)
		if _, err := k.Users().Create(ctx, "lee", "secret", kernel.UserOptions{Tenant: model.Some("ACME")}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := k.Roles().Assign(ctx, kernel.Assignment{User: "lee", Role: "/TRAGG/LOCKED_WRITER", Tenant: "ACME"}, kernel.RoleOptions{By: "test"}); err != nil {
			t.Fatal(err)
		}
		run := func(method string, args ...string) string {
			t.Helper()
			out, err := runSums(k, "lee", method, args...)
			if err != nil {
				t.Fatalf("%s: %v", method, err)
			}
			var s string
			if err := json.Unmarshal([]byte(out), &s); err != nil {
				t.Fatalf("%s: %v %s", method, err, out)
			}
			return s
		}
		if got := run("LOCKED_CREATE", `"L1"`, `"n"`); got != "ok" {
			t.Fatalf("LOCKED_CREATE: %s", got)
		}
		for _, c := range []struct{ method, account, want string }{
			{"LOCKED_READ", `"L1"`, "rows:1"},
			{"LOCKED_READ", `"A\u0000B"`, "rows:0"},
			{"LOCKED_UPDATE", `"L1"`, "ok"},
			{"LOCKED_UPDATE", `"A\u0000B"`, "NOT_FOUND"},
			{"LOCKED_UPDATE", `"L1\u0000"`, "NOT_FOUND"},
		} {
			if got := run(c.method, c.account); got != c.want {
				t.Errorf("%s %s: %s, want %s", c.method, c.account, got, c.want)
			}
		}
		if got := run("LOCKED_CREATE", `"L2"`, `"x\u0000y"`); got != "DATABASE" {
			t.Errorf("LOCKED_CREATE with U+0000: %s", got)
		}
		if got := run("LOCKED_READ", `"L2"`); got != "rows:0" {
			t.Errorf("L2 stored: %s", got)
		}
	})
}
