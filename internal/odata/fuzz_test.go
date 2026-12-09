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

package odata_test

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tim-riep/go-runtime/internal/odata"
	"github.com/tim-riep/go-runtime/model"
)

// The fuzz tests feed requests of clients to the parsers of OData. They
// never panic, answer errors with a status, a code and a message, and
// what they accept holds together.

// checkError checks an error for input that a parser rejected. inputs
// are the decoded inputs: a message may only contain the %! of a wrong
// format if they do.
func checkError(t *testing.T, e *odata.Error, inputs ...string) {
	t.Helper()
	switch e.Status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusNotImplemented:
	default:
		t.Fatalf("status %d of %v", e.Status, e)
	}
	if e.Code == "" {
		t.Fatalf("no code: %+v", e)
	}
	given := false
	for _, in := range inputs {
		given = given || strings.Contains(in, "%!")
	}
	for _, lang := range []string{"en", "de"} {
		if m := e.Message(lang); m == "" || strings.Contains(m, "%!") && !given {
			t.Fatalf("message in %s: %q", lang, m)
		}
	}
}

// rows returns rows of a type: every field with a value of the type of
// its domain, every field null, and every text field "". null and "" are
// different values and stay so.
func rows(t *odata.EntityType) []map[string]any {
	full, null, empty := map[string]any{}, map[string]any{}, map[string]any{}
	for _, p := range t.Properties {
		if p.Field == nil {
			continue
		}
		var v any
		switch p.Domain.Type {
		case model.Char, model.String:
			v = "Alpha"
			empty[p.Field.Name] = ""
		case model.Int4, model.Int8:
			v = int64(1)
		case model.Dec:
			v = "10.5"
		case model.Bool:
			v = true
		case model.Date:
			v = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		case model.Timestamp:
			v = time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC)
		case model.UUID:
			v = "1b4e28ba-2fa1-11d2-883f-0016d3cca427"
		case model.Blob:
			v = []byte{1, 2}
		}
		full[p.Field.Name] = v
		null[p.Field.Name] = nil
	}
	return []map[string]any{full, null, empty}
}

func FuzzParseFilter(f *testing.F) {
	for _, s := range []string{
		// The filters of the tests of the kernel.
		"NAME eq 'Alpha'", "NOTE eq null", "NOTE eq ''", "NOTE ne 'it''s'", "NOTE ne null", "not (PRIORITY eq 1)",
		"PRIORITY in (1, 2)", "PRIORITY in (2, null)", "contains(NAME, 'amm')", "startswith(tolower(NAME), 'b')",
		"endswith(NAME, 'a')", "toupper(NAME) eq 'BETA'", "AMOUNT gt 15", "AMOUNT le 10.5", "QUANTITY eq 9007199254740993",
		"DUE_ON ge 2026-01-01", "DONE_AT lt 2027-01-01T00:00:00Z", "REFERENCE eq 1b4e28ba-2fa1-11d2-883f-0016d3cca427",
		"ACTIVE eq true", "ACTIVE ne true", "(PRIORITY eq 1 or PRIORITY eq 2) and REGION eq 'NORTH'", "contains(NAME, '')",
		"PRIORITY add 1 eq 2", "length(NAME) gt 1", "Parts/any(p: p/COUNT gt 1)", "NAME eq", "NOPE eq 1",
		"PRIORITY eq 'x'", "NAME gt null", "COUNT gt 1",
		// Broken and unusual ones.
		"contains(", "tolower(", "NAME in (", "'x", "REFERENCE eq 1b4e28ba-2fa1-11d2-883f-0016d3cca427x",
		"DONE_AT eq 2026-01-01T00:00Z", "AMOUNT eq 1e3", "((((", "NOT", "not", "NAME eq 'Grüße'", "NAME eq '\xc3",
		"DUE_ON eq 2026-13-45", "NAME eq NAME", "NAME eq NOTE", "DATA eq null", "Parts eq 1", "$it eq 1", "A.B eq 1",
		"PRIORITY eq -1", "AMOUNT eq -0.5", "ITEM_ID eq 'I1' and", "%!d", "contains(NAME, NAME)", "1 eq PRIORITY",
		"NAME eq 'a\x00b'", "NAME eq 'a\xffb'", "contains(NAME,'\xed\xa0\x80')", "NAME\xff eq 'a'",
	} {
		f.Add(s)
	}
	m := itemsModel(f)
	types := []*odata.EntityType{m.Set("Items").Type, m.Set("Parts").Type}
	data := map[*odata.EntityType][]map[string]any{}
	for _, t := range types {
		data[t] = rows(t)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, et := range types {
			x, e := odata.ParseFilter(s, et)
			if e != nil {
				checkError(t, e, s)
				continue
			}
			if x == nil {
				t.Fatalf("%q: no expression and no error", s)
			}
			// Text values are always valid UTF-8.
			if !utf8.ValidString(s) {
				t.Fatalf("%q is not valid UTF-8 and was accepted", s)
			}
			for _, row := range data[et] {
				if _, e := odata.Matches(x, row); e != nil {
					checkError(t, e, s)
				}
			}
		}
	})
}

func FuzzParseQuery(f *testing.F) {
	for _, s := range []string{
		"$filter=" + url.QueryEscape("NAME eq 'Alpha'"), "$count=true", "$expand=Parts", "$orderby=NAME&$select=NAME",
		"$orderby=" + url.QueryEscape("REGION desc,NAME"), "$orderby=PRIORITY", "$skip=1&$top=1", "$top=2", "$top=-1",
		"$search=x", "$wat=1", "$apply=" + url.QueryEscape("groupby((REGION))"),
		"$expand=" + url.QueryEscape("Parts($filter=COUNT gt 1)"), "$expand=" + url.QueryEscape("Parts/Items"),
		"$filter=" + url.QueryEscape("ITEM_ID eq 'I1'") + "&$select=NAME&$expand=" + url.QueryEscape("Parts($select=NAME),Regions"),
		"$format=" + url.QueryEscape("application/json;IEEE754Compatible=true"),
		"$expand=Parts(", "$expand=Parts()", "$expand=Parts($select=NAME;)", "$expand=*", "$select=*,NAME", "$select=Parts",
		"$top=", "$count=TRUE", "$skiptoken=10", "$top=1&$top=2", "tenant=ACME&lang=de", "$orderby=NAME%20up",
		"$orderby=NAME%20asc%20desc", "$select=NAME,,NOTE", "%zz", "$skip=99999999999999999999", "$filter=%25!d",
		"$filter=NAME%20eq%20%27%FF%27", "$orderby=%FF", "$search=%C3", "$skiptoken=%FF", "tenant=%FF",
	} {
		f.Add(s)
	}
	items := itemsModel(f).Set("Items").Type
	f.Fuzz(func(t *testing.T, raw string) {
		// Like the requests of the kernel, pairs that do not parse are
		// dropped and the others kept.
		values, _ := url.ParseQuery(raw)
		q, e := odata.ParseQuery(values, items)
		if e != nil {
			var inputs []string
			for k, vs := range values {
				inputs = append(inputs, k)
				inputs = append(inputs, vs...)
			}
			checkError(t, e, inputs...)
			return
		}
		for k, vs := range values {
			if !strings.HasPrefix(k, "$") {
				continue
			}
			if !utf8.ValidString(k) {
				t.Fatalf("option %q is not valid UTF-8 and was accepted", k)
			}
			for _, v := range vs {
				if !utf8.ValidString(v) {
					t.Fatalf("%s=%q is not valid UTF-8 and was accepted", k, v)
				}
			}
		}
		if q.Top < -1 || q.Skip < 0 || q.SkipToken < 0 {
			t.Fatalf("numbers %+v", q)
		}
		for _, o := range q.OrderBy {
			if o.P == nil {
				t.Fatalf("$orderby without property: %+v", q)
			}
		}
		for _, p := range q.Select {
			if p == nil {
				t.Fatalf("$select with nil: %+v", q)
			}
		}
		for _, x := range q.Expand {
			if x.Nav == nil {
				t.Fatalf("$expand without navigation: %+v", q)
			}
			for _, p := range x.Select {
				if p == nil {
					t.Fatalf("$expand with nil: %+v", q)
				}
			}
		}
		odata.SortRows(rows(items), q.OrderBy, items.Key)
	})
}

// checkKey checks that a key names every key property of a type once.
func checkKey(t *testing.T, path string, et *odata.EntityType, key []odata.KeyValue) {
	t.Helper()
	if key == nil {
		return
	}
	seen := map[*odata.Property]bool{}
	for _, kv := range key {
		if kv.P == nil || !kv.P.Key || seen[kv.P] {
			t.Fatalf("%q: key %+v", path, key)
		}
		seen[kv.P] = true
	}
	for _, k := range et.Key {
		if !seen[k] {
			t.Fatalf("%q: key %+v lacks %s", path, key, k.Name)
		}
	}
	if len(key) != len(et.Key) {
		t.Fatalf("%q: key %+v", path, key)
	}
}

func FuzzParsePath(f *testing.F) {
	for _, s := range []string{
		"Items", "Items('I1')", "Items('I1')/Parts", "Items/$count", "Items('I1')/TRODATA.CLOSE", "STATS",
		"Parts(00000000-0000-0000-0000-000000000009)", "Items('a''b')", "Items(", "%zz", "''/", "Items('I1')/Parts('x')/$count",
		"Items(ITEM_ID='I1')", "Items('I1')/Parts(00000000-0000-0000-0000-000000000009)", "Items('I1')/NAME",
		"Items('I1')/$value", "Items('I1')/Other.CLOSE", "Items('I1')/Regions", "Items('I1')/Regions('N')",
		"ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',VALID_FROM=2026-01-01)",
		"ExchangeRates(FROM_CURRENCY='EUR',FROM_CURRENCY='USD',VALID_FROM=2026-01-01)",
		"ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',VALID_FROM=2026-01-01,X=1)",
		"Companies('C1')/Country", "Companies('C1')/Country('DE')", "Companies('C1')/Contacts", "Companies/$count",
		"Companies('C1')/TRDEMOFIN.BLOCK", "Items('%25!d')", "Items()", "Items('I1')/Parts()",
		"Items('a%FFb')", "It%FFems", "Items(ITEM_ID='%C3')", "Items('%C3%84')",
	} {
		f.Add(s)
	}
	models := []*odata.Model{itemsModel(f), companyModel(f)}
	f.Fuzz(func(t *testing.T, escaped string) {
		var inputs []string
		for _, s := range strings.Split(escaped, "/") {
			u, _ := url.PathUnescape(s)
			inputs = append(inputs, u)
		}
		for _, m := range models {
			p, e := odata.ParsePath(m, escaped)
			if e != nil {
				checkError(t, e, inputs...)
				continue
			}
			for _, in := range inputs {
				if !utf8.ValidString(in) {
					t.Fatalf("%q: segment %q is not valid UTF-8 and was accepted", escaped, in)
				}
			}
			if p.Import != nil {
				continue
			}
			if p.Set == nil || p.Type() == nil {
				t.Fatalf("%q: %+v", escaped, p)
			}
			checkKey(t, escaped, p.Set.Type, p.Key)
			if p.NavKey != nil {
				if p.Nav == nil {
					t.Fatalf("%q: key of no navigation", escaped)
				}
				checkKey(t, escaped, p.Nav.Type, p.NavKey)
			}
		}
	})
}

// checkTexts checks that every text of an entity body and its children is
// valid UTF-8.
func checkTexts(t *testing.T, b *odata.EntityBody) {
	t.Helper()
	for name, v := range b.Fields {
		if s, ok := v.(string); ok && !utf8.ValidString(s) {
			t.Fatalf("%s: %q is not valid UTF-8", name, s)
		}
	}
	for _, c := range b.Children {
		for _, child := range c.Entities {
			checkTexts(t, child)
		}
	}
}

func FuzzDecodeEntity(f *testing.F) {
	for _, s := range []string{
		`{"ITEM_ID":"I5","NAME":"Delta","REGION":"NORTH","AMOUNT":"1.5","Parts":[{"NAME":"Bolt","COUNT":3},{"NAME":"Nut"}]}`,
		`{"NAME":"Hinge"}`, `{"ITEM_ID":"I6","NAME":"Epsilon","REGION":"SOUTH","PRIORITY":2}`,
		`{"ITEM_ID":"I7","NAME":"x","REGION":"NORTH","STATUS":"CLOSED"}`, `{"ITEM_ID":"I7","NAME":"x","REGION":"NORTH","COLOUR":"red"}`,
		`{"ITEM_ID":"I7","NAME":"x","REGION":"NORTH","Parts":[{"PART_ID":"00000000-0000-0000-0000-000000000009"}]}`,
		`{"ITEM_ID":"I7","NAME":"x","REGION":"NORTH","PRIORITY":1.5}`, `{"ITEM_ID":"I7","NAME":"x","REGION":"NORTH","AMOUNT":1.123}`,
		`{"ITEM_ID":"I7","NAME":"x","REGION":null}`, `{"NOTE":null}`, `{"NOTE":""}`,
		`{"NOTE":null,"AMOUNT":"12345678901.25","QUANTITY":"9223372036854775807"}`, `{"NOTE":"","AMOUNT":99.99}`,
		`{"STATUS":"CLOSED"}`, `{"REGION":"SOUTH"}`, `{"ITEM_ID":"I8"}`, `{"Parts":[]}`, `{"Parts":null}`,
		`{"AMOUNT":1e400}`, `{"QUANTITY":12345678901234567890}`, `{"PRIORITY":"1.5"}`, `{"DUE_ON":"2026-02-30"}`,
		`{"DONE_AT":"2026-01-01T00:00:00+01:00"}`, `{"REFERENCE":"1B4E28BA-2FA1-11D2-883F-0016D3CCA427"}`, `{"DATA":"AQI="}`,
		`{"ACTIVE":"true"}`, `{"Regions@odata.bind":"Regions('N')"}`, `{"@odata.etag":"W/\"x\""}`, `{"NOTE":"a","NOTE":"b"}`,
		"{\"NOTE\":\"a\xffb\"}", `{"NOTE":"\ud800"}`, `{"NOTE":"\ud83d\ude00"}`, `{"Parts":[{"NAME":"\udc00"}]}`,
		`[]`, `"x"`, `{"NOTE":`, `{`, ``, `null`, `{} {}`, `{"NOTE" : null }`, `{"COUNT":-2147483649}`,
	} {
		f.Add([]byte(s), uint8(0))
		f.Add([]byte(s), uint8(1))
	}
	m := itemsModel(f)
	types := []*odata.EntityType{m.Set("Items").Type, m.Set("Parts").Type}
	kinds := []string{odata.ChangeCreate, odata.ChangePatch, odata.ChangeReplace}
	f.Fuzz(func(t *testing.T, body []byte, k uint8) {
		kind := kinds[int(k)%len(kinds)]
		for _, et := range types {
			b, e := odata.DecodeEntity(et, body, kind)
			if e != nil {
				checkError(t, e, string(body))
				continue
			}
			if len(b.Fields) != len(b.Order) {
				t.Fatalf("fields %v, order %v", b.Fields, b.Order)
			}
			// Nothing is replaced: the body is valid UTF-8, and so is every
			// text decoded from it.
			if !utf8.Valid(body) {
				t.Fatalf("%q is not valid UTF-8 and was accepted", body)
			}
			checkTexts(t, b)
			for _, name := range b.Order {
				if _, ok := b.Fields[name]; !ok {
					t.Fatalf("order names %s, which has no value", name)
				}
			}
			if len(b.Children) > 0 && kind != odata.ChangeCreate {
				t.Fatalf("children for %s", kind)
			}
			// A value is null exactly when the body says null; "" stays a
			// value.
			keys, vals, e := odata.DecodeObject(body)
			if e != nil {
				t.Fatalf("the object decodes no more: %v", e)
			}
			for _, name := range keys {
				p := et.Property(name)
				if p == nil {
					continue
				}
				v, ok := b.Fields[p.Field.Name]
				if !ok {
					t.Fatalf("%s is missing", name)
				}
				if null := bytes.Equal(bytes.TrimSpace(vals[name]), []byte("null")); null != (v == nil) {
					t.Fatalf("%s: %s gives %#v", name, vals[name], v)
				}
			}
		}
	})
}
