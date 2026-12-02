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

package reflector_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/validate"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/reflector"
	"github.com/tim-riep/go-runtime/rterr"
)

var (
	schemaOnce sync.Once
	schema     *model.Schema
)

// testSchema returns the kernel with TRBASE, the examples TRDEMOFIN and
// TRDEMOOTTO and the test packages of objects and business objects.
func testSchema(t *testing.T) *model.Schema {
	t.Helper()
	schemaOnce.Do(func() {
		root := testutil.ModuleRoot(t)
		dir := func(parts ...string) *model.Package {
			return testutil.LoadDir(t, filepath.Join(append([]string{root, "testdata"}, parts...)...))
		}
		s := testutil.AddPackages(t, testutil.KernelSchema(t), testutil.Example(t, "TRBASE"), testutil.Example(t, "TRDEMOFIN"),
			testutil.Example(t, "TRDEMOOTTO"), dir("objects", "TRDEF"), dir("objects", "TRUSE"),
			dir("businessobjects", "TRSET"), dir("businessobjects", "TRSETX"))
		if err := validate.Schema(s, validate.Options{}); err != nil {
			t.Fatal(err)
		}
		schema = s
	})
	if schema == nil {
		t.Fatal("no schema")
	}
	return schema
}

func notFound(t *testing.T, err error) {
	t.Helper()
	var nf *rterr.NotFound
	if !errors.As(err, &nf) {
		t.Errorf("got %v, want rterr.NotFound", err)
	}
}

func TestLanguages(t *testing.T) {
	r := reflector.New(testSchema(t), []string{"fr"})
	o, err := r.AuthorizationObject("/TRDEMOFIN/COMPANY")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(o.Languages, []string{"en", "fr"}) {
		t.Errorf("languages %v", o.Languages)
	}
	// Texts are given only in the languages of the reflector.
	if _, ok := o.Texts["de"]; ok {
		t.Error("German text without German")
	}
	if o.Texts["en"].Label != "Company master data" {
		t.Errorf("texts %v", o.Texts)
	}
	de := reflector.New(testSchema(t), []string{"de", "en"})
	o, _ = de.AuthorizationObject("/TRDEMOFIN/COMPANY")
	if o.Texts["de"].Label != "Stammdaten Firma" || !slices.Equal(o.Languages, []string{"de", "en"}) {
		t.Errorf("German %v %v", o.Texts, o.Languages)
	}

	texts := map[string]string{"en": "E", "de": "D"}
	if reflector.In(texts, "de") != model.Some("D") || reflector.In(texts, "fr") != model.Some("E") ||
		reflector.In(map[string]string{"de": "D"}, "fr") != model.None[string]() {
		t.Error("In")
	}
}

func TestAuthorizationObjects(t *testing.T) {
	r := reflector.New(testSchema(t), []string{"de"})
	o, err := r.AuthorizationObject("/TRDEMOFIN/COMPANY")
	if err != nil {
		t.Fatal(err)
	}
	if o.FormatVersion != reflector.FormatVersion || o.Package != "TRDEMOFIN" || len(o.Fields) != 3 {
		t.Fatalf("object %+v", o)
	}
	var codes []string
	for _, a := range o.Activities {
		codes = append(codes, a.Code)
	}
	if !slices.Equal(codes, []string{"READ", "CREATE", "UPDATE", "DELETE", "EXPORT"}) {
		t.Errorf("activities %v", codes)
	}
	country, activity := o.Fields[1], o.Fields[2]
	if country.Name != "COUNTRY" || country.DataElement != model.Some("/TRBASE/COUNTRY") || country.Type != model.Char ||
		!country.Length.Valid() || country.Activity || len(country.Labels) == 0 {
		t.Errorf("COUNTRY %+v", country)
	}
	if !activity.Activity || activity.DataElement != model.Some(model.ActivityDomain) || len(activity.Values) != 5 {
		t.Errorf("ACTIVITY %+v", activity)
	}
	for _, v := range activity.Values {
		if v.Name != model.Some(v.Value) || !v.Description.Valid() || len(v.Texts) == 0 {
			t.Errorf("activity value %+v", v)
		}
	}
	_, err = r.AuthorizationObject("/TRDEMOFIN/NOPE")
	notFound(t, err)

	all := r.AuthorizationObjects("")
	fin := r.AuthorizationObjects("TRDEMOFIN")
	if len(fin) != 2 || len(all) <= len(fin) || !slices.IsSortedFunc(all, func(a, b *reflector.AuthorizationObject) int { return strings.Compare(a.Name, b.Name) }) {
		t.Errorf("lists: %d of %d", len(fin), len(all))
	}
	if len(r.AuthorizationObjects("NOPKG")) != 0 {
		t.Error("objects of an unknown package")
	}

	acts := r.Activities()
	if len(acts) == 0 || acts[0].Code == "" || len(acts[0].Texts) == 0 {
		t.Errorf("activities %+v", acts)
	}
}

func TestExtensionPoints(t *testing.T) {
	r := reflector.New(testSchema(t), nil)
	p, err := r.ExtensionPoint("/TRDEMOFIN/COMPANY_CHECKS")
	if err != nil {
		t.Fatal(err)
	}
	if p.Interface != "/TRDEMOFIN/COMPANY_CHECKS" || p.Fallback.Valid() || len(p.Filters) != 1 || p.Filters[0].Name != "COUNTRY" {
		t.Errorf("point %+v", p)
	}
	if p.Description["en"] == "" || p.Description["de"] != "" {
		t.Errorf("descriptions %v", p.Description)
	}
	if len(p.Implementations) != 1 {
		t.Fatalf("implementations %+v", p.Implementations)
	}
	impl := p.Implementations[0]
	if impl.Name != "/TRDEMOOTTO/COMPANY_CHECKS" || impl.Class != "/TRDEMOOTTO/COMPANY_CHECKS" || impl.Order != 100 || impl.Activation != nil ||
		len(impl.Filters["COUNTRY"]) != 2 {
		t.Errorf("implementation %+v", impl)
	}
	_, err = r.ExtensionPoint("/TRDEMOFIN/NOPE")
	notFound(t, err)
	if got := r.ExtensionPoints("TRDEMOFIN"); len(got) != 1 {
		t.Errorf("points of TRDEMOFIN: %d", len(got))
	}
	if all := r.ExtensionPoints(""); len(all) < 2 {
		t.Errorf("all points: %d", len(all))
	}
	b, err := json.Marshal(p)
	if err != nil || !strings.Contains(string(b), `"fallback":null`) {
		t.Errorf("JSON %s %v", b, err)
	}
}

func TestBusinessObjects(t *testing.T) {
	r := reflector.New(testSchema(t), nil)
	merged, err := r.BusinessObject("/TRSET/PARTNER")
	if err != nil {
		t.Fatal(err)
	}
	base, err := r.BaseBusinessObject("/TRSET/PARTNER")
	if err != nil {
		t.Fatal(err)
	}
	if merged.Root == nil || base.Root == nil || merged.Root.Table != "/TRSET/PARTNERS" {
		t.Fatalf("roots %+v %+v", merged.Root, base.Root)
	}
	if len(merged.Extensions) == 0 || len(base.Extensions) != 0 {
		t.Errorf("extensions merged %v, base %v", merged.Extensions, base.Extensions)
	}
	count := func(b *reflector.BusinessObject) int {
		n := 0
		var walk func(e *reflector.Entity)
		walk = func(e *reflector.Entity) {
			n += len(e.Fields)
			for _, c := range e.Children {
				walk(c)
			}
		}
		walk(b.Root)
		return n
	}
	if count(merged) <= count(base) {
		t.Errorf("the extension adds no fields: %d <= %d", count(merged), count(base))
	}
	for _, k := range merged.Root.Key {
		if k == model.TenantField {
			t.Error("the tenant field is part of the key")
		}
	}
	for _, c := range merged.Root.Children {
		if c.ParentKey == nil || c.ParentKey.Parent != merged.Root.Table || len(c.ParentKey.Fields) == 0 {
			t.Errorf("child %s: parent key %+v", c.Table, c.ParentKey)
		}
	}
	_, err = r.BusinessObject("/TRSET/NOPE")
	notFound(t, err)

	all := r.BusinessObjects(reflector.BusinessObjectFilter{})
	set := r.BusinessObjects(reflector.BusinessObjectFilter{Package: "TRSET"})
	if len(set) != 1 || set[0].Name != "/TRSET/PARTNER" || len(all) <= len(set) {
		t.Errorf("by package: %d of %d", len(set), len(all))
	}
	for _, class := range []model.DataClass{model.Application, model.Configuration} {
		for _, b := range r.BusinessObjects(reflector.BusinessObjectFilter{DataClass: class}) {
			if b.DataClass != class {
				t.Errorf("%s has data class %s, not %s", b.Name, b.DataClass, class)
			}
		}
	}
	both := r.BusinessObjects(reflector.BusinessObjectFilter{Package: "TRSET", DataClass: set[0].DataClass})
	none := r.BusinessObjects(reflector.BusinessObjectFilter{Package: "TRSET", DataClass: model.System})
	if len(both) != 1 || len(none) != 0 {
		t.Errorf("package and data class: %d, %d", len(both), len(none))
	}
}

func TestServices(t *testing.T) {
	r := reflector.New(testSchema(t), nil)
	svc, err := r.Service("/TRDEMOFIN/COMPANY_SERVICE")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Package != "TRDEMOFIN" || svc.Path == "" || svc.Namespace == "" || len(svc.EntitySets) == 0 {
		t.Fatalf("service %+v", svc)
	}
	var rates *reflector.ServiceEntitySet
	for i := range svc.EntitySets {
		if svc.EntitySets[i].Name == "ExchangeRates" {
			rates = &svc.EntitySets[i]
		}
	}
	if rates == nil || len(rates.Type.Key) != 3 || len(rates.Type.Properties) == 0 {
		t.Errorf("ExchangeRates %+v", rates)
	}
	_, err = r.Service("/TRDEMOFIN/NOPE")
	notFound(t, err)
	fin := r.Services("TRDEMOFIN")
	if len(fin) == 0 || len(r.Services("")) < len(fin) {
		t.Errorf("services %d", len(fin))
	}
	for _, s := range fin {
		if s.Package != "TRDEMOFIN" {
			t.Errorf("service %s of %s", s.Name, s.Package)
		}
	}
}

func TestObjects(t *testing.T) {
	r := reflector.New(testSchema(t), []string{"de"})
	typ, err := r.ObjectType("/TRDEF/VIEW")
	if err != nil {
		t.Fatal(err)
	}
	if typ.Package != "TRDEF" || typ.Content != "/TRDEF/VIEW" || typ.Behavior != model.Some("/TRDEF/VIEW_BEHAVIOR") ||
		typ.Definition == nil || typ.Objects != 2 || typ.Description["de"] != "Ansicht" {
		t.Errorf("type %+v", typ)
	}
	_, err = r.ObjectType("/TRDEF/NOPE")
	notFound(t, err)
	if got := r.ObjectTypes("TRDEF"); len(got) != 1 {
		t.Errorf("types of TRDEF: %d", len(got))
	}
	if got := r.ObjectTypes("TRUSE"); len(got) != 0 {
		t.Errorf("types of TRUSE: %d", len(got))
	}

	sch, err := r.ObjectTypeSchema("/TRDEF/VIEW", "en")
	if err != nil {
		t.Fatal(err)
	}
	if sch["$schema"] != "https://json-schema.org/draft/2020-12/schema" || sch["title"] != "Object of type /TRDEF/VIEW" {
		t.Errorf("schema %v", sch)
	}
	props := sch["properties"].(map[string]any)
	if props["content"] == nil || props["name"] == nil {
		t.Errorf("schema properties %v", props)
	}
	if _, err := json.Marshal(sch); err != nil {
		t.Errorf("schema is no JSON: %v", err)
	}
	_, err = r.ObjectTypeSchema("/TRDEF/NOPE", "en")
	notFound(t, err)

	objs := r.Objects("/TRDEF/VIEW", "")
	if len(objs) != 2 {
		t.Fatalf("objects %d", len(objs))
	}
	if got := r.Objects("", "TRUSE"); len(got) != 2 {
		t.Errorf("objects of TRUSE %d", len(got))
	}
	if got := r.Objects("/TRDEF/VIEW", "TRDEF"); len(got) != 0 {
		t.Errorf("objects of TRDEF %d", len(got))
	}
	o, err := r.Object(objs[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	if o.Type != "/TRDEF/VIEW" || o.Package != "TRUSE" || o.Hash == "" || len(o.Content) == 0 || o.References == nil {
		t.Errorf("object %+v", o)
	}
	_, err = r.Object("/TRUSE/NOPE")
	notFound(t, err)

	// Every reference of an object is found from its target.
	for _, ref := range o.References {
		uses := r.ObjectUses(ref.Target)
		if !slices.ContainsFunc(uses, func(u reflector.ObjectUse) bool { return u.Object == o.Name }) {
			t.Errorf("use of %s by %s not found", ref.Target, o.Name)
		}
	}
	if got := r.ObjectUses("/NOPE/NOTHING"); got == nil || len(got) != 0 {
		t.Errorf("uses of nothing %v", got)
	}
}
