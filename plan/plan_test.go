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

package plan

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/model"
)

func TestChangeObjectAndString(t *testing.T) {
	cases := []struct {
		c      Change
		object string
		text   string
	}{
		{Change{Kind: CreateDomain, Name: "/T/D", Detail: "CHAR(5)"}, "/T/D", "create-domain /T/D (CHAR(5))"},
		{Change{Kind: CreateTable, Table: "/T/A"}, "/T/A", "create-table /T/A"},
		{Change{Kind: AddColumn, Table: "/T/A", Column: "X", Detail: "INT4", Via: "/T/S"}, "/T/A.X", "add-column /T/A.X (INT4) via /T/S"},
		{Change{Kind: AddForeignKey, Table: "/T/A", Name: "FK"}, "/T/A.FK", "add-foreign-key /T/A.FK"},
		{Change{Kind: AddAssetRepository, Package: "T", Repository: "web"}, "package T, repository web", "add-asset-repository package T, repository web"},
		{Change{Kind: AddAsset, Package: "T", Repository: "web", Path: "a/b"}, "package T, repository web, path a/b",
			"add-asset package T, repository web, path a/b"},
		{Change{Kind: AddAssetVariant, Package: "T", Repository: "web", Path: "a", Language: "de", Detail: "3 bytes"},
			"package T, repository web, path a, language de", "add-asset-variant package T, repository web, path a, language de (3 bytes)"},
		{Change{Kind: CompilePackage}, "", "compile-package "},
	}
	for _, c := range cases {
		if got := c.c.Object(); got != c.object {
			t.Errorf("Object = %q, want %q", got, c.object)
		}
		if got := c.c.String(); got != c.text {
			t.Errorf("String = %q, want %q", got, c.text)
		}
	}
}

func TestPhysical(t *testing.T) {
	physical := []ChangeKind{CreateTable, DropTable, RecreateTable, AddColumn, DropColumn, AlterType, AlterValues, SetNotNull,
		DropNotNull, SetDefault, AlterPrimaryKey, AddForeignKey, DropForeignKey, DeleteRows}
	for _, k := range physical {
		if !k.Physical() {
			t.Errorf("%s is not physical", k)
		}
	}
	for _, k := range []ChangeKind{CreateDomain, AlterDomain, DropDomain, AlterDataClass, CreateDataElement, AlterFieldReference,
		CreateStructure, CompilePackage, AddAsset, CreateRole, CreateService, CreateNumberRange, CreateObject, ObjectMessage,
		CreateBusinessObject, AddBusinessObjectExtension, CreateExtensionPoint, CreateAuthorizationObject, IncompleteAuthorization} {
		if k.Physical() {
			t.Errorf("%s is physical", k)
		}
	}
}

func samplePlan() *Plan {
	return &Plan{
		Operation: Upgrade, Dialect: "sqlite",
		Packages: []PackageChange{{ID: "TRA", From: model.Some("1.0.0"), To: model.Some("1.1.0")}},
		Changes: []Change{
			{Kind: CreateTable, Table: "/TRA/T"},
			{Kind: DropColumn, Table: "/TRA/U", Column: "X", Destructive: true},
			{Kind: AlterDataClass, Table: "/TRA/U", Notice: true, Detail: "application -> configuration"},
			{Kind: DropTable, Table: "/TRA/V", Destructive: true},
		},
		Steps: []Step{
			{Description: "create-table /TRA/T", Statements: []string{"CREATE TABLE a", "CREATE INDEX b"}},
			{Description: "drop-column /TRA/U.X", Destructive: true, Statements: []string{"ALTER TABLE u DROP COLUMN x"}},
		},
	}
}

func TestPlanQueries(t *testing.T) {
	p := samplePlan()
	if d := p.Destructive(); len(d) != 2 || d[0].Kind != DropColumn || d[1].Kind != DropTable {
		t.Errorf("Destructive = %v", d)
	}
	if n := p.Notices(); len(n) != 1 || n[0].Kind != AlterDataClass {
		t.Errorf("Notices = %v", n)
	}
	if s := p.Statements(); !slices.Equal(s, []string{"CREATE TABLE a", "CREATE INDEX b", "ALTER TABLE u DROP COLUMN x"}) {
		t.Errorf("Statements = %v", s)
	}
	want := "-- create-table /TRA/T\nCREATE TABLE a;\nCREATE INDEX b;\n\n-- drop-column /TRA/U.X [DESTRUCTIVE]\nALTER TABLE u DROP COLUMN x;\n\n"
	if got := p.SQL(); got != want {
		t.Errorf("SQL =\n%s\nwant\n%s", got, want)
	}
	empty := &Plan{Operation: Install, Dialect: "postgres"}
	if empty.SQL() != "" || empty.Statements() != nil || empty.Destructive() != nil || empty.Notices() != nil {
		t.Error("empty plan")
	}
}

func TestSummary(t *testing.T) {
	cases := []struct {
		p    Plan
		want string
	}{
		{Plan{Operation: Install, Dialect: "sqlite", Packages: []PackageChange{{ID: "TRA", To: model.Some("1.0.0")}, {ID: "TRB", To: model.Some("2.0.0")}}},
			"install TRA 1.0.0, TRB 2.0.0 (sqlite)"},
		{Plan{Operation: Upgrade, Dialect: "postgres", Packages: []PackageChange{{ID: "TRA", From: model.Some("1.0.0"), To: model.Some("1.1.0")}}},
			"upgrade TRA 1.0.0 -> 1.1.0 (postgres)"},
		{Plan{Operation: Uninstall, Dialect: "sqlite", Packages: []PackageChange{{ID: "TRA", From: model.Some("1.0.0")}}},
			"uninstall TRA 1.0.0 (sqlite)"},
		{Plan{Operation: TenantDelete, Dialect: "sqlite", Target: model.Some("ACME")}, "tenant-delete ACME (sqlite)"},
		{Plan{Operation: Migrate, Dialect: "sqlite"}, "migrate  (sqlite)"},
	}
	for _, c := range cases {
		if got := c.p.Summary(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

func TestText(t *testing.T) {
	got := samplePlan().Text()
	for _, want := range []string{
		"Plan: upgrade TRA 1.0.0 -> 1.1.0 (sqlite)\n\nChanges:\n",
		"    create-table /TRA/T\n",
		"  ! drop-column /TRA/U.X  [DESTRUCTIVE]\n",
		"  ~ alter-data-class /TRA/U (application -> configuration)  [DATA CLASS]\n",
		"\n2 destructive change(s).\n",
		"\n1 data class change(s).\n",
		"\nStatements:\n  -- create-table /TRA/T\n  CREATE TABLE a;\n  CREATE INDEX b;\n\n  -- drop-column /TRA/U.X [DESTRUCTIVE]\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}

	empty := (&Plan{Operation: Migrate, Dialect: "postgres"}).Text()
	want := "Plan: migrate  (postgres)\n\nChanges:\n  (none)\n\nStatements:\n  (none)\n\n"
	if empty != want {
		t.Errorf("empty plan:\n%q\nwant\n%q", empty, want)
	}
	if strings.Contains(empty, "destructive") || strings.Contains(empty, "data class") {
		t.Error("counts in an empty plan")
	}

	src := &Plan{Operation: Install, Dialect: "sqlite", Packages: []PackageChange{
		{ID: "TRA", To: model.Some("1.0.0"), Source: &PackageSource{Kind: "asset", Address: "github.com/x/y", Tag: "v1.0.0", Commit: "abc", Asset: "a.zip", SHA256: "f00"}},
		{ID: "TRB", To: model.Some("1.0.0")},
	}}
	text := src.Text()
	if !strings.Contains(text, "\n\nSources:\n  TRA 1.0.0 from github.com/x/y, tag v1.0.0, commit abc, asset a.zip, sha256 f00\n\nChanges:\n") {
		t.Errorf("sources:\n%s", text)
	}
	if strings.Count(text, "Sources:") != 1 || strings.Contains(text, "TRB 1.0.0 from") {
		t.Errorf("sources:\n%s", text)
	}
}

func TestPackageSourceString(t *testing.T) {
	cases := []struct {
		s    PackageSource
		want string
	}{
		{PackageSource{Address: "github.com/x/y", Tag: "v1", Commit: "c", Asset: "p.zip", SHA256: "s"},
			"github.com/x/y, tag v1, commit c, asset p.zip, sha256 s"},
		{PackageSource{Address: "github.com/x/y", Commit: "c", SHA256: "s"}, "github.com/x/y, commit c, source archive, sha256 s"},
		{PackageSource{Address: "github.com/x/y", Commit: "c", SHA256: "s", Dependency: "TRA"},
			"github.com/x/y, commit c, source archive, sha256 s, required by TRA"},
	}
	for _, c := range cases {
		if got := c.s.String(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// TestJSON checks that absent values are written as null and that the
// empty string stays a value.
func TestJSON(t *testing.T) {
	p := &Plan{Operation: Install, Dialect: "sqlite", Packages: []PackageChange{{ID: "TRA", To: model.Some("1.0.0")}}}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if v, ok := m["target"]; !ok || v != nil {
		t.Errorf("target = %#v in %s", v, b)
	}
	pc := m["packages"].([]any)[0].(map[string]any)
	if v, ok := pc["from"]; !ok || v != nil {
		t.Errorf("from = %#v", v)
	}
	if pc["to"] != "1.0.0" {
		t.Errorf("to = %#v", pc["to"])
	}
	if _, ok := pc["source"]; ok {
		t.Error("source without value is written")
	}
	if m["changes"] != nil || m["steps"] != nil {
		t.Errorf("changes/steps: %s", b)
	}

	p.Target = model.Some("")
	p.Packages[0].From = model.Some("")
	b, _ = json.Marshal(p)
	if !strings.Contains(string(b), `"target":""`) || !strings.Contains(string(b), `"from":""`) {
		t.Errorf("empty strings: %s", b)
	}
	var back Plan
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if v, ok := back.Target.Get(); !ok || v != "" {
		t.Errorf("target read back as %v", back.Target)
	}
	if v, ok := back.Packages[0].From.Get(); !ok || v != "" {
		t.Errorf("from read back as %v", back.Packages[0].From)
	}
	b, _ = json.Marshal(Change{Kind: AddColumn, Table: "/T/A", Column: "X"})
	if string(b) != `{"kind":"add-column","table":"/T/A","column":"X","destructive":false}` {
		t.Errorf("change: %s", b)
	}
}
