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

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
)

func TestCLI(t *testing.T) {
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			ex := filepath.Join(testutil.ModuleRoot(t), "examples")
			bos := filepath.Join(testutil.ModuleRoot(t), "testdata", "businessobjects")
			steps := []struct {
				args     []string
				code     int
				contains string
			}{
				{[]string{"list"}, exitError, "run rt init"},
				{[]string{"init"}, exitOK, "Executed"},
				{[]string{"init"}, exitOK, "Nothing to do"},
				{[]string{"install", "--dry-run", filepath.Join(ex, "TRDEMOFIN")}, exitInvalid, "not set up: de"},
				{[]string{"language", "add", "de"}, exitOK, "German"},
				{[]string{"install", "--dry-run", filepath.Join(ex, "TRDEMOFIN")}, exitOK, "Dry run"},
				{[]string{"install", filepath.Join(ex, "TRDEMOOTTO")}, exitInvalid, "requires TRDEMOFIN"},
				{[]string{"install", filepath.Join(testutil.ModuleRoot(t), "kernelpkg", "TRBASE")}, exitInvalid, "TRBASE is a kernel package"},
				{[]string{"natives", "list"}, exitOK, "TRBASE:/TRBASE/HASH.SHA256"},
				{[]string{"install", filepath.Join(ex, "TRDEMOFIN"), filepath.Join(ex, "TRDEMOOTTO")}, exitOK, "Executed"},
				{[]string{"extension-point", "list", "TRDEMOFIN"}, exitOK, "/TRDEMOFIN/COMPANY_CHECKS  TRDEMOFIN  multiple  /TRDEMOFIN/COMPANY_CHECKS  COUNTRY  1"},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS"}, exitOK, "implementation 1: /TRDEMOOTTO/COMPANY_CHECKS (package TRDEMOOTTO, class /TRDEMOOTTO/COMPANY_CHECKS, order 100)"},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS"}, exitOK, `COUNTRY: "DE" "AT"`},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS"}, exitOK, "used by TRDEMOFIN src/COMPANY_BEHAVIOR.class:"},
				{[]string{"business-object", "list"}, exitOK, "/TRDEMOFIN/COMPANY  TRDEMOFIN  application    /TRDEMOFIN/COMPANIES  4         /TRDEMOFIN/COMPANY_BEHAVIOR  TRDEMOOTTO"},
				{[]string{"business-object", "list", "--data-class", "configuration"}, exitOK, "/TRDEMOFIN/COUNTRY"},
				{[]string{"business-object", "list", "--data-class", "nope"}, exitError, "the data class is application, configuration or runtimeConfiguration"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "extended by TRDEMOOTTO, behavior class /TRDEMOOTTO/COMPANY_BEHAVIOR"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "determination /TRDEMOOTTO/RESERVE_ID on save (create)  (TRDEMOOTTO)"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "authorization /TRDEMOOTTO/MARKETPLACE  (TRDEMOOTTO)"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "numbering uuid  (TRDEMOOTTO)"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY", "--json"}, exitOK, `"origin": "TRDEMOOTTO"`},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "entity /TRDEMOFIN/CONTACTS  key (CONTACT_ID)  operations create, update, delete  numbering uuid"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "field CHANGED_AT  TIMESTAMP"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "action BLOCK  instance  parameter /TRDEMOFIN/BLOCK_REASON  result self  modifies true  activity UPDATE"},
				{[]string{"business-object", "show", "/TRDEMOFIN/COMPANY"}, exitOK, "used by TRDEMOFIN src/COMPANY_SERVICE.class:"},
				{[]string{"business-object", "show", "--json", "/TRDEMOFIN/COMPANY"}, exitOK, `"behaviorClass": "/TRDEMOFIN/COMPANY_BEHAVIOR"`},
				{[]string{"business-object", "show", "/TRDEMOFIN/NOPE"}, exitError, "business object /TRDEMOFIN/NOPE"},
				{[]string{"business-object", "list", "NOPE"}, exitError, "NOPE"},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS", "--json"}, exitOK, `"use": "multiple"`},
				{[]string{"extension-point", "show", "/TRDEMOFIN/NOPE"}, exitError, "not found"},
				{[]string{"implementation", "deactivate", "/TRDEMOOTTO/COMPANY_CHECKS"}, exitOK, "Implementation /TRDEMOOTTO/COMPANY_CHECKS deactivated globally."},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS"}, exitOK, "globally: inactive"},
				{[]string{"implementation", "reset", "/TRDEMOOTTO/COMPANY_CHECKS"}, exitOK, "is active again"},
				{[]string{"implementation", "history", "/TRDEMOOTTO/COMPANY_CHECKS"}, exitOK, "cli     reset       /TRDEMOOTTO/COMPANY_CHECKS  -       inactive  -"},
				{[]string{"implementation", "activate", "/TRDEMOOTTO/NOPE"}, exitError, "not found"},
				{[]string{"implementation", "frobnicate"}, exitUsage, ""},
				{[]string{"plan", filepath.Join(ex, "upgrade", "TRDEMOOTTO")}, exitOK, "upgrade TRDEMOOTTO 1.0.0 -> 1.1.0"},
				{[]string{"upgrade", filepath.Join(ex, "upgrade", "TRDEMOOTTO")}, exitOK, "Executed"},
				{[]string{"list"}, exitOK, "TRDEMOOTTO  1.1.0"},
				{[]string{"show", "/TRDEMOFIN/COMPANIES"}, exitOK, "/TRDEMOOTTO/OTTO_ID"},
				{[]string{"show", "/TRDEMOFIN/COMPANY_STATUS"}, exitOK, `value "BLOCKED"`},
				{[]string{"show", "/TRBASE/COUNTRY"}, exitOK, "Länderschlüssel"},
				{[]string{"show", "/TRBASE/NAME"}, exitError, "domain:/TRBASE/NAME or data-element:/TRBASE/NAME"},
				{[]string{"show", "data-element:/TRBASE/NAME"}, exitOK, "used by /TRDEMOFIN/COMPANIES.NAME"},
				{[]string{"show", "TRDEMOFIN"}, exitOK, "required by [TRDEMOOTTO]"},
				{[]string{"show", "NOPE"}, exitError, "not found"},
				{[]string{"check"}, exitOK, "match"},
				{[]string{"show", "/TRDEMOFIN/COMPANY"}, exitError, "names a data-element and an authorization-object"},
				{[]string{"show", "authorization-object:/TRDEMOFIN/COMPANY"}, exitOK, "activity EXPORT: Export"},
				{[]string{"show", "authorization-object:/TRDEMOFIN/COMPANY"}, exitOK, "COUNTRY     /TRBASE/COUNTRY"},
				{[]string{"show", "--json", "authorization-object:/TRDEMOOTTO/MARKETPLACE"}, exitOK, `"code": "SEND"`},
				{[]string{"authorization-objects", "list", "TRDEMOOTTO"}, exitOK, "OTTO marketplace  COUNTRY, ACTIVITY"},
				{[]string{"authorization-objects", "list", "NOPE"}, exitError, "NOPE"},
				{[]string{"activities", "list", "--lang", "de"}, exitOK, "APPROVE     Genehmigen"},
				{[]string{"activities", "list"}, exitOK, "ADMINISTER  Administer"},
				{[]string{"asset", "repos"}, exitOK, "TRDEMOFIN  templates"},
				{[]string{"asset", "repos", "TRBASE"}, exitOK, "Base styles and fonts"},
				{[]string{"asset", "list", "TRDEMOFIN", "templates"}, exitOK, "letter/"},
				{[]string{"asset", "list", "TRDEMOFIN", "templates", "invoice"}, exitOK, "de, en"},
				{[]string{"asset", "show", "TRDEMOFIN", "templates", "invoice/invoice.xsl"}, exitOK, "invoice/invoice_de.xsl"},
				{[]string{"asset", "show", "TRDEMOFIN", "web", "images"}, exitOK, "Folder images"},
				{[]string{"asset", "get", "TRDEMOFIN", "templates", "invoice/invoice.xsl", "--lang", "de", "-o", "-"}, exitOK, "Rechnung"},
				{[]string{"asset", "get", "TRDEMOFIN", "templates", "invoice/invoice.xsl", "--lang", "pl", "-o", "-"}, exitOK, "Invoice"},
				{[]string{"asset", "get", "TRDEMOFIN", "web", "images/logo.png", "-o", filepath.Join(t.TempDir(), "logo.png")}, exitOK, "image/png"},
				{[]string{"asset", "get", "TRDEMOFIN", "web", "nope.png", "-o", "-"}, exitError, "not found"},
				{[]string{"install", filepath.Join(bos, "TRSET"), filepath.Join(bos, "TRSETX")}, exitOK, "Executed"},
				{[]string{"upgrade", filepath.Join(bos, "upgrade", "TRSETX")}, exitOK, "Executed"},
				{[]string{"show", "/TRSETX/SHOPS"}, exitOK, "entity of business object /TRSET/PARTNER"},
				{[]string{"show", "/TRDEMOFIN/PAYMENTS"}, exitOK, "data class application"},
				{[]string{"business-object", "list", "TRSET"}, exitOK, "/TRSET/PARTNER  TRSET    configuration"},
				{[]string{"business-object", "show", "/TRSET/PARTNER"}, exitOK, "authorization for configuration: /TRBASE/CONFIGURATION"},
				{[]string{"business-object", "show", "/TRSET/PARTNER"}, exitOK, "entity /TRSETX/SHOPS"},
				{[]string{"setting", "list"}, exitUsage, `unknown command "setting"`},
				{[]string{"show", "/TRBASE/ADDRESS"}, exitOK, "used by table /TRDEMOFIN/COMPANIES (include)"},
				{[]string{"show", "/TRDEMOFIN/COMPANY_GROUP"}, exitOK, "SEAT"},
				{[]string{"show", "/TRDEMOFIN/COMPANY_ARRAY", "--json"}, exitOK, `"kind": "array-type"`},
				{[]string{"show", "/TRDEMOFIN/COMPANIES_ARCHIVE"}, exitOK, "INCLUDE via /TRBASE/ADDRESS (include /TRDEMOFIN/COMPANIES)"},
				{[]string{"check"}, exitOK, "match"},
				{[]string{"language", "add", "xx"}, exitError, "ISO 639-1"},
				{[]string{"language", "list"}, exitOK, "English"},
				{[]string{"language", "remove", "en"}, exitError, "cannot be removed"},
				{[]string{"tenant", "create", "ACME", "--description", "Acme Corp"}, exitOK, "created"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/INVOICE_RENDERER", "RENDER", `[{"INVOICE_ID":"R-1","COMPANY_ID":"C1","ISSUED_ON":"2026-11-07","NOTE":null,
					"REFERENCE":null,"TOTAL":"10.00","ITEMS":[]}]`, "--tenant", "ACME"}, exitOK, "Rechnung R-1"},
				{[]string{"effects", "list"}, exitOK, "No failed effects."},
				{[]string{"user", "create", "anna", "--tenant", "ACME", "--lang", "de"}, exitOK, "User anna created."},
				{[]string{"user", "list"}, exitOK, "anna  active  de"},
				{[]string{"user", "list"}, exitOK, "LOCKED UNTIL"},
				{[]string{"user", "list", "--json"}, exitOK, `"lockedUntil": null`},
				{[]string{"token", "create", "anna", "--label", "cli", "--expires", "2099-01-01"}, exitOK, "shown only now"},
				{[]string{"token", "list", "anna"}, exitOK, "2099-01-01"},
				{[]string{"user", "lock", "anna"}, exitOK, "locked"},
				{[]string{"user", "unlock", "anna"}, exitOK, "unlocked"},
				{[]string{"user", "tenant", "remove", "anna", "BETA"}, exitError, "not found"},
				{[]string{"http", "list", "TRDEMOFIN"}, exitOK, "/trdemofin"},
				{[]string{"tenant", "list"}, exitOK, "Acme Corp"},
				{[]string{"tenant", "delete", "ACME"}, exitNeedsPermit, "--yes"},
				{[]string{"tenant", "delete", "ACME", "--yes"}, exitOK, "Executed"},
				{[]string{"uninstall", "TRDEMOFIN", "--yes"}, exitError, "required by TRDEMOOTTO"},
				{[]string{"uninstall", "TRDEMOOTTO"}, exitNeedsPermit, "--yes"},
				{[]string{"uninstall", "TRDEMOOTTO", "--yes"}, exitOK, "[DESTRUCTIVE]"},
				{[]string{"log", "--json"}, exitOK, `"operation": "UNINSTALL"`},
				{[]string{"bogus"}, exitUsage, "unknown command"},
			}
			for _, s := range steps {
				var out, errOut bytes.Buffer
				input = strings.NewReader("secret\n")
				code := run(context.Background(), append([]string{"--db", db.DSN}, s.args...), &out, &errOut)
				all := out.String() + errOut.String()
				if code != s.code || !strings.Contains(all, s.contains) {
					t.Fatalf("rt %s: exit %d (want %d), output:\n%s", strings.Join(s.args, " "), code, s.code, all)
				}
			}
		})
	}
}

func TestFmt(t *testing.T) {
	dir := t.TempDir()
	messy := filepath.Join(dir, "src", "A.class")
	if err := os.MkdirAll(filepath.Dir(messy), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(messy, []byte("public class /X/A\n  public constant B:INT4=1\nend\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "src", "BAD.class"), []byte("public class /X/BAD\n  public constant\nend\n"), 0o644)
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"fmt", "--check", dir}, &out, &errOut); code != exitInvalid ||
		!strings.Contains(out.String(), "A.class") || !strings.Contains(errOut.String(), "BAD.class:2:18") {
		t.Fatalf("check: %d %s %s", code, out.String(), errOut.String())
	}
	os.Remove(filepath.Join(dir, "src", "BAD.class"))
	if code := run(context.Background(), []string{"fmt", "--check", dir}, &out, &errOut); code != exitCheck {
		t.Fatalf("check only: %d", code)
	}
	if code := run(context.Background(), []string{"fmt", dir}, &out, &errOut); code != exitOK {
		t.Fatalf("fmt: %d %s", code, errOut.String())
	}
	b, _ := os.ReadFile(messy)
	if string(b) != "public class /X/A\n\n  public constant B: INT4 = 1\n\nend\n" {
		t.Fatalf("formatted: %q", b)
	}
	out.Reset()
	if code := run(context.Background(), []string{"fmt", "--check", dir}, &out, &errOut); code != exitOK || out.Len() != 0 {
		t.Fatalf("canonical: %d %s", code, out.String())
	}
}

func TestBuild(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := filepath.Join(testutil.ModuleRoot(t), "testdata", "lang", "TRLANGFIN")
	if code := run(context.Background(), []string{"build", dir}, &out, &errOut); code != exitOK || !strings.Contains(out.String(), "build of TRLANGFIN succeeded: 2 classes") {
		t.Fatalf("build: %d %s %s", code, out.String(), errOut.String())
	}
	broken := t.TempDir()
	testutil.WriteFile(t, broken, "manifest.json", []byte(`{"id":"TRB","version":"1.0.0","languageVersion":1}`))
	testutil.WriteFile(t, broken, "src/A.class", []byte("public class /TRB/A\n\n  public method M() returns INT4\n    return \"x\"\n  end\n\nend\n"))
	out.Reset()
	errOut.Reset()
	if code := run(context.Background(), []string{"build", broken}, &out, &errOut); code != exitInvalid || !strings.Contains(errOut.String(), "src/A.class:4:12: type:") {
		t.Fatalf("broken build: %d %s %s", code, out.String(), errOut.String())
	}
	out.Reset()
	if code := run(context.Background(), []string{"build", "--json", broken}, &out, &errOut); code != exitInvalid || !strings.Contains(out.String(), `"code": "type"`) {
		t.Fatalf("json: %d %s", code, out.String())
	}
}

func TestDisasm(t *testing.T) {
	dir := filepath.Join(testutil.ModuleRoot(t), "examples", "TRDEMOFIN")
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"disasm", dir, "/TRDEMOFIN/TEMPLATE_RENDERER"}, &out, &errOut); code != exitOK {
		t.Fatalf("disasm: %d %s", code, errOut.String())
	}
	for _, want := range []string{
		"/TRDEMOFIN/TEMPLATE_RENDERER.TEMPLATE (static, 1 parameters, 2 locals)",
		`; src/TEMPLATE_RENDERER.class:6  var templates = /TRBASE/ASSET_REPOSITORY.OPEN("TRDEMOFIN", "templates")`,
		`; "templates"`,
		"; /TRBASE/ASSET_REPOSITORY.OPEN",
		"; /TRBASE/ASSET_REPOSITORY.GET_IN_LANGUAGE",
		"; /TRBASE/XSLT_STYLESHEET.COMPILE",
		"/TRDEMOFIN/TEMPLATE_RENDERER.RENDER_ALL (static, 2 parameters,",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "/TRDEMOFIN/COMPANY_SERVICE") {
		t.Error("the listing has functions of other classes")
	}
	out.Reset()
	if code := run(context.Background(), []string{"disasm", dir, "/TRDEMOFIN/COMPANY_SERVICE.BLOCK_COUNTRY"}, &out, &errOut); code != exitOK || !strings.Contains(out.String(), "; select /TRDEMOFIN/COMPANIES") ||
		!strings.Contains(out.String(), "ENTITY 21") || !strings.Contains(out.String(), "; business object /TRDEMOFIN/COMPANY") {
		t.Errorf("database statement: %d %s", code, out.String())
	}
	errOut.Reset()
	if code := run(context.Background(), []string{"disasm", dir, "/TRDEMOFIN/NOPE"}, &out, &errOut); code != exitError || !strings.Contains(errOut.String(), "package TRDEMOFIN has no function /TRDEMOFIN/NOPE") {
		t.Errorf("unknown name: %d %s", code, errOut.String())
	}
}

func TestLanguageCommands(t *testing.T) {
	dir := filepath.Join(testutil.ModuleRoot(t), "examples", "TRDEMOORDER")
	for _, s := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"fmt", "--check", dir}, exitOK, ""},
		{[]string{"build", dir}, exitOK, "include /TRDEMOORDER/AUDIT does not exist and is skipped"},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), s.args, &out, &errOut)
		all := out.String() + errOut.String()
		if code != s.code || !strings.Contains(all, s.contains) {
			t.Errorf("rt %s: exit %d (want %d):\n%s", strings.Join(s.args, " "), code, s.code, all)
		}
	}
	// The kernel installs the package and runs its code for a tenant.
	db := testutil.Databases(t)[0]
	var out, errOut bytes.Buffer
	if code := run(context.Background(), []string{"--db", db.DSN, "init"}, &out, &errOut); code != exitOK {
		t.Fatalf("init: %s", errOut.String())
	}
	if code := run(context.Background(), []string{"--db", db.DSN, "language", "add", "de"}, &out, &errOut); code != exitOK {
		t.Fatalf("language: %s", errOut.String())
	}
	if code := run(context.Background(), []string{"--db", db.DSN, "install", dir}, &out, &errOut); code != exitOK || !strings.Contains(out.String(), "/TRDEMOORDER/ORDERS") {
		t.Fatalf("install: %d %s %s", code, out.String(), errOut.String())
	}
	if code := run(context.Background(), []string{"--db", db.DSN, "tenant", "create", "ACME"}, &out, &errOut); code != exitOK {
		t.Fatalf("tenant: %s", errOut.String())
	}
	for _, s := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"test", dir}, exitOK, "3 tests, 3 passed, 0 failed"},
		{[]string{"test", "TRDEMOORDER"}, exitOK, "3 tests, 3 passed, 0 failed"},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE_ALL", `[[{"ID":"A1","AMOUNT":"1500.00","NOTE":"","PAID":false}]]`, "--tenant", "ACME"}, exitOK, `"A1": "HIGH"`},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "TO_ROWS", `[[{"ID":"A1","AMOUNT":"1","NOTE":"","PAID":false}]]`, "--tenant", "ACME"}, exitOK, `"NOTE": "",
    "COUPON": null`},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE_ALL", `[[{"ID":"A3","AMOUNT":"-1","PAID":false}]]`, "--tenant", "ACME"}, exitError, "/TRDEMOORDER/CHECKS included from src/ORDER_RATING.class"},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE", "--tenant", "ACME"}, exitError, "no public static method RATE"},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE_ALL", `[[{"ID":"","AMOUNT":"1","PAID":false}]]`, "--tenant", "ACME"}, exitError, "does not allow the empty string"},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE_ALL", "[[]]"}, exitUsage, "--tenant"},
		{[]string{"run", "TRDEMOORDER", "/TRDEMOORDER/ORDER_RATING", "RATE_ALL", "[[]]", "--tenant", "NOBODY"}, exitError, "tenant NOBODY not found"},
		{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/X", "Y", "--tenant", "ACME"}, exitError, "package TRDEMOFIN not found"},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), append([]string{"--db", db.DSN}, s.args...), &out, &errOut)
		all := out.String() + errOut.String()
		if code != s.code || !strings.Contains(all, s.contains) {
			t.Errorf("rt %s: exit %d (want %d):\n%s", strings.Join(s.args, " "), code, s.code, all)
		}
	}
}

func TestRoleCommands(t *testing.T) {
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			ex := filepath.Join(testutil.ModuleRoot(t), "examples")
			dir := t.TempDir()
			local := filepath.Join(dir, "ops.json")
			testutil.WriteFile(t, dir, "ops.json", []byte(`{ "name": "/LOCAL/OPS", "texts": { "en": { "label": "Operations" } },
				"roles": ["/TRDEMOFIN/COMPANY_CLERK", "/TRDEMOOTTO/SYNC_OPERATOR"] }`))
			testutil.WriteFile(t, dir, "all.json", []byte(`{ "name": "/LOCAL/ALL", "texts": { "en": { "label": "All" } },
				"authorizations": [{ "object": "/TRDEMOFIN/COMPANY", "fields": { "COMPANY_ID": [{ "pattern": "*" }], "COUNTRY": [{ "pattern": "*" }], "ACTIVITY": [{ "pattern": "*" }] } }] }`))
			steps := []struct {
				args     []string
				code     int
				contains string
			}{
				{[]string{"init", "--admin", "root", "--tenant", "ACME"}, exitOK, "User root created with all authorizations in tenant ACME"},
				{[]string{"language", "add", "de"}, exitOK, "German"},
				{[]string{"install", filepath.Join(ex, "TRDEMOFIN"), filepath.Join(ex, "TRDEMOOTTO")}, exitOK, "create-role /TRDEMOFIN/COMPANY_CLERK"},
				{[]string{"user", "create", "anna", "--tenant", "ACME"}, exitOK, "created"},
				{[]string{"role", "list"}, exitOK, "/TRDEMOOTTO/SYNC_OPERATOR  TRDEMOOTTO  single"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/ORDER_INTAKE", "FIND", `["X"]`, "--tenant", "ACME", "--user", "anna"}, exitOK, "null"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/ORDER_INTAKE", "FIND", `["X"]`, "--tenant", "ACME", "--user", "nobody"}, exitError, "user nobody not found"},
				{[]string{"tenant", "create", "BETA"}, exitOK, "BETA"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/ORDER_INTAKE", "FIND", `["X"]`, "--tenant", "BETA", "--user", "anna"}, exitUsage, "does not work in tenant BETA"},
				{[]string{"role", "show", "/RT/ALL_AUTHORIZATIONS"}, exitOK, "objects and activities installed later are included"},
				{[]string{"role", "delete", "/RT/ALL_AUTHORIZATIONS"}, exitError, "is a role of the kernel; it cannot change"},
				{[]string{"role", "show", "/TRDEMOFIN/COMPANY_CLERK"}, exitOK, `COUNTRY      "DE" "AT" "PL".."SK"`},
				{[]string{"role", "show", "/TRDEMOFIN/COMPANY_ADMIN"}, exitOK, "note: * on ACTIVITY includes activities the object allows later"},
				{[]string{"role", "import", local}, exitOK, "Role /LOCAL/OPS saved."},
				{[]string{"role", "create", filepath.Join(dir, "all.json")}, exitOK, "grants * on ACTIVITY of /TRDEMOFIN/COMPANY"},
				{[]string{"role", "create", local}, exitError, "exists already"},
				{[]string{"role", "show", "--json", "/LOCAL/OPS"}, exitOK, `"role": "/TRDEMOOTTO/SYNC_OPERATOR"`},
				{[]string{"role", "list", "--package", "LOCAL"}, exitOK, "/LOCAL/OPS  LOCAL    composite"},
				{[]string{"role", "assign", "anna", "/LOCAL/OPS", "--tenant", "ACME", "--from", "2026-01-01"}, exitOK, "Role /LOCAL/OPS assigned to anna"},
				{[]string{"role", "assign", "anna", "/LOCAL/OPS", "--tenant", "ACME", "--to", "2026-03-01"}, exitOK, "overlaps (2026-01-01 to open)"},
				{[]string{"role", "assign", "anna", "/LOCAL/OPS", "--tenant", "BETA"}, exitError, "does not work in tenant BETA"},
				{[]string{"user", "roles", "anna"}, exitOK, "(overlaps)"},
				{[]string{"user", "authorizations", "anna", "--tenant", "ACME", "--date", "2026-02-01"}, exitOK, "from /TRDEMOOTTO/SYNC_OPERATOR in /LOCAL/OPS"},
				{[]string{"user", "authorizations", "anna", "--tenant", "ACME", "--date", "2026-02-01"}, exitOK, `COUNTRY      "AT" "CH" D*`},
				{[]string{"user", "authorizations", "root", "--tenant", "ACME"}, exitOK, "ALL AUTHORIZATIONS from /RT/ALL_AUTHORIZATIONS"},
				{[]string{"user", "authorizations", "--json", "anna", "--tenant", "ACME", "--date", "2025-12-01"}, exitOK, `"/TRDEMOFIN/COMPANY": {`},
				{[]string{"install", filepath.Join(testutil.ModuleRoot(t), "testdata", "lang", "auth", "TRAUTH")}, exitOK, "compile-package TRAUTH"},
				{[]string{"run", "TRAUTH", "/TRAUTH/CHECKS", "UPDATE_COMPANY", `["C1", "AT"]`, "--tenant", "ACME", "--user", "anna"}, exitOK, "updated C1"},
				{[]string{"run", "TRAUTH", "/TRAUTH/CHECKS", "UPDATE_COMPANY", `["C1", "FR"]`, "--tenant", "ACME", "--user", "anna"}, exitNotAuthorized,
					`check: /TRDEMOFIN/COMPANY ACTIVITY="UPDATE" COMPANY_ID="C1" COUNTRY="FR"`},
				{[]string{"run", "TRAUTH", "/TRAUTH/CHECKS", "UPDATE_COMPANY", `["C1", "AT"]`, "--tenant", "ACME"}, exitNotAuthorized, "--user"},
				{[]string{"user", "last-failed-check", "anna", "--tenant", "ACME"}, exitOK, `values: ACTIVITY="UPDATE" COMPANY_ID="C1" COUNTRY="FR"`},
				{[]string{"user", "last-failed-check", "anna", "--tenant", "ACME"}, exitOK, "place:  /TRAUTH/CHECKS.UPDATE_COMPANY (package TRAUTH, line 6)"},
				{[]string{"user", "last-failed-check", "anna", "--tenant", "ACME"}, exitOK, `COUNTRY      "AT" "DE" "PL".."SK"`},
				{[]string{"user", "last-failed-check", "root", "--tenant", "ACME"}, exitError, "not found"},
				{[]string{"trace", "authorizations", "start", "anna", "--tenant", "ACME", "--max", "5"}, exitOK, "Tracing the authorization checks of anna in ACME"},
				{[]string{"run", "TRAUTH", "/TRAUTH/CHECKS", "CAN", `["FR", "READ"]`, "--tenant", "ACME", "--user", "anna"}, exitOK, "false"},
				{[]string{"trace", "authorizations", "show", "anna"}, exitOK, "expression  /TRDEMOFIN/COMPANY  denied"},
				{[]string{"trace", "authorizations", "show", "anna"}, exitOK, `ACTIVITY="READ" COMPANY_ID=any COUNTRY="FR"`},
				{[]string{"trace", "authorizations", "stop", "anna"}, exitOK, "Trace of anna stopped."},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/COMPANY_SERVICE", "ADD_COUNTRY", `["DE", "Germany"]`, "--tenant", "ACME", "--user", "root"}, exitOK, "null"},
				// The business object /TRDEMOFIN/COMPANY checks the creation; anna
				// may only update companies.
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/COMPANY_SERVICE", "CREATE", `["C9", "Neu", "DE"]`, "--tenant", "ACME", "--user", "anna"}, exitError, "NOT_AUTHORIZED"},
				{[]string{"trace", "extension-points", "start", "root", "--tenant", "ACME"}, exitOK, "Tracing the extension points that root runs in ACME"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/COMPANY_SERVICE", "CREATE", `["C9", "Neu", "DE"]`, "--tenant", "ACME", "--user", "root"}, exitOK, `"STATUS": "BLOCKED"`},
				{[]string{"trace", "extension-points", "show", "root"}, exitOK, "/TRDEMOFIN/COMPANY_CHECKS  COUNTRY=\"DE\""},
				{[]string{"trace", "extension-points", "show", "root"}, exitOK, "/TRDEMOOTTO/COMPANY_CHECKS: selected"},
				{[]string{"trace", "extension-points", "stop", "root"}, exitOK, "Trace of root stopped."},
				{[]string{"implementation", "deactivate", "/TRDEMOOTTO/COMPANY_CHECKS", "--tenant", "ACME"}, exitOK, "deactivated in tenant ACME"},
				{[]string{"run", "TRDEMOFIN", "/TRDEMOFIN/COMPANY_SERVICE", "CREATE", `["C10", "Neu", "DE"]`, "--tenant", "ACME", "--user", "root"}, exitOK, `"STATUS": "ACTIVE"`},
				{[]string{"extension-point", "show", "/TRDEMOFIN/COMPANY_CHECKS"}, exitOK, "in tenant ACME: inactive"},
				{[]string{"trace", "authorizations", "show", "anna"}, exitOK, "No trace of anna runs."},
				{[]string{"show", "authorization-object:/TRDEMOFIN/COMPANY"}, exitOK, "Used in code:\n  TRAUTH src/CHECKS.class:6\n"},
				{[]string{"role", "export", "/TRDEMOFIN/COMPANY_CLERK"}, exitOK, `"from": "PL"`},
				{[]string{"role", "delete", "/TRDEMOFIN/COMPANY_CLERK"}, exitError, "package roles change with their package"},
				{[]string{"role", "delete", "/LOCAL/OPS"}, exitNeedsPermit, "--yes"},
				{[]string{"role", "delete", "/LOCAL/OPS", "--yes"}, exitOK, "deleted"},
				{[]string{"role", "history", "--user", "anna"}, exitOK, "assignment-removed  /LOCAL/OPS"},
				{[]string{"role", "history", "/RT/ALL_AUTHORIZATIONS"}, exitOK, "cli  assign"},
			}
			for _, s := range steps {
				var out, errOut bytes.Buffer
				input = strings.NewReader("secret\n")
				code := run(context.Background(), append([]string{"--db", db.DSN}, s.args...), &out, &errOut)
				all := out.String() + errOut.String()
				if code != s.code || !strings.Contains(all, s.contains) {
					t.Fatalf("rt %s: exit %d (want %d), output:\n%s", strings.Join(s.args, " "), code, s.code, all)
				}
			}
		})
	}
}

// TestInitWithAdmin creates the first user with all authorizations from the
// environment and on a terminal, and checks the users with the role.
func TestInitWithAdmin(t *testing.T) {
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			runCLI := func(stdin string, args ...string) (int, string) {
				var out, errOut bytes.Buffer
				input = strings.NewReader(stdin)
				code := run(context.Background(), append([]string{"--db", db.DSN}, args...), &out, &errOut)
				return code, out.String() + errOut.String()
			}
			t.Setenv("RT_ADMIN_USER", "root")
			t.Setenv("RT_ADMIN_TENANT", "MAIN")
			t.Setenv("RT_ADMIN_PASSWORD", "secret")
			if code, out := runCLI("", "init"); code != exitOK || !strings.Contains(out, "Tenant MAIN created.") || !strings.Contains(out, "User root created with all authorizations in tenant MAIN") {
				t.Fatalf("init from the environment: %d %s", code, out)
			}
			if code, out := runCLI("", "check"); code != exitOK || !strings.Contains(out, "root  MAIN  active  open to open  effective") || strings.Contains(out, "warning") {
				t.Errorf("check: %d %s", code, out)
			}
			code, out := runCLI("", "user", "roles", "root")
			id := ""
			for _, f := range strings.Fields(out) {
				if strings.Count(f, "-") == 4 {
					id = f
				}
			}
			if code != exitOK || id == "" {
				t.Fatalf("roles: %d %s", code, out)
			}
			if code, out := runCLI("", "role", "unassign", id); code != exitNeedsPermit || !strings.Contains(out, "the last user with /RT/ALL_AUTHORIZATIONS") {
				t.Errorf("unassign the last: %d %s", code, out)
			}
			if code, out := runCLI("", "user", "lock", "root"); code != exitNeedsPermit {
				t.Errorf("lock the last: %d %s", code, out)
			}
			if code, out := runCLI("", "role", "unassign", id, "--yes"); code != exitOK {
				t.Fatalf("unassign with --yes: %d %s", code, out)
			}
			if code, out := runCLI("", "check", "--json"); code != exitOK || !strings.Contains(out, `"warnings": [`) || !strings.Contains(out, "no active user has /RT/ALL_AUTHORIZATIONS") {
				t.Errorf("check without holder: %d %s", code, out)
			}
			if code, out := runCLI("", "role", "history", "/RT/ALL_AUTHORIZATIONS"); code != exitOK || !strings.Contains(out, "cli  unassign") {
				t.Errorf("history: %d %s", code, out)
			}
		})
	}
	// On a terminal of a new database, rt init asks.
	t.Run("terminal", func(t *testing.T) {
		old := terminal
		terminal = func() bool { return true }
		defer func() { terminal = old }()
		var out, errOut bytes.Buffer
		input = strings.NewReader("y\nadmin\nsecret\nFIRST\n")
		dsn := "sqlite:" + filepath.Join(t.TempDir(), "rt.db")
		if code := run(context.Background(), []string{"--db", dsn, "init"}, &out, &errOut); code != exitOK ||
			!strings.Contains(out.String(), "Create a first user with all authorizations? [y/N]") || !strings.Contains(out.String(), "User admin created with all authorizations in tenant FIRST") {
			t.Fatalf("interactive init: %d %s %s", code, out.String(), errOut.String())
		}
		out.Reset()
		input = strings.NewReader("n\n")
		if code := run(context.Background(), []string{"--db", dsn, "init"}, &out, &errOut); code != exitOK || strings.Contains(out.String(), "Create a first user") {
			t.Errorf("init with a user already: %d %s", code, out.String())
		}
	})
}

func TestObjectCommands(t *testing.T) {
	db := testutil.Databases(t)[0]
	ex := filepath.Join(testutil.ModuleRoot(t), "examples")
	objs := filepath.Join(testutil.ModuleRoot(t), "testdata", "objects")
	for _, s := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"init"}, exitOK, "Executed"},
		{[]string{"language", "add", "de"}, exitOK, "German"},
		{[]string{"install", filepath.Join(ex, "TRDEMOFIN"), filepath.Join(ex, "TRDEMOOTTO")}, exitOK, "Executed"},
		{[]string{"install", filepath.Join(objs, "TRDEF"), filepath.Join(objs, "TRUSE")}, exitOK, "create-object /TRUSE/NOTES"},
		{[]string{"object-type", "list"}, exitOK, "/TRDEF/VIEW  TRDEF    /TRDEF/VIEW  /TRDEF/VIEW_BEHAVIOR  2        View"},
		{[]string{"object-type", "show", "/TRDEF/VIEW"}, exitOK, "COLUMNS"},
		{[]string{"object-type", "schema", "/TRDEF/VIEW"}, exitOK, `"additionalProperties": false`},
		{[]string{"object", "list", "/TRDEF/VIEW"}, exitOK, "/TRUSE/NOTES"},
		{[]string{"object", "list", "/TRDEF/NOPE"}, exitError, "object type /TRDEF/NOPE"},
		{[]string{"object", "show", "/TRUSE/COMPANIES"}, exitOK, "refers to field /TRDEMOFIN/COMPANIES /TRDEMOOTTO/OTTO_ID at /GROUPS/0/FIELDS/1/FIELD"},
		{[]string{"show", "/TRUSE/NOTES"}, exitOK, "Object /TRUSE/NOTES of type /TRDEF/VIEW"},
		{[]string{"show", "/TRDEMOFIN/COMPANIES"}, exitOK, "used by object /TRUSE/COMPANIES of package TRUSE at /ENTITY (entity)"},
		{[]string{"show", "/TRDEF/VIEW"}, exitError, "ambiguous"},
		{[]string{"show", "object-type:/TRDEF/VIEW"}, exitOK, "used by object /TRUSE/NOTES of package TRUSE at /NEXT (object)"},
		{[]string{"service", "show", "/TRUSE/VIEWS"}, exitOK, "Views"},
		{[]string{"service", "metadata", "/TRUSE/VIEWS"}, exitOK, `<EntitySet Name="Views" EntityType="TRUSE.TRDEF_VIEW"`},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), append([]string{"--db", db.DSN}, s.args...), &out, &errOut)
		all := out.String() + errOut.String()
		if code != s.code || !strings.Contains(all, s.contains) {
			t.Errorf("rt %s: exit %d (want %d):\n%s", strings.Join(s.args, " "), code, s.code, all)
		}
	}
}

func TestNumberRangeCommands(t *testing.T) {
	db := testutil.Databases(t)[0]
	trnum := filepath.Join(testutil.ModuleRoot(t), "testdata", "numberranges", "TRNUM")
	for _, s := range []struct {
		args     []string
		code     int
		contains string
	}{
		{[]string{"init"}, exitOK, "Executed"},
		{[]string{"install", trnum}, exitOK, "create-number-range /TRNUM/DOCUMENT"},
		{[]string{"tenant", "create", "ACME"}, exitOK, "ACME"},
		{[]string{"number-range", "list"}, exitOK, "/TRNUM/PARTNER   TRNUM    6       -          false  blocks of 5  Partners"},
		{[]string{"show", "/TRNUM/DOCUMENT"}, exitOK, "used by TRNUM src/NUMBERS.class:5"},
		{[]string{"number-range", "interval", "add", "/TRNUM/TICKET", "01", "--tenant", "ACME", "--from", "1", "--to", "50"}, exitOK, "Interval 01 of /TRNUM/TICKET added"},
		{[]string{"number-range", "interval", "add", "/TRNUM/TICKET", "02", "--tenant", "ACME", "--from", "50", "--to", "60"}, exitInvalid, "overlaps with interval 01"},
		{[]string{"run", "TRNUM", "/TRNUM/NUMBERS", "TICKETS", "[2]", "--tenant", "ACME"}, exitOK, `"0002"`},
		{[]string{"number-range", "interval", "list", "/TRNUM/TICKET", "--tenant", "ACME"}, exitOK, "01        <null>     -     0001  0050  0002     4%    internal"},
		{[]string{"number-range", "interval", "change", "/TRNUM/TICKET", "01", "--tenant", "ACME", "--from", "1", "--to", "50", "--current", "1"}, exitNeedsPermit, "--yes"},
		{[]string{"number-range", "interval", "change", "/TRNUM/TICKET", "01", "--tenant", "ACME", "--from", "1", "--to", "50", "--current", "1", "--yes"}, exitOK, "changed"},
		{[]string{"number-range", "interval", "delete", "/TRNUM/TICKET", "01", "--tenant", "ACME", "--yes"}, exitOK, "deleted"},
		{[]string{"number-range", "history", "/TRNUM/TICKET", "--tenant", "ACME", "--json"}, exitOK, `"kind": "delete"`},
	} {
		var out, errOut bytes.Buffer
		code := run(context.Background(), append([]string{"--db", db.DSN}, s.args...), &out, &errOut)
		all := out.String() + errOut.String()
		if code != s.code || !strings.Contains(all, s.contains) {
			t.Errorf("rt %s: exit %d (want %d):\n%s", strings.Join(s.args, " "), code, s.code, all)
		}
	}
}

// TestServeDebugFlags: invalid flags of the debug endpoints fail as usage
// errors before the database opens. It sets $RT_DEBUG_TOKEN, so it does
// not run in parallel.
func TestServeDebugFlags(t *testing.T) {
	cases := []struct {
		token    string
		args     []string
		contains string
	}{
		{"", []string{"serve", "--pprof"}, "the debug endpoints need a debug address"},
		{"", []string{"serve", "--debug-addr", "0.0.0.0:0", "--metrics"}, "is not a loopback address and needs a token"},
		{"short", []string{"serve", "--debug-addr", "127.0.0.1:0", "--pprof"}, "at least 16 characters"},
		{"", []string{"serve", "--debug-addr", "127.0.0.1:0"}, "needs pprof or metrics"},
	}
	for _, c := range cases {
		t.Setenv("RT_DEBUG_TOKEN", c.token)
		t.Setenv("RT_DATABASE", "")
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), c.args, &stdout, &stderr)
		if code != exitUsage || !strings.Contains(stderr.String(), c.contains) {
			t.Errorf("%v: %d %s", c.args, code, stderr.String())
		}
		if strings.Contains(stderr.String(), "no database") {
			t.Errorf("%v: validated after the database: %s", c.args, stderr.String())
		}
	}
}
