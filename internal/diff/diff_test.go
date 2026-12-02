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

package diff

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/validate"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/plan"
)

const pkg model.PackageID = "TRDIFF"

// schema builds a schema of the package TRDIFF from domains and tables.
func schema(domains []*model.Domain, tables ...*model.Table) *model.Schema {
	s := model.NewSchema()
	for _, d := range domains {
		d.Owner = pkg
		s.Domains[d.Name] = d
	}
	for _, t := range tables {
		t.Owner = pkg
		for i := range t.Fields {
			t.Fields[i].Owner, t.Fields[i].Origin, t.Fields[i].LocalName = pkg, model.OriginTable, t.Fields[i].Name
		}
		for i := range t.ForeignKeys {
			t.ForeignKeys[i].Owner, t.ForeignKeys[i].Origin = pkg, model.OriginTable
		}
		s.Tables[t.Name] = t
	}
	return s
}

func char(name string, n int) *model.Domain {
	return &model.Domain{Name: "/TRDIFF/" + name, Type: model.Char, Length: n}
}

func typed(name string, t model.BaseType) *model.Domain {
	return &model.Domain{Name: "/TRDIFF/" + name, Type: t}
}

func field(name, domain string) model.Field {
	return model.Field{Name: name, Domain: "/TRDIFF/" + domain}
}

func table(fields ...model.Field) *model.Table {
	return &model.Table{Name: "/TRDIFF/T", DataClass: model.Application, PrimaryKey: []string{"ID"},
		Fields: append([]model.Field{field("ID", "ID")}, fields...)}
}

func ids() *model.Domain { return typed("ID", model.Int4) }

// only returns the single change of the given kind and fails otherwise.
func only(t *testing.T, changes []plan.Change, kind plan.ChangeKind) plan.Change {
	t.Helper()
	var found []plan.Change
	for _, c := range changes {
		if c.Kind == kind {
			found = append(found, c)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one %s, got %v", kind, changes)
	}
	return found[0]
}

func kinds(changes []plan.Change) []plan.ChangeKind {
	var out []plan.ChangeKind
	for _, c := range changes {
		out = append(out, c.Kind)
	}
	return out
}

func TestDomains(t *testing.T) {
	d := func(change func(*model.Domain)) *model.Schema {
		x := char("D", 5)
		change(x)
		return schema([]*model.Domain{x})
	}
	same := func(*model.Domain) {}
	vals := func(vs ...string) func(*model.Domain) {
		return func(x *model.Domain) {
			for _, v := range vs {
				x.Values = append(x.Values, model.FixedValue{Value: v})
			}
		}
	}
	cases := []struct {
		name        string
		cur, want   func(*model.Domain)
		detail      string
		destructive bool
	}{
		{"longer", same, func(x *model.Domain) { x.Length = 10 }, "CHAR(5) -> CHAR(10)", false},
		{"shorter", same, func(x *model.Domain) { x.Length = 3 }, "CHAR(5) -> CHAR(3)", true},
		{"other type", same, func(x *model.Domain) { x.Type, x.Length = model.String, 0 }, "CHAR(5) -> STRING", true},
		{"values added to restricted", vals("A"), vals("A", "B"), "new values B; value names", false},
		{"values added to unrestricted", same, vals("A"), "new values A; value names", true},
		{"value removed", vals("A", "B"), vals("A"), "removed values B; value names", true},
		{"allowEmpty false", same, func(x *model.Domain) { x.AllowEmpty = model.Some(false) }, "allowEmpty true -> false", true},
		{"allowEmpty true", func(x *model.Domain) { x.AllowEmpty = model.Some(false) }, same, "allowEmpty false -> true", false},
		// A longer CHAR alone is safe, but the stricter allowEmpty still
		// rejects existing values.
		{"allowEmpty false and longer", same, func(x *model.Domain) { x.AllowEmpty, x.Length = model.Some(false), 10 },
			"allowEmpty true -> false; CHAR(5) -> CHAR(10)", true},
		{"allowEmpty explicit default", same, func(x *model.Domain) { x.AllowEmpty = model.Some(true) }, "", false},
		{"default none to null", same, func(x *model.Domain) { x.Default = model.NullDefault() }, "no default -> default null", false},
		{"default null to empty", func(x *model.Domain) { x.Default = model.NullDefault() }, func(x *model.Domain) { x.Default = model.ValueDefault("") },
			`default null -> default ""`, false},
		{"default empty to none", func(x *model.Domain) { x.Default = model.ValueDefault("") }, same, `default "" -> no default`, false},
		{"value names", vals("A"), func(x *model.Domain) { x.Values = []model.FixedValue{{Value: "A", Name: model.Some("ALPHA")}} },
			"value names", false},
		{"value descriptions only", vals("A"), func(x *model.Domain) {
			x.Values = []model.FixedValue{{Value: "A", Description: model.Some("first")}}
		}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			changes := Diff(d(c.cur), d(c.want))
			if c.detail == "" {
				if len(changes) != 0 {
					t.Fatalf("want no change, got %v", changes)
				}
				return
			}
			ch := only(t, changes, plan.AlterDomain)
			if ch.Detail != c.detail || ch.Destructive != c.destructive || ch.Name != "/TRDIFF/D" {
				t.Errorf("got %+v, want %q destructive %v", ch, c.detail, c.destructive)
			}
		})
	}

	created := Diff(model.NewSchema(), d(same))
	if ch := only(t, created, plan.CreateDomain); ch.Detail != "CHAR(5)" || ch.Destructive {
		t.Errorf("create: %+v", ch)
	}
	dropped := Diff(d(same), model.NewSchema())
	if ch := only(t, dropped, plan.DropDomain); ch.Name != "/TRDIFF/D" || ch.Destructive {
		t.Errorf("drop: %+v", ch)
	}
}

func TestDataElements(t *testing.T) {
	s := func(domain, label string) *model.Schema {
		x := schema([]*model.Domain{char("A", 5), char("B", 5)})
		x.DataElements["/TRDIFF/E"] = &model.DataElement{Name: "/TRDIFF/E", Owner: pkg, Domain: "/TRDIFF/" + domain,
			Texts: map[string]model.DataElementText{"en": {Short: label}}}
		return x
	}
	if ch := only(t, Diff(model.NewSchema(), s("A", "x")), plan.CreateDataElement); ch.Detail != "domain /TRDIFF/A" {
		t.Errorf("create: %+v", ch)
	}
	if ch := only(t, Diff(s("A", "x"), s("B", "y")), plan.AlterDataElement); ch.Detail != "domain /TRDIFF/A -> /TRDIFF/B; texts" {
		t.Errorf("alter: %+v", ch)
	}
	if ch := only(t, Diff(s("A", "x"), s("A", "y")), plan.AlterDataElement); ch.Detail != "texts" {
		t.Errorf("texts: %+v", ch)
	}
	if changes := Diff(s("A", "x"), s("A", "x")); len(changes) != 0 {
		t.Errorf("same: %v", changes)
	}
	drop := Diff(s("A", "x"), schema([]*model.Domain{char("A", 5), char("B", 5)}))
	if ch := only(t, drop, plan.DropDataElement); ch.Name != "/TRDIFF/E" {
		t.Errorf("drop: %+v", ch)
	}
}

func TestTables(t *testing.T) {
	doms := func() []*model.Domain { return []*model.Domain{ids(), char("C", 5)} }
	base := func() *model.Schema { return schema(doms(), table(field("NAME", "C"))) }

	if ch := only(t, Diff(model.NewSchema(), base()), plan.CreateTable); ch.Table != "/TRDIFF/T" || ch.Destructive {
		t.Errorf("create: %+v", ch)
	}
	if ch := only(t, Diff(base(), schema(doms())), plan.DropTable); !ch.Destructive || ch.Detail != "all rows are lost" {
		t.Errorf("drop: %+v", ch)
	}

	classed := base()
	classed.Tables["/TRDIFF/T"].DataClass = model.Configuration
	ch := only(t, Diff(base(), classed), plan.AlterDataClass)
	if !ch.Notice || ch.Destructive || ch.Detail != "application -> configuration" {
		t.Errorf("data class: %+v", ch)
	}
	unclassed := base()
	unclassed.Tables["/TRDIFF/T"].DataClass = ""
	if ch := only(t, Diff(unclassed, base()), plan.AlterDataClass); ch.Detail != "none -> application" {
		t.Errorf("data class from none: %+v", ch)
	}
}

func TestTenantFlag(t *testing.T) {
	s := func(tenant bool) *model.Schema {
		parent := table(field("NAME", "C"))
		parent.TenantSpecific = tenant
		child := &model.Table{Name: "/TRDIFF/CHILD", DataClass: model.Application, PrimaryKey: []string{"ID"},
			Fields:      []model.Field{field("ID", "ID"), field("PARENT", "ID")},
			ForeignKeys: []model.ForeignKey{{Name: "PARENT", Target: "/TRDIFF/T", Columns: []model.ColumnPair{{Field: "PARENT", References: "ID"}}}}}
		return schema([]*model.Domain{ids(), char("C", 5)}, parent, child)
	}
	changes := Diff(s(false), s(true))
	ch := only(t, changes, plan.RecreateTable)
	if !ch.Destructive || ch.Table != "/TRDIFF/T" || !strings.Contains(ch.Detail, "all rows are lost") {
		t.Errorf("recreate: %+v", ch)
	}
	for _, c := range changes {
		if c.Table == "/TRDIFF/T" && c.Kind != plan.RecreateTable {
			t.Errorf("recreated table has more changes: %+v", c)
		}
	}
}

func TestColumns(t *testing.T) {
	doms := func() []*model.Domain {
		return []*model.Domain{ids(), char("C", 5), char("C10", 10), typed("S", model.String), typed("I", model.Int4)}
	}
	s := func(fields ...model.Field) *model.Schema { return schema(doms(), table(fields...)) }
	notNull := func(f model.Field) model.Field { f.NotNull = true; return f }
	withDefault := func(f model.Field, d model.Default) model.Field { f.Default = d; return f }

	add := func(f model.Field) plan.Change {
		t.Helper()
		return only(t, Diff(s(), s(f)), plan.AddColumn)
	}
	if ch := add(field("X", "C")); ch.Destructive || ch.Detail != "CHAR(5)" || ch.Column != "X" {
		t.Errorf("nullable: %+v", ch)
	}
	if ch := add(notNull(field("X", "C"))); !ch.Destructive || !strings.Contains(ch.Detail, "NOT NULL without default") {
		t.Errorf("NOT NULL: %+v", ch)
	}
	if ch := add(withDefault(notNull(field("X", "C")), model.ValueDefault(""))); ch.Destructive {
		t.Errorf("NOT NULL with default \"\": %+v", ch)
	}
	if ch := add(withDefault(notNull(field("X", "C")), model.NullDefault())); !ch.Destructive {
		t.Errorf("NOT NULL with default null: %+v", ch)
	}

	if ch := only(t, Diff(s(field("X", "C")), s()), plan.DropColumn); !ch.Destructive || ch.Detail != "column data is lost" {
		t.Errorf("drop: %+v", ch)
	}
	if ch := only(t, Diff(s(field("X", "C")), s(notNull(field("X", "C")))), plan.SetNotNull); !ch.Destructive {
		t.Errorf("set not null: %+v", ch)
	}
	if ch := only(t, Diff(s(notNull(field("X", "C"))), s(field("X", "C"))), plan.DropNotNull); ch.Destructive {
		t.Errorf("drop not null: %+v", ch)
	}
	if ch := only(t, Diff(s(field("X", "C")), s(field("X", "C10"))), plan.AlterType); ch.Destructive || ch.Detail != "CHAR(5) -> CHAR(10)" {
		t.Errorf("longer: %+v", ch)
	}
	if ch := only(t, Diff(s(field("X", "C10")), s(field("X", "C"))), plan.AlterType); !ch.Destructive {
		t.Errorf("shorter: %+v", ch)
	}
	if ch := only(t, Diff(s(field("X", "I")), s(field("X", "C"))), plan.AlterType); !ch.Destructive {
		t.Errorf("other type: %+v", ch)
	}
	// A column that only changes its domain to one of the same type has
	// no physical change.
	if changes := Diff(s(field("X", "C")), schema(append(doms(), char("C2", 5)), table(field("X", "C2")))); len(changes) != 1 ||
		changes[0].Kind != plan.CreateDomain {
		t.Errorf("same type: %v", changes)
	}

	// Each default change is reported, with the new default.
	defs := []model.Default{model.NoDefault(), model.NullDefault(), model.ValueDefault(""), model.ValueDefault("x"), model.NoDefault()}
	wantDetail := []string{"default null", `default ""`, `default "x"`, "no default"}
	for i := 1; i < len(defs); i++ {
		ch := only(t, Diff(s(withDefault(field("X", "C"), defs[i-1])), s(withDefault(field("X", "C"), defs[i]))), plan.SetDefault)
		if ch.Detail != wantDetail[i-1] || ch.Destructive {
			t.Errorf("default %v -> %v: %+v", defs[i-1], defs[i], ch)
		}
	}

	// A field switching from a domain to a data element of the same domain.
	de := s(model.Field{Name: "X", DataElement: model.Some("/TRDIFF/E")})
	de.DataElements["/TRDIFF/E"] = &model.DataElement{Name: "/TRDIFF/E", Owner: pkg, Domain: "/TRDIFF/C"}
	cur := s(field("X", "C"))
	cur.DataElements["/TRDIFF/E"] = de.DataElements["/TRDIFF/E"]
	if ch := only(t, Diff(cur, de), plan.AlterFieldReference); ch.Detail != "domain /TRDIFF/C -> data element /TRDIFF/E" {
		t.Errorf("reference: %+v", ch)
	}

	pk := s(field("X", "C"))
	pk.Tables["/TRDIFF/T"].PrimaryKey = []string{"ID", "X"}
	if ch := only(t, Diff(s(field("X", "C")), pk), plan.AlterPrimaryKey); !ch.Destructive || ch.Detail != "ID -> ID, X" {
		t.Errorf("primary key: %+v", ch)
	}
}

func TestColumnAllowEmpty(t *testing.T) {
	s := func(typ model.BaseType, allow bool) *model.Schema {
		d := typed("V", typ)
		if typ == model.Char {
			d.Length = 5
		}
		d.AllowEmpty = model.Some(allow)
		return schema([]*model.Domain{ids(), d}, table(field("X", "V")))
	}
	for _, typ := range []model.BaseType{model.Char, model.String} {
		changes := Diff(s(typ, true), s(typ, false))
		ch := only(t, changes, plan.AlterValues)
		if !ch.Destructive || ch.Detail != "allowEmpty true -> false" {
			t.Errorf("%s: %+v", typ, ch)
		}
		if ch := only(t, Diff(s(typ, false), s(typ, true)), plan.AlterValues); ch.Destructive {
			t.Errorf("%s relaxed: %+v", typ, ch)
		}
	}
	// Other types have no column change for allowEmpty.
	for _, c := range Diff(s(model.Int4, true), s(model.Int4, false)) {
		if c.Kind == plan.AlterValues {
			t.Errorf("INT4: %+v", c)
		}
	}
}

func TestColumnValues(t *testing.T) {
	s := func(vals ...string) *model.Schema {
		d := char("V", 5)
		for _, v := range vals {
			d.Values = append(d.Values, model.FixedValue{Value: v})
		}
		return schema([]*model.Domain{ids(), d}, table(field("X", "V")))
	}
	if ch := only(t, Diff(s("A"), s("A", "B")), plan.AlterValues); ch.Destructive || ch.Detail != "new values B" {
		t.Errorf("added: %+v", ch)
	}
	if ch := only(t, Diff(s("A", "B"), s("A", "C")), plan.AlterValues); !ch.Destructive || ch.Detail != "new values C; removed values B" {
		t.Errorf("replaced: %+v", ch)
	}
	if ch := only(t, Diff(s("A", "B"), s("A")), plan.AlterValues); !ch.Destructive || ch.Detail != "removed values B" {
		t.Errorf("removed: %+v", ch)
	}
	if ch := only(t, Diff(s(), s("A")), plan.AlterValues); !ch.Destructive {
		t.Errorf("restricted: %+v", ch)
	}
}

func TestForeignKeys(t *testing.T) {
	s := func(target string, cols ...string) *model.Schema {
		child := table(field("P", "ID"), field("Q", "ID"))
		if target != "" {
			fk := model.ForeignKey{Name: "P", Target: target}
			for _, c := range cols {
				fk.Columns = append(fk.Columns, model.ColumnPair{Field: c, References: "ID"})
			}
			child.ForeignKeys = []model.ForeignKey{fk}
		}
		parent := &model.Table{Name: "/TRDIFF/PARENT", DataClass: model.Application, PrimaryKey: []string{"ID"}, Fields: []model.Field{field("ID", "ID")}}
		other := &model.Table{Name: "/TRDIFF/OTHER", DataClass: model.Application, PrimaryKey: []string{"ID"}, Fields: []model.Field{field("ID", "ID")}}
		return schema([]*model.Domain{ids()}, child, parent, other)
	}
	if ch := only(t, Diff(s(""), s("/TRDIFF/PARENT", "P")), plan.AddForeignKey); ch.Destructive || ch.Name != "P" || ch.Detail != "references /TRDIFF/PARENT" {
		t.Errorf("add: %+v", ch)
	}
	if ch := only(t, Diff(s("/TRDIFF/PARENT", "P"), s("")), plan.DropForeignKey); !ch.Destructive {
		t.Errorf("drop: %+v", ch)
	}
	for name, want := range map[string]*model.Schema{"target": s("/TRDIFF/OTHER", "P"), "columns": s("/TRDIFF/PARENT", "Q")} {
		changes := Diff(s("/TRDIFF/PARENT", "P"), want)
		if got := kinds(changes); !slices.Equal(got, []plan.ChangeKind{plan.DropForeignKey, plan.AddForeignKey}) {
			t.Errorf("changed %s: %v", name, changes)
		}
	}
	if changes := Diff(s("/TRDIFF/PARENT", "P"), s("/TRDIFF/PARENT", "P")); len(changes) != 0 {
		t.Errorf("same: %v", changes)
	}
}

func content(sha string) *model.AssetContent {
	return &model.AssetContent{Size: int64(len(sha)), SHA256: sha}
}

func TestAssets(t *testing.T) {
	repo := func(entries ...*model.AssetEntry) *model.Schema {
		s := model.NewSchema()
		r := &model.AssetRepository{Package: pkg, ID: "web", Description: map[string]string{"en": "Web"}, Entries: map[string]*model.AssetEntry{}}
		for _, e := range entries {
			r.Entries[e.Path] = e
		}
		s.AssetRepositories[r.Key()] = r
		return s
	}
	folder := func(p string) *model.AssetEntry { return &model.AssetEntry{Path: p, Folder: true} }
	asset := func(p string, c *model.AssetContent, variants map[string]*model.AssetContent) *model.AssetEntry {
		return &model.AssetEntry{Path: p, MimeType: model.Some("text/plain"), Content: c, Variants: variants}
	}
	cases := []struct {
		name      string
		cur, want *model.Schema
		kinds     []plan.ChangeKind
	}{
		{"new repository", model.NewSchema(), repo(folder("a"), asset("a/b", content("11"), nil)),
			[]plan.ChangeKind{plan.AddAssetRepository, plan.AddAssetFolder, plan.AddAsset}},
		{"dropped repository", repo(folder("a")), model.NewSchema(), []plan.ChangeKind{plan.DropAssetRepository}},
		{"same", repo(asset("x", content("11"), nil)), repo(asset("x", content("11"), nil)), nil},
		{"replaced content", repo(asset("x", content("11"), nil)), repo(asset("x", content("22"), nil)), []plan.ChangeKind{plan.ReplaceAsset}},
		{"content added", repo(asset("x", nil, map[string]*model.AssetContent{"en": content("11")})),
			repo(asset("x", content("22"), map[string]*model.AssetContent{"en": content("11")})), []plan.ChangeKind{plan.AddAsset}},
		{"content dropped", repo(asset("x", content("22"), map[string]*model.AssetContent{"en": content("11")})),
			repo(asset("x", nil, map[string]*model.AssetContent{"en": content("11")})), []plan.ChangeKind{plan.DropAsset}},
		{"variants", repo(asset("x", nil, map[string]*model.AssetContent{"en": content("11"), "de": content("33")})),
			repo(asset("x", nil, map[string]*model.AssetContent{"en": content("22"), "fr": content("44")})),
			[]plan.ChangeKind{plan.ReplaceAssetVariant, plan.AddAssetVariant, plan.DropAssetVariant}},
		{"folder to asset", repo(folder("x")), repo(asset("x", content("11"), nil)), []plan.ChangeKind{plan.DropAssetFolder, plan.AddAsset}},
		{"asset to folder", repo(asset("x", content("11"), nil)), repo(folder("x")), []plan.ChangeKind{plan.DropAsset, plan.AddAssetFolder}},
		{"dropped entry", repo(folder("a"), folder("b")), repo(folder("a")), []plan.ChangeKind{plan.DropAssetFolder}},
		{"media type", repo(asset("x", content("11"), nil)), repo(&model.AssetEntry{Path: "x", Content: content("11")}), []plan.ChangeKind{plan.AlterAsset}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			changes := Diff(c.cur, c.want)
			if got := kinds(changes); !slices.Equal(got, c.kinds) {
				t.Errorf("got %v, want %v", changes, c.kinds)
			}
			for _, ch := range changes {
				if ch.Destructive || ch.Kind.Physical() {
					t.Errorf("asset changes are neither destructive nor physical: %+v", ch)
				}
			}
		})
	}
	relabeled := repo()
	relabeled.AssetRepositories[model.AssetRepositoryKey{Package: pkg, ID: "web"}].Description = map[string]string{"en": "Site"}
	if ch := only(t, Diff(repo(), relabeled), plan.AlterAssetRepository); ch.Detail != "label" || ch.Repository != "web" {
		t.Errorf("label: %+v", ch)
	}
	if got := Diff(repo(), repo(asset("x", content("0123456789abcdef"), nil)))[0].Detail; got != "text/plain, 16 bytes, sha256 0123456789ab" {
		t.Errorf("asset detail %q", got)
	}
	if got := only(t, Diff(repo(folder("a")), repo(&model.AssetEntry{Path: "a", Folder: true, Description: map[string]string{"en": "A"}})),
		plan.AlterAssetFolder); got.Path != "a" || got.Detail != "description" {
		t.Errorf("folder description: %+v", got)
	}
}

func valid(t *testing.T, s *model.Schema) *model.Schema {
	t.Helper()
	if err := validate.Schema(s, validate.Options{}); err != nil {
		t.Fatal(err)
	}
	return s
}

// examples returns the kernel schema and the kernel with the examples
// that need no package outside the examples.
func examples(t *testing.T) (kernel, all *model.Schema) {
	kernel = valid(t, testutil.KernelSchema(t))
	all = valid(t, testutil.AddPackages(t, kernel.Clone(), testutil.Example(t, "TRBASE"), testutil.Example(t, "TRDEMOFIN"),
		testutil.Example(t, "TRDEMOOTTO"), testutil.Example(t, "TRDEMOORDER")))
	return kernel, all
}

func TestExamples(t *testing.T) {
	kernel, all := examples(t)
	for name, s := range map[string]*model.Schema{"kernel": kernel, "examples": all} {
		if changes := Diff(s, s.Clone()); len(changes) != 0 {
			t.Errorf("%s compared with itself: %v", name, changes)
		}
	}

	changes := Diff(kernel, all)
	if len(changes) == 0 {
		t.Fatal("no changes")
	}
	for _, c := range changes {
		if c.Destructive {
			t.Errorf("installing is destructive: %v", c)
		}
		k := string(c.Kind)
		if !strings.HasPrefix(k, "create-") && !strings.HasPrefix(k, "add-") && !strings.HasPrefix(k, "compile-") {
			t.Errorf("installing changes more than it creates: %v", c)
		}
	}
	for range 5 {
		if again := Diff(kernel, all); !reflect.DeepEqual(again, changes) {
			t.Fatal("the order of the changes is not deterministic")
		}
	}
	removed := Diff(all, kernel)
	for _, c := range removed {
		k := string(c.Kind)
		if !strings.HasPrefix(k, "drop-") {
			t.Errorf("removing changes more than it drops: %v", c)
		}
	}
}

func TestUpgradeExample(t *testing.T) {
	kernel := valid(t, testutil.KernelSchema(t))
	installed := valid(t, testutil.AddPackages(t, kernel.Clone(),
		testutil.Example(t, "TRBASE"), testutil.Example(t, "TRDEMOFIN"), testutil.Example(t, "TRDEMOOTTO")))
	upgraded := installed.Clone()
	upgraded.RemovePackage("TRDEMOOTTO")
	upgraded = valid(t, testutil.AddPackages(t, upgraded, testutil.Example(t, "upgrade/TRDEMOOTTO")))

	changes := Diff(installed, upgraded)
	got := map[plan.ChangeKind]bool{}
	via := false
	for _, c := range changes {
		got[c.Kind] = true
		if c.Destructive {
			t.Errorf("destructive: %v", c)
		}
		if c.Via == "/TRDEMOFIN/COMPANIES" && c.Table == "/TRDEMOFIN/COMPANIES_ARCHIVE" {
			via = true
		}
	}
	for _, k := range []plan.ChangeKind{plan.CreateDomain, plan.AlterDomain, plan.CreateTable, plan.AddColumn, plan.AlterType, plan.AddForeignKey} {
		if !got[k] {
			t.Errorf("missing %s in %v", k, changes)
		}
	}
	if !via {
		t.Errorf("no change of an included column names its structure: %v", changes)
	}
}

func TestNumberRanges(t *testing.T) {
	s := func(change func(*model.NumberRange)) *model.Schema {
		x := schema([]*model.Domain{char("C4", 4), char("C8", 8), typed("I", model.Int4)})
		n := &model.NumberRange{Name: "/TRDIFF/NR", Owner: pkg, Length: 10, Buffering: model.BufferingNone,
			Subobject: model.Some(model.NumberRangeSubobject{Name: "AREA", Domain: model.Some("/TRDIFF/C4")})}
		if change != nil {
			change(n)
		}
		x.NumberRanges[n.Name] = n
		return x
	}
	cases := []struct {
		name        string
		change      func(*model.NumberRange)
		detail      string
		destructive bool
	}{
		{"longer", func(n *model.NumberRange) { n.Length = 12 }, "length 10 -> 12", false},
		{"shorter", func(n *model.NumberRange) { n.Length = 8 }, "length 10 -> 8; removes its intervals in all tenants", true},
		{"subobject removed", func(n *model.NumberRange) { n.Subobject = model.None[model.NumberRangeSubobject]() },
			"subobject AREA removed; removes its intervals in all tenants", true},
		{"subobject type", func(n *model.NumberRange) {
			n.Subobject = model.Some(model.NumberRangeSubobject{Name: "AREA", Domain: model.Some("/TRDIFF/C8")})
		}, "subobject AREA CHAR(4) -> AREA CHAR(8); removes its intervals in all tenants", true},
		{"subobject reference", func(n *model.NumberRange) {
			n.Subobject = model.Some(model.NumberRangeSubobject{Name: "AREA", DataElement: model.Some("/TRDIFF/E")})
		}, "subobject AREA: reference", false},
		{"per fiscal year", func(n *model.NumberRange) { n.PerFiscalYear = true }, "per fiscal year false -> true; removes its intervals in all tenants", true},
		{"buffering", func(n *model.NumberRange) { n.Buffering, n.BlockSize = model.BufferingBuffered, 10 }, "buffering none -> buffered(10)", false},
		{"warning", func(n *model.NumberRange) { n.WarningPercent = 90 }, "warning at 0% -> 90%", false},
		{"texts", func(n *model.NumberRange) { n.Texts = map[string]model.Label{"en": {}} }, "texts", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := s(c.change)
			want.DataElements["/TRDIFF/E"] = &model.DataElement{Name: "/TRDIFF/E", Owner: pkg, Domain: "/TRDIFF/C4"}
			ch := only(t, Diff(s(nil), want), plan.AlterNumberRange)
			if ch.Detail != c.detail || ch.Destructive != c.destructive {
				t.Errorf("got %q destructive %v, want %q %v", ch.Detail, ch.Destructive, c.detail, c.destructive)
			}
		})
	}
	added := s(nil)
	added.NumberRanges["/TRDIFF/NR"].Subobject = model.None[model.NumberRangeSubobject]()
	if ch := only(t, Diff(added, s(nil)), plan.AlterNumberRange); !ch.Destructive || !strings.HasPrefix(ch.Detail, "subobject AREA added") {
		t.Errorf("subobject added: %+v", ch)
	}
	if ch := only(t, Diff(schema(nil), s(nil)), plan.CreateNumberRange); ch.Detail != "10 digits" {
		t.Errorf("create: %+v", ch)
	}
	if ch := only(t, Diff(s(nil), schema(nil)), plan.DropNumberRange); !ch.Destructive {
		t.Errorf("drop: %+v", ch)
	}
	if changes := Diff(s(nil), s(nil)); len(changes) != 0 {
		t.Errorf("same: %v", changes)
	}
}

func TestObjects(t *testing.T) {
	s := func(hash, typ string) *model.Schema {
		x := model.NewSchema()
		x.ObjectTypes["/TRDIFF/TYPE"] = &model.ObjectType{Name: "/TRDIFF/TYPE", Owner: pkg, Content: "json"}
		x.Objects["/TRDIFF/OBJ"] = &model.Object{Name: "/TRDIFF/OBJ", Owner: pkg, Type: typ, Hash: hash}
		return x
	}
	if got := kinds(Diff(model.NewSchema(), s("a", "/TRDIFF/TYPE"))); !slices.Equal(got, []plan.ChangeKind{plan.CreateObjectType, plan.CreateObject}) {
		t.Errorf("create: %v", got)
	}
	if got := kinds(Diff(s("a", "/TRDIFF/TYPE"), model.NewSchema())); !slices.Equal(got, []plan.ChangeKind{plan.DropObjectType, plan.DropObject}) {
		t.Errorf("drop: %v", got)
	}
	if ch := only(t, Diff(s("a", "/TRDIFF/TYPE"), s("b", "/TRDIFF/TYPE")), plan.AlterObject); ch.Detail != "of type /TRDIFF/TYPE" || ch.Destructive {
		t.Errorf("alter: %+v", ch)
	}
	changed := s("a", "/TRDIFF/TYPE")
	changed.ObjectTypes["/TRDIFF/TYPE"].Content = "xml"
	if ch := only(t, Diff(s("a", "/TRDIFF/TYPE"), changed), plan.AlterObjectType); ch.Detail != "content xml" {
		t.Errorf("alter type: %+v", ch)
	}
	if changes := Diff(s("a", "/TRDIFF/TYPE"), s("a", "/TRDIFF/TYPE")); len(changes) != 0 {
		t.Errorf("same: %v", changes)
	}
}
