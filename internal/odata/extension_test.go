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
	"slices"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/odata"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/structure"
)

// rewrite decodes encoded metadata into plain JSON values, lets change
// edit them and encodes them again, as an implementation of an extension
// would return them.
func rewrite(t *testing.T, raw json.RawMessage, change func(md map[string]any)) json.RawMessage {
	t.Helper()
	var md map[string]any
	if err := json.Unmarshal(raw, &md); err != nil {
		t.Fatal(err)
	}
	change(md)
	out, err := json.Marshal(md)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// member returns a member of a structure of a list of the metadata, such
// as the first annotation.
func member(md map[string]any, list string, i int) map[string]any {
	return md[list].([]any)[i].(map[string]any)
}

// navigation returns the navigation of an entity type by name.
func navigation(md *odata.Metadata, typ, name string) *odata.MetaNavigation {
	for i := range md.EntityTypes {
		if md.EntityTypes[i].Name != typ {
			continue
		}
		for j := range md.EntityTypes[i].Navigations {
			if md.EntityTypes[i].Navigations[j].Name == name {
				return &md.EntityTypes[i].Navigations[j]
			}
		}
	}
	return nil
}

// action returns an action by name.
func action(md *odata.Metadata, name string) *odata.MetaAction {
	for i := range md.Actions {
		if md.Actions[i].Name == name {
			return &md.Actions[i]
		}
	}
	return nil
}

func TestMetadataKeepsNullAndEmptyString(t *testing.T) {
	md := itemsMetadata(t)
	target := md.Container()
	md.Annotations = append(md.Annotations,
		odata.Annotation{Target: target, Term: "Core.LongDescription", Value: odata.String("")},
		odata.Annotation{Target: target, Term: "Core.LongDescription", Qualifier: model.Some("Q"), Value: odata.Value{Kind: odata.KindNull}})
	md.References = append(md.References, odata.Reference{URI: "https://example.org/Common.xml", Namespace: "com.example.Common"})
	raw := md.Encode()
	for _, want := range []string{`"QUALIFIER":null`, `"QUALIFIER":"Q"`, `"TEXT":""`, `"TEXT":null`, `"ALIAS":null`, `"PARTNER":null`,
		`"TECHNICAL_NAME":null`, `"BOUND_TO":null`, `"ENTITY_SET_PATH":null`, `"ENTITY_SET":null`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the encoded metadata have no %s", want)
		}
	}
	back, err := odata.DecodeMetadata(raw)
	if err != nil {
		t.Fatal(err)
	}
	n := len(back.Annotations)
	if a := back.Annotations[n-2]; a.Qualifier.Valid() || a.Value.Kind != odata.KindString || a.Value.Text != "" {
		t.Errorf("annotation without qualifier with the empty string: %+v", a)
	}
	if a := back.Annotations[n-1]; a.Qualifier != model.Some("Q") || a.Value.Kind != odata.KindNull {
		t.Errorf("annotation with qualifier and null: %+v", a)
	}
	if r := back.References[len(back.References)-1]; r.Alias.Valid() {
		t.Errorf("reference without alias: %+v", r)
	}
	if n := navigation(back, "TRODATA_ITEMS", "Regions"); n == nil || n.Partner.Valid() {
		t.Errorf("navigation without partner: %+v", n)
	}
	if n := navigation(back, "TRODATA_ITEMS", "Parts"); n == nil || n.Partner != model.Some("Items") {
		t.Errorf("navigation with partner: %+v", n)
	}
	if a := action(back, "STATS"); a == nil || a.BoundTo.Valid() || a.EntitySetPath.Valid() || !a.ReturnType.Valid() {
		t.Errorf("unbound action: %+v", a)
	}
	if a := action(back, "CLOSE"); a == nil || !a.BoundTo.Valid() || a.EntitySetPath != model.Some("_it") || a.Parameters[0].TechnicalName.Valid() ||
		a.Parameters[1].TechnicalName != model.Some("TEXT") {
		t.Errorf("bound action: %+v", a)
	}

	// A missing qualifier and null are None, "" is the empty string.
	for name, c := range map[string]struct {
		change func(a map[string]any)
		want   model.Optional[string]
	}{
		"missing": {func(a map[string]any) { delete(a, "QUALIFIER") }, model.None[string]()},
		"null":    {func(a map[string]any) { a["QUALIFIER"] = nil }, model.None[string]()},
		"empty":   {func(a map[string]any) { a["QUALIFIER"] = "" }, model.Some("")},
		"name":    {func(a map[string]any) { a["QUALIFIER"] = "X" }, model.Some("X")},
	} {
		got, err := odata.DecodeMetadata(rewrite(t, raw, func(md map[string]any) { c.change(member(md, "ANNOTATIONS", 0)) }))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if q := got.Annotations[0].Qualifier; q != c.want {
			t.Errorf("%s: qualifier %v, want %v", name, q, c.want)
		}
	}
}

func TestDecodeMetadataRejectsNullInRequiredMembers(t *testing.T) {
	raw := itemsMetadata(t).Encode()
	for name, c := range map[string]struct {
		change func(md map[string]any)
		member string
	}{
		"TARGET":    {func(md map[string]any) { member(md, "ANNOTATIONS", 0)["TARGET"] = nil }, "TARGET"},
		"TERM":      {func(md map[string]any) { member(md, "ANNOTATIONS", 0)["TERM"] = nil }, "TERM"},
		"VALUE":     {func(md map[string]any) { member(md, "ANNOTATIONS", 0)["VALUE"] = nil }, "VALUE"},
		"NAME":      {func(md map[string]any) { member(md, "ENTITY_SETS", 0)["NAME"] = nil }, "NAME"},
		"URI":       {func(md map[string]any) { member(md, "REFERENCES", 0)["URI"] = nil }, "URI"},
		"NAMESPACE": {func(md map[string]any) { md["NAMESPACE"] = nil }, "NAMESPACE"},
		"NULLABLE": {func(md map[string]any) {
			member(member(md, "ENTITY_TYPES", 0), "PROPERTIES", 0)["NULLABLE"] = nil
		}, "NULLABLE"},
		"KEY":         {func(md map[string]any) { member(md, "ENTITY_TYPES", 0)["KEY"] = []any{nil} }, "KEY"},
		"ID":          {func(md map[string]any) { member(member(md, "ANNOTATIONS", 0), "VALUE", 0)["ID"] = nil }, "ID"},
		"ANNOTATIONS": {func(md map[string]any) { md["ANNOTATIONS"] = nil }, "ANNOTATIONS"},
	} {
		md, err := odata.DecodeMetadata(rewrite(t, raw, c.change))
		if err == nil {
			t.Errorf("%s: null accepted: %+v", name, md)
			continue
		}
		if !strings.Contains(err.Error(), c.member) || !strings.Contains(err.Error(), "null") {
			t.Errorf("%s: the error does not name the member: %v", name, err)
		}
	}
	// The members that may be null stay null.
	if _, err := odata.DecodeMetadata(rewrite(t, raw, func(md map[string]any) {
		member(md, "ANNOTATIONS", 0)["ORIGIN"] = nil
		member(md, "REFERENCES", 0)["ALIAS"] = nil
	})); err != nil {
		t.Errorf("null in optional members: %v", err)
	}
}

func TestCheckExtensionKeepsNullAndEmptyString(t *testing.T) {
	decode := func(raw json.RawMessage) *odata.Metadata {
		t.Helper()
		out, err := odata.DecodeMetadata(raw)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := decode(itemsMetadata(t).Encode())
	raw := before.Encode()
	typ := before.Qualified("TRODATA_ITEMS")
	prop := typ + "/NAME"
	// kernel is the index of an annotation of the kernel without qualifier
	// that extensions may change.
	kernel := slices.IndexFunc(before.Annotations, func(a odata.Annotation) bool {
		return a.Target == prop && a.Term == "Core.Description"
	})
	if kernel < 0 || before.Annotations[kernel].Qualifier.Valid() {
		t.Fatalf("no description of %s", prop)
	}

	rejected := map[string]func(md map[string]any){
		"technical name of _it": func(md map[string]any) {
			for _, a := range md["ACTIONS"].([]any) {
				if a := a.(map[string]any); a["NAME"] == "CLOSE" {
					member(a, "PARAMETERS", 0)["TECHNICAL_NAME"] = ""
				}
			}
		},
		"partner": func(md map[string]any) {
			for _, n := range member(md, "ENTITY_TYPES", 0)["NAVIGATIONS"].([]any) {
				if n := n.(map[string]any); n["PARTNER"] == nil {
					n["PARTNER"] = ""
				}
			}
		},
		"entity set path": func(md map[string]any) {
			for _, a := range md["ACTIONS"].([]any) {
				if a := a.(map[string]any); a["NAME"] == "STATS" {
					a["ENTITY_SET_PATH"] = ""
				}
			}
		},
		"bound to": func(md map[string]any) {
			for _, a := range md["ACTIONS"].([]any) {
				if a := a.(map[string]any); a["NAME"] == "STATS" {
					a["BOUND_TO"] = ""
				}
			}
		},
		"entity set of an import": func(md map[string]any) { member(md, "ACTION_IMPORTS", 0)["ENTITY_SET"] = "" },
		"added annotation with the empty qualifier": func(md map[string]any) {
			md["ANNOTATIONS"] = append(md["ANNOTATIONS"].([]any), map[string]any{"TARGET": prop, "TERM": "Core.LongDescription", "QUALIFIER": "",
				"ORIGIN": nil, "VALUE": []any{map[string]any{"ID": 1, "PARENT": nil, "MEMBER": nil, "KIND": "STRING", "TEXT": "x", "TYPE": nil}}})
		},
		// The same annotation of the kernel with the qualifier "" is
		// another annotation, not the unchanged one.
		"kernel annotation with the empty qualifier": func(md map[string]any) { member(md, "ANNOTATIONS", kernel)["QUALIFIER"] = "" },
		"added reference with the empty alias": func(md map[string]any) {
			md["REFERENCES"] = append(md["REFERENCES"].([]any), map[string]any{"URI": "https://example.org/Common.xml", "NAMESPACE": "com.example.Common", "ALIAS": ""})
		},
		"record with the empty type": func(md map[string]any) {
			md["ANNOTATIONS"] = append(md["ANNOTATIONS"].([]any), map[string]any{"TARGET": prop, "TERM": "Core.LongDescription", "QUALIFIER": nil,
				"ORIGIN": nil, "VALUE": []any{map[string]any{"ID": 1, "PARENT": nil, "MEMBER": nil, "KIND": "RECORD", "TEXT": nil, "TYPE": ""}}})
		},
	}
	for name, change := range rejected {
		after := decode(rewrite(t, raw, change))
		if err := odata.CheckExtension(before, after, "TREXT"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	// An annotation with the empty string is a value like any other, and an
	// annotation without qualifier differs from one with a qualifier.
	after := decode(rewrite(t, raw, func(md map[string]any) {
		node := func(text string) []any {
			return []any{map[string]any{"ID": 1, "PARENT": nil, "MEMBER": nil, "KIND": "STRING", "TEXT": text, "TYPE": nil}}
		}
		md["ANNOTATIONS"] = append(md["ANNOTATIONS"].([]any),
			map[string]any{"TARGET": typ, "TERM": "Core.LongDescription", "QUALIFIER": nil, "ORIGIN": nil, "VALUE": node("")},
			map[string]any{"TARGET": typ, "TERM": "Core.LongDescription", "QUALIFIER": "Q", "ORIGIN": nil, "VALUE": node("q")})
	}))
	if err := odata.CheckExtension(before, after, "TREXT"); err != nil {
		t.Fatalf("empty description rejected: %v", err)
	}
	n := len(after.Annotations)
	if a := after.Annotations[n-2]; a.Value.Text != "" || a.Qualifier.Valid() || a.Origin != model.Some("TREXT") {
		t.Errorf("empty description %+v", a)
	}
	if a := after.Annotations[n-1]; a.Value.Text != "q" || a.Qualifier != model.Some("Q") {
		t.Errorf("qualified description %+v", a)
	}
	xml := string(after.XML())
	if !strings.Contains(xml, `<Annotation Term="Core.LongDescription" String=""/>`) ||
		!strings.Contains(xml, `<Annotation Term="Core.LongDescription" Qualifier="Q" String="q"/>`) {
		t.Errorf("descriptions missing in the XML:\n%s", xml)
	}
	var doc map[string]any
	if err := json.Unmarshal(after.JSON(), &doc); err != nil {
		t.Fatal(err)
	}
	anns := doc["TRODATA"].(map[string]any)["$Annotations"].(map[string]any)[typ].(map[string]any)
	if v, ok := anns["@Core.LongDescription"]; !ok || v != "" {
		t.Errorf("empty description in the JSON: %#v", anns)
	}
	if anns["@Core.LongDescription#Q"] != "q" {
		t.Errorf("qualified description in the JSON: %#v", anns)
	}
}

func TestValuesKeepNullAndEmptyString(t *testing.T) {
	for _, d := range []*model.Domain{{Type: model.Char, Length: 5}, {Type: model.String}} {
		if v, err := odata.DecodeValue(d, json.RawMessage(`""`)); err != nil || v != "" {
			t.Errorf("%s: \"\" decodes to %#v %v", d.TypeString(), v, err)
		}
		if v, err := odata.DecodeValue(d, json.RawMessage(`null`)); err != nil || v != nil {
			t.Errorf("%s: null decodes to %#v %v", d.TypeString(), v, err)
		}
		for v, want := range map[any]string{"": `""`, nil: `null`} {
			if b, _ := json.Marshal(odata.Format{}.JSONValue(d, v)); string(b) != want {
				t.Errorf("%s: %#v is written as %s, want %s", d.TypeString(), v, b, want)
			}
		}
	}

	def := &structure.Definition{Name: "/TRX/PARAMS", Components: []structure.Component{
		{Name: "TEXT", Type: model.String},
		{Name: "CODE", Type: model.Char, Length: 3},
	}}
	keys, vals, e := odata.DecodeObject([]byte(`{"TEXT":"","CODE":null}`))
	if e != nil {
		t.Fatal(e)
	}
	got, e := odata.DecodeComplex(def, keys, vals, "")
	if e != nil {
		t.Fatal(e)
	}
	if v, ok := got["TEXT"]; !ok || v != "" {
		t.Errorf("TEXT %#v", got["TEXT"])
	}
	if v, ok := got["CODE"]; !ok || v != nil {
		t.Errorf("CODE %#v", got["CODE"])
	}
	out, _ := json.Marshal(odata.Format{}.Complex(def, got))
	if string(out) != `{"TEXT":"","CODE":null}` {
		t.Errorf("complex written as %s", out)
	}
}

func TestSortRowsKeepsNullAndEmptyString(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	rows := []map[string]any{
		{"ITEM_ID": "I1", "NOTE": "a"},
		{"ITEM_ID": "I2", "NOTE": nil},
		{"ITEM_ID": "I3", "NOTE": ""},
		{"ITEM_ID": "I4", "NOTE": nil},
		{"ITEM_ID": "I5", "NOTE": ""},
	}
	odata.SortRows(rows, []odata.Order{{P: items.Property("NOTE")}}, items.Key)
	pos := map[string]int{}
	for i, r := range rows {
		pos[r["ITEM_ID"].(string)] = i
	}
	if pos["I3"] > pos["I1"] || pos["I5"] > pos["I1"] {
		t.Errorf("\"\" sorts after \"a\": %v", pos)
	}
	if pos["I2"] < pos["I1"] || pos["I4"] < pos["I1"] {
		t.Errorf("null sorts before \"a\" in ascending order: %v", pos)
	}
	// null and "" sort apart: the rows of each are next to each other.
	if d := pos["I3"] - pos["I5"]; d != 1 && d != -1 {
		t.Errorf("rows with \"\" apart: %v", pos)
	}
	if d := pos["I2"] - pos["I4"]; d != 1 && d != -1 {
		t.Errorf("rows with null apart: %v", pos)
	}
}
