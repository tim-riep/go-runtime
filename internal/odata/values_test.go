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
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/odata"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/validate"
	"github.com/tim-riep/go-runtime/model"
)

func TestDecodeEntity(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	b, e := odata.DecodeEntity(items, []byte(`{"ITEM_ID":"I1","NAME":"","NOTE":null,"AMOUNT":"12.5","QUANTITY":"9007199254740993",
		"ACTIVE":false,"DUE_ON":"2026-01-02","DONE_AT":"2026-01-02T01:00:00+01:00","@odata.etag":"ignored"}`), odata.ChangeCreate)
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]any{"ITEM_ID": "I1", "NAME": "", "NOTE": nil, "AMOUNT": "12.50", "QUANTITY": int64(9007199254740993),
		"ACTIVE": false, "DUE_ON": time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	for k, v := range want {
		got, ok := b.Fields[k]
		if !ok {
			t.Errorf("%s missing", k)
			continue
		}
		if tv, isTime := v.(time.Time); isTime {
			if gt, _ := got.(time.Time); !gt.Equal(tv) {
				t.Errorf("%s = %v, want %v", k, got, v)
			}
			continue
		}
		if got != v {
			t.Errorf("%s = %#v, want %#v", k, got, v)
		}
	}
	if gt, _ := b.Fields["DONE_AT"].(time.Time); !gt.Equal(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("DONE_AT = %v", b.Fields["DONE_AT"])
	}
	if !slices.Equal(b.Order, []string{"ITEM_ID", "NAME", "NOTE", "AMOUNT", "QUANTITY", "ACTIVE", "DUE_ON", "DONE_AT"}) {
		t.Errorf("order %v", b.Order)
	}

	for body, code := range map[string]string{
		`{"UNKNOWN":1}`:                     odata.CodeUnknownProperty,
		`{"QUANTITY":1.5}`:                  odata.CodeInvalidValue,
		`{"QUANTITY":"x"}`:                  odata.CodeInvalidValue,
		`{"AMOUNT":1e3}`:                    odata.CodeInvalidValue,
		`{"AMOUNT":"1.234"}`:                odata.CodeInvalidValue,
		`{"NAME":5}`:                        odata.CodeInvalidValue,
		`{"ACTIVE":"true"}`:                 odata.CodeInvalidValue,
		`{"DUE_ON":"2026-02-30"}`:           odata.CodeInvalidValue,
		`{"REGION":null}`:                   odata.CodeInvalidValue,
		`{"STATUS":"NEW"}`:                  odata.CodeReadOnlyProperty,
		`{"NAME":"a","NAME":"b"}`:           odata.CodeInvalidRequest,
		`[1]`:                               odata.CodeInvalidRequest,
		`{"Parts@odata.bind":["Parts(1)"]}`: odata.CodeNotImplemented,
	} {
		_, e := odata.DecodeEntity(items, []byte(body), odata.ChangeCreate)
		if e == nil || e.Code != code {
			t.Errorf("%s: %v, want %s", body, e, code)
		}
	}
	// Keys and fields set only on create are read-only in updates.
	for _, body := range []string{`{"ITEM_ID":"I2"}`, `{"REGION":"N"}`} {
		if _, e := odata.DecodeEntity(items, []byte(body), odata.ChangePatch); e == nil || e.Code != odata.CodeReadOnlyProperty || e.Status != http.StatusBadRequest {
			t.Errorf("patch %s: %v", body, e)
		}
	}
}

func TestDecodeDeepInsert(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	b, e := odata.DecodeEntity(items, []byte(`{"ITEM_ID":"I1","NAME":"a","Parts":[{"NAME":"p1"},{"NAME":null}]}`), odata.ChangeCreate)
	if e != nil {
		t.Fatal(e)
	}
	if len(b.Children) != 1 || len(b.Children[0].Entities) != 2 {
		t.Fatalf("children %+v", b.Children)
	}
	if v, ok := b.Children[0].Entities[1].Fields["NAME"]; !ok || v != nil {
		t.Errorf("null in a child: %#v %v", v, ok)
	}
	if _, e := odata.DecodeEntity(items, []byte(`{"Parts":[{"ITEM_ID":"I9"}]}`), odata.ChangeCreate); e == nil || e.Code != odata.CodeReadOnlyProperty {
		t.Errorf("reference to the parent in a child: %v", e)
	}
	if _, e := odata.DecodeEntity(items, []byte(`{"Parts":[]}`), odata.ChangePatch); e == nil {
		t.Error("deep update accepted")
	}
}

func TestJSONValue(t *testing.T) {
	int8 := &model.Domain{Type: model.Int8}
	dec := &model.Domain{Type: model.Dec, Length: 5, Decimals: 2}
	date := &model.Domain{Type: model.Date}
	ts := &model.Domain{Type: model.Timestamp}
	char := &model.Domain{Type: model.Char, Length: 5}
	blob := &model.Domain{Type: model.Blob}
	plain, ieee := odata.Format{}, odata.Format{IEEE754: true}
	moment := time.Date(2026, 1, 2, 3, 4, 5, 120000000, time.FixedZone("X", 3600))
	cases := []struct {
		f    odata.Format
		d    *model.Domain
		v    any
		want string
	}{
		{plain, int8, int64(9007199254740993), `9007199254740993`},
		{ieee, int8, int64(9007199254740993), `"9007199254740993"`},
		{plain, dec, "1.50", `1.50`},
		{ieee, dec, "1.50", `"1.50"`},
		{plain, date, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), `"2026-01-02"`},
		{plain, ts, moment, `"2026-01-02T02:04:05.12Z"`},
		{plain, char, "", `""`},
		{plain, char, nil, `null`},
		{plain, blob, []byte{0xfb, 0xff}, `"-_8="`},
		{plain, &model.Domain{Type: model.Bool}, true, `true`},
	}
	for _, c := range cases {
		b, err := json.Marshal(c.f.JSONValue(c.d, c.v))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%s %#v (IEEE754 %v): %s, want %s", c.d.TypeString(), c.v, c.f.IEEE754, b, c.want)
		}
	}
	if ct := (odata.Format{IEEE754: true, NoMetadata: true}).ContentType(); ct != "application/json;odata.metadata=none;IEEE754Compatible=true" {
		t.Errorf("content type %s", ct)
	}
}

func TestETagAndGoValue(t *testing.T) {
	int8 := &model.Domain{Type: model.Int8}
	ts := &model.Domain{Type: model.Timestamp}
	if got := odata.ETag(int8, nil); got != "" {
		t.Errorf("null ETag value gives %q", got)
	}
	a, b := odata.ETag(int8, int64(1)), odata.ETag(int8, int64(2))
	if a == "" || a == b || !strings.HasPrefix(a, `W/"`) {
		t.Errorf("ETags %q %q", a, b)
	}
	x := odata.ETag(ts, time.Date(2026, 1, 2, 3, 0, 0, 0, time.FixedZone("X", 3600)))
	y := odata.ETag(ts, time.Date(2026, 1, 2, 2, 0, 0, 0, time.UTC))
	if x != y {
		t.Errorf("the same moment in two zones: %q %q", x, y)
	}

	for _, c := range []struct {
		d    *model.Domain
		text string
		want any
	}{
		{int8, "-5", int64(-5)},
		{&model.Domain{Type: model.Bool}, "true", true},
		{&model.Domain{Type: model.Bool}, "false", false},
		{&model.Domain{Type: model.Char, Length: 3}, "", ""},
		{&model.Domain{Type: model.Dec, Length: 5, Decimals: 2}, "1.50", "1.50"},
		{&model.Domain{Type: model.Date}, "2026-01-02", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		{ts, "2026-01-02T03:04:05.000006Z", time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)},
	} {
		got := odata.GoValue(c.d, c.text)
		if tv, ok := c.want.(time.Time); ok {
			if gt, _ := got.(time.Time); !gt.Equal(tv) {
				t.Errorf("%s %q: %v", c.d.TypeString(), c.text, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s %q: %#v, want %#v", c.d.TypeString(), c.text, got, c.want)
		}
	}
	if odata.CanonicalText(time.Date(2026, 1, 2, 3, 0, 0, 0, time.FixedZone("X", 3600))) != "2026-01-02T02:00:00Z" ||
		odata.CanonicalText([]byte{1}) != "AQ==" || odata.CanonicalText(nil) == odata.CanonicalText("") {
		t.Error("CanonicalText")
	}
}

func TestSortRows(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	rows := []map[string]any{
		{"ITEM_ID": "I3", "QUANTITY": int64(2), "AMOUNT": "10.00"},
		{"ITEM_ID": "I1", "QUANTITY": nil, "AMOUNT": "9.50"},
		{"ITEM_ID": "I2", "QUANTITY": int64(2), "AMOUNT": nil},
		{"ITEM_ID": "I0", "QUANTITY": int64(10), "AMOUNT": "-1.00"},
	}
	ids := func() []string {
		var out []string
		for _, r := range rows {
			out = append(out, r["ITEM_ID"].(string))
		}
		return out
	}
	q := items.Property("QUANTITY")
	odata.SortRows(rows, []odata.Order{{P: q}}, items.Key)
	if got := ids(); !slices.Equal(got, []string{"I2", "I3", "I0", "I1"}) {
		t.Errorf("ascending, null last, key breaks ties: %v", got)
	}
	odata.SortRows(rows, []odata.Order{{P: q, Desc: true}}, items.Key)
	if got := ids(); !slices.Equal(got, []string{"I1", "I0", "I2", "I3"}) {
		t.Errorf("descending, null first: %v", got)
	}
	odata.SortRows(rows, []odata.Order{{P: items.Property("AMOUNT")}}, items.Key)
	if got := ids(); !slices.Equal(got, []string{"I0", "I1", "I3", "I2"}) {
		t.Errorf("decimals compare as numbers: %v", got)
	}
	odata.SortRows(rows, nil, items.Key)
	if got := ids(); !slices.Equal(got, []string{"I0", "I1", "I2", "I3"}) {
		t.Errorf("by key: %v", got)
	}
}

// itemsMetadata returns the metadata of the service /TRODATA/ITEMS.
func itemsMetadata(t *testing.T) *odata.Metadata {
	t.Helper()
	dir := filepath.Join(testutil.ModuleRoot(t), "testdata", "odata", "TRODATA")
	s := testutil.AddPackages(t, testutil.KernelSchema(t), testutil.Example(t, "TRBASE"), testutil.LoadDir(t, dir))
	if err := validate.Schema(s, validate.Options{}); err != nil {
		t.Fatal(err)
	}
	m, problems := odata.Build(s, nil, s.Services["/TRODATA/ITEMS"])
	if len(problems) > 0 {
		t.Fatal(odata.Problems(problems))
	}
	return odata.BuildMetadata(s, m, "en")
}

// TestMetadataKeepsEmptyDescriptions checks that a description that is the
// empty string reaches $metadata as "", while a null description leaves the
// annotation out or falls back to the long label.
func TestMetadataKeepsEmptyDescriptions(t *testing.T) {
	dir := filepath.Join(testutil.ModuleRoot(t), "testdata", "odata", "TRODATA")
	s := testutil.AddPackages(t, testutil.KernelSchema(t), testutil.Example(t, "TRBASE"), testutil.LoadDir(t, dir))
	s.Tables["/TRODATA/REGIONS"].Description = model.Some("")
	items := s.Tables["/TRODATA/ITEMS"]
	for i := range items.Fields {
		switch items.Fields[i].Name {
		case "NOTE":
			items.Fields[i].Description = model.Some("")
		case "PRIORITY":
			items.Fields[i].Description = model.None[string]()
		}
	}
	name := s.DataElements["/TRODATA/NAME"]
	texts := name.Texts["en"]
	texts.Description = model.Some("")
	name.Texts["en"] = texts
	region := s.DataElements["/TRODATA/REGION"]
	texts = region.Texts["en"]
	texts.Description = model.None[string]()
	region.Texts["en"] = texts
	if err := validate.Schema(s, validate.Options{}); err != nil {
		t.Fatal(err)
	}
	m, problems := odata.Build(s, nil, s.Services["/TRODATA/ITEMS"])
	if len(problems) > 0 {
		t.Fatal(odata.Problems(problems))
	}
	md := odata.BuildMetadata(s, m, "en")
	typeOf := func(table string) string {
		for _, et := range md.EntityTypes {
			if et.TechnicalName == table {
				return md.Qualified(et.Name)
			}
		}
		t.Fatalf("no entity type of %s", table)
		return ""
	}
	propertyOf := func(table, field string) string {
		for _, et := range md.EntityTypes {
			if et.TechnicalName != table {
				continue
			}
			for _, p := range et.Properties {
				if p.TechnicalName == model.Some(field) {
					return md.Qualified(et.Name) + "/" + p.Name
				}
			}
		}
		t.Fatalf("no property of %s-%s", table, field)
		return ""
	}
	annotation := func(target, term string) (odata.Value, bool) {
		for _, a := range md.Annotations {
			if a.Target == target && a.Term == term && !a.Qualifier.Valid() {
				return a.Value, true
			}
		}
		return odata.Value{}, false
	}
	for _, c := range []struct {
		target, term string
		want         model.Optional[string]
	}{
		{typeOf("/TRODATA/REGIONS"), "Core.Description", model.Some("")},
		{propertyOf("/TRODATA/ITEMS", "NOTE"), "Core.Description", model.Some("")},
		{propertyOf("/TRODATA/ITEMS", "PRIORITY"), "Core.Description", model.None[string]()},
		{propertyOf("/TRODATA/ITEMS", "NAME"), "Core.LongDescription", model.Some("")},
		{propertyOf("/TRODATA/ITEMS", "REGION"), "Core.LongDescription", model.Some(region.Texts["en"].Long)},
	} {
		v, ok := annotation(c.target, c.term)
		want, wantOK := c.want.Get()
		switch {
		case ok != wantOK:
			t.Errorf("%s %s: present %v, want %v", c.target, c.term, ok, wantOK)
		case ok && (v.Kind != odata.KindString || v.Text != want):
			t.Errorf("%s %s = %+v, want the string %q", c.target, c.term, v, want)
		}
	}
}

func TestMetadataDocuments(t *testing.T) {
	md := itemsMetadata(t)
	md.Annotations = append(md.Annotations, odata.Annotation{Target: md.Qualified(md.EntityTypes[0].Name) + "/" + md.EntityTypes[0].Properties[0].Name, Term: "Common.Label",
		Value: odata.String(`<"a" & 'b'>`)})
	xml := string(md.XML())
	if !strings.Contains(xml, `&lt;&#34;a&#34; &amp; &#39;b&#39;&gt;`) && !strings.Contains(xml, `&lt;&quot;a&quot; &amp; &apos;b&apos;&gt;`) {
		t.Errorf("label not escaped in XML:\n%s", xml)
	}
	var doc map[string]any
	if err := json.Unmarshal(md.JSON(), &doc); err != nil {
		t.Fatalf("metadata JSON: %v", err)
	}
	if doc["$Version"] != "4.01" && doc["$Version"] != "4.0" {
		t.Errorf("version %v", doc["$Version"])
	}
	if !holds(doc, `<"a" & 'b'>`) {
		t.Errorf("label not in the JSON:\n%s", md.JSON())
	}
}

// holds reports whether a decoded JSON document has the string somewhere.
func holds(v any, s string) bool {
	switch x := v.(type) {
	case string:
		return x == s
	case []any:
		return slices.ContainsFunc(x, func(y any) bool { return holds(y, s) })
	case map[string]any:
		for _, y := range x {
			if holds(y, s) {
				return true
			}
		}
	}
	return false
}

func TestCheckExtension(t *testing.T) {
	decode := func(md *odata.Metadata) *odata.Metadata {
		t.Helper()
		out, err := odata.DecodeMetadata(md.Encode())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// The kernel compares what the extension returns with the metadata
	// after the same encoding.
	before := decode(itemsMetadata(t))
	same := decode(before)
	if err := odata.CheckExtension(before, same, "TREXT"); err != nil {
		t.Errorf("unchanged metadata rejected: %v", err)
	}

	added := decode(before)
	typ := before.Qualified(before.EntityTypes[0].Name)
	prop := typ + "/" + before.EntityTypes[0].Properties[0].Name
	added.Annotations = append(added.Annotations, odata.Annotation{Target: prop, Term: "Core.LongDescription", Value: odata.String("Name")})
	// A new vocabulary needs a reference.
	added.References = append(added.References, odata.Reference{URI: "https://example.org/Common.xml", Namespace: "com.example.Common", Alias: model.Some("Common")})
	added.Annotations = append(added.Annotations, odata.Annotation{Target: prop, Term: "Common.Label", Value: odata.String("Name")})
	if err := odata.CheckExtension(before, added, "TREXT"); err != nil {
		t.Errorf("new label rejected: %v", err)
	} else if a := added.Annotations[len(added.Annotations)-1]; a.Origin != model.Some("TREXT") {
		t.Errorf("origin of the new annotation %v", a.Origin)
	}

	for name, change := range map[string]func(md *odata.Metadata){
		"structure": func(md *odata.Metadata) { md.EntitySets = md.EntitySets[1:] },
		"reference": func(md *odata.Metadata) { md.References = md.References[1:] },
		"protected": func(md *odata.Metadata) {
			md.Annotations = append(md.Annotations, odata.Annotation{Target: prop, Term: "Core.Computed", Value: odata.Bool(true)})
		},
		"no target": func(md *odata.Metadata) {
			md.Annotations = append(md.Annotations, odata.Annotation{Target: md.Qualified("NOPE"), Term: "Common.Label", Value: odata.String("x")})
		},
		"unknown term": func(md *odata.Metadata) {
			md.Annotations = append(md.Annotations, odata.Annotation{Target: typ, Term: "Nope.Label", Value: odata.String("x")})
		},
	} {
		after := decode(before)
		change(after)
		if err := odata.CheckExtension(before, after, "TREXT"); err == nil {
			t.Errorf("%s: change accepted", name)
		}
	}
}
