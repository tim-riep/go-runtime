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
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/odata"
	"github.com/tim-riep/go-runtime/model"
)

// itemRows are rows of /TRODATA/ITEMS in the form of the transaction
// buffer, by field name.
func itemRows() []map[string]any {
	day := func(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }
	return []map[string]any{
		{"ITEM_ID": "I1", "NAME": "Alpha", "STATUS": "NEW", "NOTE": nil, "AMOUNT": "10.50", "QUANTITY": int64(3), "ACTIVE": true,
			"DUE_ON": day(2), "DONE_AT": time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)},
		{"ITEM_ID": "I2", "NAME": "Beta", "STATUS": "CLOSED", "NOTE": "", "AMOUNT": "-1.00", "QUANTITY": int64(1), "ACTIVE": false,
			"DUE_ON": day(3), "DONE_AT": nil},
		{"ITEM_ID": "I3", "NAME": "it's", "STATUS": "NEW", "NOTE": "x", "AMOUNT": nil, "QUANTITY": nil, "ACTIVE": nil,
			"DUE_ON": nil, "DONE_AT": time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
	}
}

func matching(t *testing.T, filter string) []string {
	t.Helper()
	return matchingIn(t, filter, itemRows())
}

// matchingIn returns the ITEM_ID of the rows that match the filter.
func matchingIn(t *testing.T, filter string, rows []map[string]any) []string {
	t.Helper()
	items := itemsModel(t).Set("Items").Type
	x, e := odata.ParseFilter(filter, items)
	if e != nil {
		t.Fatalf("%s: %v", filter, e)
	}
	var out []string
	for _, r := range rows {
		ok, e := odata.Matches(x, r)
		if e != nil {
			t.Fatalf("%s: %v", filter, e)
		}
		if ok {
			out = append(out, r["ITEM_ID"].(string))
		}
	}
	return out
}

func TestFilterMatches(t *testing.T) {
	cases := map[string][]string{
		"NOTE eq null":                         {"I1"},
		"NOTE eq ''":                           {"I2"},
		"NOTE ne null":                         {"I2", "I3"},
		"NOTE ne ''":                           {"I1", "I3"},
		"null eq NOTE":                         {"I1"},
		"NAME eq 'it''s'":                      {"I3"},
		"QUANTITY gt 1":                        {"I1"},
		"QUANTITY ge 1":                        {"I1", "I2"},
		"QUANTITY lt 3":                        {"I2"},
		"QUANTITY le 3":                        {"I1", "I2"},
		"QUANTITY ne 3":                        {"I2", "I3"},
		"AMOUNT eq 10.5":                       {"I1"},
		"AMOUNT gt -1":                         {"I1"},
		"AMOUNT ge -1.000":                     {"I1", "I2"},
		"AMOUNT lt 0":                          {"I2"},
		"ACTIVE eq true":                       {"I1"},
		"ACTIVE eq false":                      {"I2"},
		"not (ACTIVE eq true)":                 {"I2", "I3"},
		"DUE_ON eq 2026-01-02":                 {"I1"},
		"DUE_ON gt 2026-01-02":                 {"I2"},
		"DONE_AT lt 2026-01-02T00:00:00Z":      {"I1"},
		"DONE_AT ge 2026-01-02T01:00:00+01:00": {"I3"},
		"contains(NAME,'lph')":                 {"I1"},
		"startswith(NAME,'Be')":                {"I2"},
		"endswith(NAME,'s')":                   {"I3"},
		"contains(NOTE,'')":                    {"I2", "I3"},
		"STATUS in ('NEW','OTHER')":            {"I1", "I3"},
		"NOTE in ('', 'x')":                    {"I2", "I3"},
		// and binds tighter than or.
		"QUANTITY eq 1 or QUANTITY eq 3 and ACTIVE eq false":   {"I2"},
		"(QUANTITY eq 1 or QUANTITY eq 3) and ACTIVE eq false": {"I2"},
		"QUANTITY eq 3 or QUANTITY eq 1 and ACTIVE eq false":   {"I1", "I2"},
		"not ACTIVE eq true or NOTE eq 'x'":                    {"I2", "I3"},
		"STATUS eq 'NEW' and not (NOTE eq null)":               {"I3"},
		// null and "" stay apart: I1 has the note null, I2 "".
		"startswith(NOTE,'')":     {"I2", "I3"},
		"endswith(NOTE,'')":       {"I2", "I3"},
		"contains(NAME,NOTE)":     {"I2"},
		"startswith(NAME,NOTE)":   {"I2"},
		"endswith(NAME,NOTE)":     {"I2"},
		"not contains(NAME,NOTE)": {"I1", "I3"},
		"NOTE in ('')":            {"I2"},
		"NOTE in ('', null)":      {"I1", "I2"},
		"NOTE in (null)":          {"I1"},
		"NOTE in ('x', null)":     {"I1", "I3"},
		// null in the list of in matches null, as IS NULL does in SQL.
		"QUANTITY in (1, null)":       {"I2", "I3"},
		"not (QUANTITY in (1, null))": {"I1"},
		"QUANTITY in (null)":          {"I3"},
		"not (QUANTITY in (1, 3))":    {"I3"},
		"not (NOTE eq '')":            {"I1", "I3"},
		"tolower(NOTE) eq ''":         {"I2"},
		"toupper(NOTE) eq null":       {"I1"},
	}
	for filter, want := range cases {
		if got := matching(t, filter); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", filter, got, want)
		}
	}
}

// TestCaseMapping shows that tolower and toupper change only the letters
// A to Z and keep every other byte.
func TestCaseMapping(t *testing.T) {
	lower, upper := odata.Call{Func: "tolower"}, odata.Call{Func: "toupper"}
	cases := []struct {
		call     odata.Call
		in, want string
	}{
		{lower, "ÄBC", "Äbc"},
		{upper, "äbc", "äBC"},
		{lower, "İI", "İi"},
		{lower, "", ""},
		{upper, "", ""},
		{lower, "aZ9-ß", "az9-ß"},
		{upper, "aZ9-ß", "AZ9-ß"},
		{lower, "\xffA", "\xffa"},
		{upper, "@[`{", "@[`{"},
	}
	for _, c := range cases {
		got := c.call.Apply(c.in)
		if got != c.want || len(got) != len(c.in) {
			t.Errorf("%s(%q) = %q, want %q", c.call.Func, c.in, got, c.want)
		}
	}
}

// TestFilterCaseMappingASCII evaluates tolower and toupper in memory with
// letters beyond A to Z.
func TestFilterCaseMappingASCII(t *testing.T) {
	rows := []map[string]any{
		{"ITEM_ID": "A1", "NAME": "Äpfel"},
		{"ITEM_ID": "A2", "NAME": "äpfel"},
		{"ITEM_ID": "A3", "NAME": "Apfel"},
	}
	cases := map[string][]string{
		"tolower(NAME) eq 'Äpfel'":          {"A1"},
		"tolower(NAME) eq 'äpfel'":          {"A2"},
		"toupper(NAME) eq 'ÄPFEL'":          {"A1"},
		"toupper(NAME) eq 'äPFEL'":          {"A2"},
		"tolower(NAME) eq 'apfel'":          {"A3"},
		"toupper(NAME) eq 'APFEL'":          {"A3"},
		"tolower('ÄPFEL') eq NAME":          {"A1"},
		"toupper('äpfel') eq toupper(NAME)": {"A2"},
	}
	for filter, want := range cases {
		if got := matchingIn(t, filter, rows); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", filter, got, want)
		}
	}
}

func TestFilterErrors(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	for _, filter := range []string{
		"", "NAME", "NAME eq", "UNKNOWN eq 1", "NAME eq 'x", "NAME xx 'a'", "(NAME eq 'a'", "NAME eq 'a')",
		"contains(NAME)", "QUANTITY eq 'a'", "QUANTITY gt null", "DUE_ON eq 2026-02-30", "NAME eq 'a' and", "STATUS in ()",
		"NAME eq 'a\x00b'", "contains(NAME,'\x00')", "tolower(NAME) eq 'a\x00'", "NAME in ('a','\x00')",
		"tolower(NOTE) in ('x', null)",
		"NAME eq 'a\xffb'", "contains(NAME,'\xc3')", "NAME lt '\xc3'", "NAME\xff eq 'a'", "NAME in ('a','\xff')",
	} {
		if x, e := odata.ParseFilter(filter, items); e == nil {
			t.Errorf("%q accepted: %#v", filter, x)
		} else if e.Status != http.StatusBadRequest && e.Status != http.StatusNotImplemented {
			t.Errorf("%q: status %d", filter, e.Status)
		}
	}
}

func query(t *testing.T, raw string) (*odata.Query, *odata.Error) {
	t.Helper()
	values, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	return odata.ParseQuery(values, itemsModel(t).Set("Items").Type)
}

func TestParseQuery(t *testing.T) {
	q, e := query(t, "$top=5&$skip=2&$count=true&$orderby=NAME desc,ITEM_ID&$select=NAME,NOTE&tenant=X&lang=de")
	if e != nil {
		t.Fatal(e)
	}
	if q.Top != 5 || q.Skip != 2 || !q.Count || q.Filter != nil {
		t.Errorf("query %+v", q)
	}
	if len(q.OrderBy) != 2 || q.OrderBy[0].P.Name != "NAME" || !q.OrderBy[0].Desc || q.OrderBy[1].P.Name != "ITEM_ID" || q.OrderBy[1].Desc {
		t.Errorf("orderby %+v", q.OrderBy)
	}
	if got := odata.SelectText(q.Select); got != "NAME,NOTE" {
		t.Errorf("select %s", got)
	}

	q, e = query(t, "")
	if e != nil || q.Top != -1 || q.Skip != 0 || q.Select != nil || q.Count {
		t.Errorf("defaults %+v %v", q, e)
	}

	for raw, status := range map[string]int{
		"$top=-1":                    http.StatusBadRequest,
		"$top=x":                     http.StatusBadRequest,
		"$skip=-1":                   http.StatusBadRequest,
		"$skip=99999999999999999999": http.StatusBadRequest,
		"$count=yes":                 http.StatusBadRequest,
		"$select=UNKNOWN":            http.StatusBadRequest,
		"$orderby=UNKNOWN":           http.StatusBadRequest,
		"$orderby=NAME up":           http.StatusBadRequest,
		"$top=1&$top=2":              http.StatusBadRequest,
		"$filter=NAME eq 'a'&$filter=NAME eq 'b'": http.StatusBadRequest,
		"$unknown=1":      http.StatusBadRequest,
		"$search=x":       http.StatusNotImplemented,
		"$apply=x":        http.StatusNotImplemented,
		"$expand=Unknown": http.StatusBadRequest,
		// A present option with the empty value is not the option left
		// out.
		"$filter=":    http.StatusBadRequest,
		"$orderby=":   http.StatusBadRequest,
		"$select=":    http.StatusBadRequest,
		"$expand=":    http.StatusBadRequest,
		"$top=":       http.StatusBadRequest,
		"$skip=":      http.StatusBadRequest,
		"$skiptoken=": http.StatusBadRequest,
		"$count=":     http.StatusBadRequest,
		"$format=":    http.StatusBadRequest,
	} {
		if q, e := query(t, raw); e == nil || e.Status != status {
			t.Errorf("%s: %+v %v, want status %d", raw, q, e, status)
		}
	}
}

func TestParsePath(t *testing.T) {
	m := itemsModel(t)
	p, e := odata.ParsePath(m, "Items('a''b')")
	if e != nil {
		t.Fatal(e)
	}
	if !p.Single() || p.Type().Name != m.Set("Items").Type.Name || len(p.Key) != 1 || p.Key[0].P.Name != "ITEM_ID" {
		t.Errorf("path %+v", p)
	}
	if got := odata.KeyText(p.Type(), map[string]any{"ITEM_ID": "a'b"}); got != "('a''b')" {
		t.Errorf("key text %s", got)
	}

	p, e = odata.ParsePath(m, "Items('I1')/Parts")
	if e != nil || p.Nav == nil || p.Single() || p.Type().Name != m.Set("Parts").Type.Name {
		t.Errorf("navigation %+v %v", p, e)
	}
	p, e = odata.ParsePath(m, "Items/$count")
	if e != nil || !p.Count || p.Single() {
		t.Errorf("count %+v %v", p, e)
	}
	p, e = odata.ParsePath(m, "Items(ITEM_ID='I1')")
	if e != nil || !p.Single() {
		t.Errorf("named key %+v %v", p, e)
	}
	p, e = odata.ParsePath(m, "Items('')")
	if e != nil || !p.Single() {
		t.Errorf("empty key %+v %v", p, e)
	}

	for _, f := range []string{"NAME eq ''", "NAME eq null", "NAME ne ''"} {
		if _, e := odata.ParseFilter(f, m.Set("Items").Type); e != nil {
			t.Errorf("%q: %v", f, e)
		}
	}

	cm := companyModel(t)
	p, e = odata.ParsePath(cm, "ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',VALID_FROM=2026-01-01)")
	if e != nil || len(p.Key) != 3 {
		t.Fatalf("composite key %+v %v", p, e)
	}
	row := map[string]any{}
	for _, k := range p.Key {
		row[k.P.Field.Name] = odata.GoValue(k.P.Domain, k.Value.Text)
	}
	if got := odata.KeyText(p.Type(), row); !strings.HasPrefix(got, "(") || !strings.Contains(got, "FROM_CURRENCY='EUR'") ||
		!strings.Contains(got, "VALID_FROM=2026-01-01") {
		t.Errorf("composite key text %s", got)
	}

	for path, status := range map[string]int{
		"Unknown":                  http.StatusNotFound,
		"Items('I1')/Unknown":      http.StatusNotFound,
		"Items(1)":                 http.StatusBadRequest,
		"Items('a'":                http.StatusBadRequest,
		"Items('a')('b')":          http.StatusBadRequest,
		"ExchangeRates('EUR')":     http.StatusBadRequest,
		"Items(UNKNOWN='I1')":      http.StatusBadRequest,
		"Parts(not-a-uuid)":        http.StatusBadRequest,
		"Items('a%00b')":           http.StatusBadRequest,
		"Items(ITEM_ID='a%00')":    http.StatusBadRequest,
		"Items('I1')/Parts('%00')": http.StatusBadRequest,
		"Items('a%FFb')":           http.StatusBadRequest,
		"Items(ITEM_ID='%C3')":     http.StatusBadRequest,
		"Items('I1')/Parts('%FF')": http.StatusBadRequest,
		"It%FFems":                 http.StatusBadRequest,
	} {
		set := m
		if strings.HasPrefix(path, "ExchangeRates") {
			set = cm
		}
		if p, e := odata.ParsePath(set, path); e == nil || e.Status != status {
			t.Errorf("%s: %+v %v, want %d", path, p, e, status)
		}
	}
}

// TestInvalidUTF8 rejects paths and filters that are not valid UTF-8 with
// 400, while valid non-ASCII text is accepted unchanged.
func TestInvalidUTF8(t *testing.T) {
	m := itemsModel(t)
	p, e := odata.ParsePath(m, "Items('%C3%84')")
	if e != nil || len(p.Key) != 1 || p.Key[0].Value.Text != "Ä" {
		t.Errorf("Items('Ä'): %+v %v", p, e)
	}
	if _, e := odata.ParseFilter("NAME eq 'Ä'", m.Set("Items").Type); e != nil {
		t.Errorf("NAME eq 'Ä': %v", e)
	}
	_, e = odata.ParseFilter("NAME eq 'a\xffb'", m.Set("Items").Type)
	if e == nil || e.Status != http.StatusBadRequest || !strings.Contains(e.Error(), "not valid UTF-8 text at position 11") {
		t.Errorf("position: %v", e)
	}
}

// TestQueryInvalidUTF8 rejects system query options that are not valid
// UTF-8 with 400 and leaves custom options alone.
func TestQueryInvalidUTF8(t *testing.T) {
	for _, raw := range []string{
		"$filter=NAME%20eq%20%27%FF%27", "$orderby=NAME%FF", "$select=NAME,%FF", "$expand=Parts%FF",
		"$skiptoken=%FF", "$search=%FF", "$format=%FF", "$fil%FFter=1",
	} {
		if _, e := query(t, raw); e == nil || e.Status != http.StatusBadRequest {
			t.Errorf("%s: %v", raw, e)
		} else if strings.Contains(e.Error(), "\xff") {
			t.Errorf("%s echoes the bytes: %q", raw, e.Error())
		}
	}
	if _, e := query(t, "tenant=%FF&$filter=NAME%20eq%20%27%C3%84%27"); e != nil {
		t.Errorf("custom option: %v", e)
	}
}

// TestDecodeEntityInvalidUTF8 rejects bodies that encoding/json would
// change by replacing bytes with U+FFFD.
func TestDecodeEntityInvalidUTF8(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	for _, body := range []string{
		"{\"ITEM_ID\":\"I1\",\"NAME\":\"a\xffb\"}",
		`{"ITEM_ID":"I1","NAME":"\ud800"}`,
		`{"ITEM_ID":"I1","NAME":"x\udc00"}`,
		`{"ITEM_ID":"I1","\ud800":1}`,
		`{"ITEM_ID":"I1","Parts":[{"NAME":"\ud800"}]}`,
	} {
		if _, e := odata.DecodeEntity(items, []byte(body), odata.ChangeCreate); e == nil || e.Status != http.StatusBadRequest {
			t.Errorf("%q: %v", body, e)
		}
		if _, _, e := odata.DecodeObject([]byte(body)); e == nil || e.Status != http.StatusBadRequest {
			t.Errorf("DecodeObject %q: %v", body, e)
		}
	}
	b, e := odata.DecodeEntity(items, []byte(`{"ITEM_ID":"\u00c41","NAME":"\ud83d\ude00","NOTE":"","AMOUNT":null}`), odata.ChangeCreate)
	if e != nil {
		t.Fatal(e)
	}
	if b.Fields["ITEM_ID"] != "Ä1" || b.Fields["NAME"] != "\U0001F600" || b.Fields["NOTE"] != "" || b.Fields["AMOUNT"] != nil {
		t.Errorf("fields %#v", b.Fields)
	}
	str := &model.Domain{Type: model.String}
	for _, raw := range []string{"\"\xff\"", `"\ud800"`} {
		if v, err := odata.DecodeValue(str, []byte(raw)); err == nil {
			t.Errorf("DecodeValue %q: %#v", raw, v)
		}
	}
	if v, err := odata.DecodeValue(str, []byte(`"Ä"`)); err != nil || v != "Ä" {
		t.Errorf("DecodeValue Ä: %#v %v", v, err)
	}
}

// TestMatchesDecimalsByValue compares two DEC properties of different
// scales with each other in memory, as SQL does for entity sets of tables.
func TestMatchesDecimalsByValue(t *testing.T) {
	price := &odata.Property{Name: "PRICE", Field: &model.Field{Name: "PRICE"}, Domain: &model.Domain{Type: model.Dec, Length: 18, Decimals: 2}, Nullable: true}
	rate := &odata.Property{Name: "RATE", Field: &model.Field{Name: "RATE"}, Domain: &model.Domain{Type: model.Dec, Length: 18, Decimals: 3}, Nullable: true}
	rows := []map[string]any{
		{"ID": "M1", "PRICE": "2.00", "RATE": "2.000"},
		{"ID": "M2", "PRICE": "5.00", "RATE": "4.999"},
		{"ID": "M3", "PRICE": nil, "RATE": "999999999999999.999"},
		{"ID": "M4", "PRICE": "-2.99", "RATE": "-2.990"},
		{"ID": "M5", "PRICE": nil, "RATE": nil},
	}
	for op, want := range map[string]string{"eq": "M1,M4,M5", "ne": "M2,M3", "lt": "", "gt": "M2", "le": "M1,M4", "ge": "M1,M2,M4"} {
		x := odata.Compare{Op: op, L: odata.PropertyRef{P: price}, R: odata.PropertyRef{P: rate}}
		var got []string
		for _, r := range rows {
			ok, e := odata.Matches(x, r)
			if e != nil {
				t.Fatalf("%s: %v", op, e)
			}
			if ok {
				got = append(got, r["ID"].(string))
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("PRICE %s RATE: %v, want %s", op, got, want)
		}
	}
}

// validPathText reports whether s holds only characters allowed unescaped
// in a URL path and valid percent escapes.
func validPathText(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '%':
			if i+2 >= len(s) || !isUpperHex(s[i+1]) || !isUpperHex(s[i+2]) {
				return false
			}
			i += 2
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case strings.IndexByte("-._~!$&'()*+,;=:@/", c) >= 0:
		default:
			return false
		}
	}
	return true
}

func isUpperHex(c byte) bool { return '0' <= c && c <= '9' || 'A' <= c && c <= 'F' }

// TestKeyTextEscapes writes key predicates percent-encoded for URL paths
// and parses them back to the same key values.
func TestKeyTextEscapes(t *testing.T) {
	check := func(m *odata.Model, set string, row map[string]any, want string) {
		t.Helper()
		typ := m.Set(set).Type
		text := odata.KeyText(typ, row)
		if want != "" && text != want {
			t.Errorf("%v: key text %s, want %s", row, text, want)
		}
		if !validPathText(text) {
			t.Errorf("%v: key text %s holds characters not allowed in a path", row, text)
		}
		u, err := url.Parse("http://h/svc/" + set + text)
		if err != nil || u.EscapedPath() != "/svc/"+set+text {
			t.Errorf("%v: key text %s does not survive url.Parse: %v", row, text, err)
		}
		p, e := odata.ParsePath(m, set+text)
		if e != nil {
			t.Errorf("%v: parsing %s: %v", row, text, e)
			return
		}
		if len(p.Key) != len(typ.Key) {
			t.Errorf("%v: parsed key %+v", row, p.Key)
		}
		for _, k := range p.Key {
			got := odata.GoValue(k.P.Domain, k.Value.Text)
			want := row[k.P.Field.Name]
			if tm, ok := want.(time.Time); ok {
				if g, ok := got.(time.Time); !ok || !g.Equal(tm) {
					t.Errorf("%s: %s parsed as %v, want %v", text, k.P.Name, got, want)
				}
				continue
			}
			if k.Value.Text != want {
				t.Errorf("%s: %s parsed as %q, want %q", text, k.P.Name, k.Value.Text, want)
			}
		}
	}
	m := itemsModel(t)
	for key, want := range map[string]string{
		"I5":     "('I5')",
		"50%":    "('50%25')",
		"A#1":    "('A%231')",
		"A?B":    "('A%3FB')",
		"A B":    "('A%20B')",
		"x/y":    "('x%2Fy')",
		"O'Neil": "('O''Neil')",
		"Müller": "('M%C3%BCller')",
		"a&b=c":  "('a%26b%3Dc')",
		"(x)":    "('%28x%29')",
		"a,b":    "('a%2Cb')",
		"a''b":   "('a''''b')",
	} {
		check(m, "Items", map[string]any{"ITEM_ID": key}, want)
	}

	cm := companyModel(t)
	check(cm, "ExchangeRates", map[string]any{
		"FROM_CURRENCY": "x/y'z",
		"TO_CURRENCY":   "a,b",
		"VALID_FROM":    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}, "")
	text := odata.KeyText(cm.Set("ExchangeRates").Type, map[string]any{
		"FROM_CURRENCY": "x/y'z",
		"TO_CURRENCY":   "a,b",
		"VALID_FROM":    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	for _, part := range []string{"FROM_CURRENCY='x%2Fy''z'", "TO_CURRENCY='a%2Cb'", "VALID_FROM=2026-01-01"} {
		if !strings.Contains(text, part) {
			t.Errorf("compound key text %s lacks %s", text, part)
		}
	}

	// Other key types keep their text.
	for _, c := range []struct {
		typ  model.BaseType
		v    any
		want string
	}{
		{model.Timestamp, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "(2026-01-02T03:04:05.000000Z)"},
		{model.Int4, int64(42), "(42)"},
	} {
		et := &odata.EntityType{Key: []*odata.Property{{Name: "K", Field: &model.Field{Name: "K"}, Domain: &model.Domain{Type: c.typ}}}}
		if got := odata.KeyText(et, map[string]any{"K": c.v}); got != c.want {
			t.Errorf("%s key text %s, want %s", c.typ, got, c.want)
		}
	}
}
