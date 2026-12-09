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
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/kernel"
	"github.com/tim-riep/go-runtime/lang/syntax"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/vm"
)

// recreateAPI deletes instances and creates them again with the same key
// in one transaction, for companies of TRDEMOFIN and items of TRODATA.
const recreateAPI = `# Deletes and creates again instances of companies and items.
public class /TRAGAIN/API

  # Creates companies with their bank accounts and saves them.
  public static method CREATE_COMPANIES(companies: array of new of /TRDEMOFIN/COMPANIES, accounts: array of new of /TRDEMOFIN/BANK_ACCOUNTS) returns STRING
    modify business object /TRDEMOFIN/COMPANY
      create /TRDEMOFIN/COMPANIES fields (COMPANY_ID, NAME, COUNTRY, CAPITAL, FOUNDED_ON) from companies
      create /TRDEMOFIN/BANK_ACCOUNTS by parent fields (ACCOUNT_NO, IBAN) from accounts
    end
    return SAVE()
  end

  # Deletes a company with its dependent instances and creates it again
  # with bank accounts in one statement.
  public static method RECREATE_COMPANY(id: STRING, companies: array of new of /TRDEMOFIN/COMPANIES, accounts: array of new of /TRDEMOFIN/BANK_ACCOUNTS) returns STRING
    var keys: array of key of /TRDEMOFIN/COMPANIES = []
    var k: key of /TRDEMOFIN/COMPANIES
    k.COMPANY_ID = id
    keys.APPEND(k)
    modify business object /TRDEMOFIN/COMPANY
      delete /TRDEMOFIN/COMPANIES keys keys
      create /TRDEMOFIN/COMPANIES fields (COMPANY_ID, NAME, COUNTRY) from companies
      create /TRDEMOFIN/BANK_ACCOUNTS by parent fields (ACCOUNT_NO, IBAN) from accounts
    end
    return SAVE()
  end

  # Deletes bank accounts of a company and creates them again.
  public static method RECREATE_ACCOUNTS(accounts: array of new of /TRDEMOFIN/BANK_ACCOUNTS) returns STRING
    var keys: array of key of /TRDEMOFIN/BANK_ACCOUNTS = []
    for a in accounts
      var k: key of /TRDEMOFIN/BANK_ACCOUNTS
      k.COMPANY_ID = a.COMPANY_ID
      k.ACCOUNT_NO = a.ACCOUNT_NO
      keys.APPEND(k)
    end
    modify business object /TRDEMOFIN/COMPANY
      delete /TRDEMOFIN/BANK_ACCOUNTS keys keys
    end
    modify business object /TRDEMOFIN/COMPANY
      create /TRDEMOFIN/BANK_ACCOUNTS by parent fields (ACCOUNT_NO, IBAN) from accounts
    end
    return SAVE()
  end

  # Creates items with a note.
  public static method STAGE_ITEMS(items: array of new of /TRODATA/ITEMS) returns STRING
    modify business object /TRODATA/ITEM
      create /TRODATA/ITEMS fields (ITEM_ID, NAME, REGION, NOTE) from items
      result outcome
    end
    return TEXTS(outcome)
  end

  # Deletes an item.
  public static method STAGE_ITEM_DELETE(id: STRING) returns STRING
    var keys: array of key of /TRODATA/ITEMS = []
    var k: key of /TRODATA/ITEMS
    k.ITEM_ID = id
    keys.APPEND(k)
    modify business object /TRODATA/ITEM
      delete /TRODATA/ITEMS keys keys
      result outcome
    end
    return TEXTS(outcome)
  end

  # Deletes an item and creates it again without a note in one statement.
  public static method STAGE_ITEM_RECREATE(id: STRING, items: array of new of /TRODATA/ITEMS) returns STRING
    var keys: array of key of /TRODATA/ITEMS = []
    var k: key of /TRODATA/ITEMS
    k.ITEM_ID = id
    keys.APPEND(k)
    modify business object /TRODATA/ITEM
      delete /TRODATA/ITEMS keys keys
      create /TRODATA/ITEMS fields (ITEM_ID, NAME, REGION) from items
      result outcome
    end
    return TEXTS(outcome)
  end

  # Sets the note of an item.
  public static method STAGE_ITEM_NOTE(id: STRING, note: STRING?) returns STRING
    var rows: array of /TRODATA/ITEMS = []
    var r: /TRODATA/ITEMS
    r.ITEM_ID = id
    r.NOTE = note
    rows.APPEND(r)
    modify business object /TRODATA/ITEM
      update /TRODATA/ITEMS fields (NOTE) from rows
      result outcome
    end
    return TEXTS(outcome)
  end

  # Saves; on failures it drops the changes and returns them as
  # OPERATION:REASON.
  public static method SAVE() returns STRING
    commit business objects result saved
    var out = TEXTS(saved)
    for f in saved.FAILURES
      out = out + " {f.OPERATION}:{f.REASON}"
    end
    if saved.FAILURES is not empty
      rollback business objects
    end
    return out
  end

  # The texts of the messages of a result.
  private static method TEXTS(r: /TRBASE/ENTITY_RESULT) returns STRING
    var out = ""
    for m in r.MESSAGES
      out = out + m.TEXT + ";"
    end
    return out
  end

end
`

// recreatePackage returns TRAGAIN with the class /TRAGAIN/API.
func recreatePackage(t *testing.T) *model.Package {
	t.Helper()
	api, errs := syntax.Format("API.class", recreateAPI)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return writePackage(t, map[string]string{
		"manifest.json": `{ "id": "TRAGAIN", "version": "1.0.0", "requires": [{ "id": "TRBASE" }, { "id": "TRDEMOFIN" }, { "id": "TRODATA" }], "languageVersion": 1 }`,
		"src/API.class": api,
	})
}

// countWhere counts the rows of a table that match a condition.
func countWhere(t *testing.T, k *kernel.Kernel, table, where string, args ...any) int {
	t.Helper()
	var n int
	if err := k.DB().QueryRow("SELECT count(*) FROM "+k.Dialect().QuoteIdent(table)+" WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestRecreatedInstances deletes instances and creates them again with the
// same key before the save: they are new instances with administrative
// created fields, a new ETag that continues from the one read, and the
// determinations and validations of create.
func TestRecreatedInstances(t *testing.T) {
	t.Parallel()
	for _, db := range testutil.Databases(t) {
		t.Run(db.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			k := openCheckKernel(t, db.DSN)
			if _, err := k.Install(ctx, []*model.Package{odataPackage(t), recreatePackage(t)}, kernel.Options{}); err != nil {
				t.Fatal(err)
			}
			mustInsert(t, k, "/TRDEMOFIN/COUNTRIES", values{"COUNTRY_CODE": "DE", "NAME": "Germany", "CURRENCY": "EUR"})
			mustInsert(t, k, "/TRODATA/REGIONS", values{"REGION_ID": "NORTH", "NAME": "North"})
			user := allAuthorized(t, k, "ACME", "eva")
			const api = "/TRAGAIN/API"
			company := where(k, "COMPANY_ID")
			item := where(k, "ITEM_ID")

			// (a) A company deleted and created again in one statement.
			expectCallAs(t, k, user, api, "CREATE_COMPANIES", `""`,
				`[{"LINK":"c","COMPANY_ID":"C9","STATUS":"ACTIVE","NAME":"Old","COUNTRY":"DE","CAPITAL":"1000","FOUNDED_ON":"2001-02-03"}]`,
				`[{"PARENT_LINK":"c","COMPANY_ID":"C9","BALANCE":"0","ACCOUNT_NO":1,"IBAN":"DE01"},{"PARENT_LINK":"c","COMPANY_ID":"C9","BALANCE":"0","ACCOUNT_NO":2,"IBAN":"DE02"}]`)
			start := time.Now().UTC().Truncate(time.Microsecond)
			expectCallAs(t, k, user, api, "RECREATE_COMPANY", `""`, `"C9"`,
				`[{"LINK":"c","COMPANY_ID":"C9","STATUS":"ACTIVE","NAME":"New","COUNTRY":"DE"}]`,
				`[{"PARENT_LINK":"c","COMPANY_ID":"C9","BALANCE":"0","ACCOUNT_NO":1,"IBAN":"DE11"},{"PARENT_LINK":"c","COMPANY_ID":"C9","BALANCE":"0","ACCOUNT_NO":3,"IBAN":"DE13"}]`)
			if by := scalar(t, k, "/TRDEMOFIN/COMPANIES", "CREATED_BY", company, "C9"); by != "eva" {
				t.Errorf("CREATED_BY = %v", by)
			}
			at, ok := scalar(t, k, "/TRDEMOFIN/COMPANIES", "CREATED_AT", company, "C9").(time.Time)
			if !ok || at.Before(start) {
				t.Errorf("CREATED_AT = %v, the save started at %v", at, start)
			}
			if changed, _ := scalar(t, k, "/TRDEMOFIN/COMPANIES", "CHANGED_AT", company, "C9").(time.Time); !changed.Equal(at) {
				t.Errorf("CHANGED_AT = %v, CREATED_AT = %v", changed, at)
			}
			if name := scalar(t, k, "/TRDEMOFIN/COMPANIES", "NAME", company, "C9"); name != "New" {
				t.Errorf("NAME = %v", name)
			}
			for _, f := range []string{"CAPITAL", "FOUNDED_ON"} {
				if v := scalar(t, k, "/TRDEMOFIN/COMPANIES", f, company, "C9"); v != nil {
					t.Errorf("%s = %#v, want null", f, v)
				}
			}
			// ADJUST of TRDEMOOTTO runs on save on create and blocks the
			// company.
			if status := scalar(t, k, "/TRDEMOFIN/COMPANIES", "STATUS", company, "C9"); status != "BLOCKED" {
				t.Errorf("STATUS = %v, the determinations of create did not run", status)
			}
			// (d) The bank accounts: 1 created again, 2 deleted, 3 new.
			accounts := "/TRDEMOFIN/BANK_ACCOUNTS"
			if n := count(t, k, accounts); n != 2 {
				t.Errorf("%d bank accounts", n)
			}
			if iban := scalar(t, k, accounts, "IBAN", where(k, "COMPANY_ID", "ACCOUNT_NO"), "C9", 1); iban != "DE11" {
				t.Errorf("IBAN of 1 = %v", iban)
			}
			if n := countWhere(t, k, accounts, where(k, "COMPANY_ID", "ACCOUNT_NO"), "C9", 3); n != 1 {
				t.Errorf("%d bank accounts 3", n)
			}
			if n := count(t, k, "/TRDEMOFIN/COMPANIES"); n != 1 {
				t.Errorf("%d companies", n)
			}
			// Only a dependent instance deleted and created again.
			expectCallAs(t, k, user, api, "RECREATE_ACCOUNTS", `""`, `[{"COMPANY_ID":"C9","BALANCE":"0","ACCOUNT_NO":3,"IBAN":"DE33"}]`)
			if iban := scalar(t, k, accounts, "IBAN", where(k, "COMPANY_ID", "ACCOUNT_NO"), "C9", 3); iban != "DE33" || count(t, k, accounts) != 2 {
				t.Errorf("IBAN of 3 = %v, %d bank accounts", iban, count(t, k, accounts))
			}

			// (b, c) An item with an INT8 ETag, deleted and created again in
			// two statements: the ETag continues from the value read, GREET
			// warns as for a new item, and CREATED_AT is set.
			greet := "the item I9 has no priority;"
			run := func(fn func(ctx context.Context, m *vm.Machine) error) {
				t.Helper()
				if err := k.Execute(ctx, user, fn); err != nil {
					t.Fatal(err)
				}
			}
			stage := func(ctx context.Context, m *vm.Machine, method string, want string, args ...string) {
				t.Helper()
				raw := make([]json.RawMessage, len(args))
				for i, a := range args {
					raw[i] = json.RawMessage(a)
				}
				out, err := m.CallJSON(ctx, api, method, raw)
				if err != nil {
					t.Fatalf("%s: %v", method, err)
				}
				if string(out) != want {
					t.Errorf("%s = %s, want %s", method, out, want)
				}
			}
			run(func(ctx context.Context, m *vm.Machine) error {
				stage(ctx, m, "STAGE_ITEMS", `"`+greet+`"`, `[{"ITEM_ID":"I9","STATUS":"NEW","NAME":"Old","REGION":"NORTH","NOTE":"old"}]`)
				stage(ctx, m, "SAVE", `""`)
				return nil
			})
			if v := scalar(t, k, "/TRODATA/ITEMS", "VERSION", item, "I9"); v != int64(1) {
				t.Fatalf("VERSION = %#v", v)
			}
			if _, err := k.DB().Exec("UPDATE " + k.Dialect().QuoteIdent("/TRODATA/ITEMS") + " SET " + k.Dialect().QuoteIdent("STATUS") + " = 'CLOSED'"); err != nil {
				t.Fatal(err)
			}
			start = time.Now().UTC().Truncate(time.Microsecond)
			run(func(ctx context.Context, m *vm.Machine) error {
				stage(ctx, m, "STAGE_ITEM_NOTE", `""`, `"I9"`, `"mine"`)
				// Another execution deletes the item and creates it again
				// in a later statement.
				err := k.Execute(ctx, user, func(ctx context.Context, m *vm.Machine) error {
					stage(ctx, m, "STAGE_ITEM_DELETE", `""`, `"I9"`)
					stage(ctx, m, "STAGE_ITEMS", `"`+greet+`"`, `[{"ITEM_ID":"I9","STATUS":"NEW","NAME":"New","REGION":"NORTH","NOTE":null}]`)
					stage(ctx, m, "SAVE", `""`)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				// The old ETag no longer matches.
				stage(ctx, m, "SAVE", `" update:ETAG"`)
				return nil
			})
			if v := scalar(t, k, "/TRODATA/ITEMS", "VERSION", item, "I9"); v != int64(2) {
				t.Errorf("VERSION after the recreate = %#v, want 2", v)
			}
			if note := scalar(t, k, "/TRODATA/ITEMS", "NOTE", item, "I9"); note != nil {
				t.Errorf("NOTE = %#v, want null", note)
			}
			if status := scalar(t, k, "/TRODATA/ITEMS", "STATUS", item, "I9"); status != "NEW" {
				t.Errorf("STATUS = %v, want the default NEW", status)
			}
			if at, ok := scalar(t, k, "/TRODATA/ITEMS", "CREATED_AT", item, "I9").(time.Time); !ok || at.Before(start) {
				t.Errorf("CREATED_AT = %v, the save started at %v", at, start)
			}

			// Deleted and created twice in one transaction: one row, the
			// ETag continues from the value read.
			run(func(ctx context.Context, m *vm.Machine) error {
				for range 2 {
					stage(ctx, m, "STAGE_ITEM_RECREATE", `"`+greet+`"`, `"I9"`, `[{"ITEM_ID":"I9","STATUS":"NEW","NAME":"Twice","REGION":"NORTH"}]`)
				}
				stage(ctx, m, "SAVE", `""`)
				return nil
			})
			if v := scalar(t, k, "/TRODATA/ITEMS", "VERSION", item, "I9"); v != int64(3) {
				t.Errorf("VERSION after two recreates = %#v, want 3", v)
			}
			if name := scalar(t, k, "/TRODATA/ITEMS", "NAME", item, "I9"); name != "Twice" || count(t, k, "/TRODATA/ITEMS") != 1 {
				t.Errorf("NAME = %v, %d items", name, count(t, k, "/TRODATA/ITEMS"))
			}

			// The validations of create run, and the failure names create.
			run(func(ctx context.Context, m *vm.Machine) error {
				stage(ctx, m, "STAGE_ITEM_RECREATE", `"`+greet+`"`, `"I9"`, `[{"ITEM_ID":"I9","STATUS":"NEW","NAME":"BAD","REGION":"NORTH"}]`)
				out, err := m.CallJSON(ctx, api, "SAVE", nil)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(out), "the name BAD is not allowed") || !strings.HasSuffix(string(out), ` create:VALIDATION"`) {
					t.Errorf("validation: %s", out)
				}
				return nil
			})
			if name := scalar(t, k, "/TRODATA/ITEMS", "NAME", item, "I9"); name != "Twice" {
				t.Errorf("NAME after the failed save = %v", name)
			}
		})
	}
}

// recreateDeterminationRoot is the root entity of /TRBO/ORDER with
// determinations on modify on delete and on create that report the
// instances they ran for.
const recreateDeterminationRoot = `, "numbering": "external",
	"determinations": [
		{ "name": "ON_DELETE", "when": "modify", "on": ["delete"] },
		{ "name": "ON_CREATE", "when": "modify", "on": ["create"] } ],
	"authorization": { "object": "/TRBASE/USER_ADMIN", "fields": { "USER_NAME": "NAME" },
		"activities": { "read": "READ", "create": "CREATE", "update": "UPDATE", "delete": "DELETE" } }`

// recreateDeterminationBehavior are the methods of /TRBO/ORDER_BEHAVIOR
// for recreateDeterminationRoot.
const recreateDeterminationBehavior = `
public method ON_DELETE(keys: array of key of /TRBO/ORDERS, response: /TRBASE/ENTITY_RESPONSE)
  for key in keys
    response.GLOBAL_MESSAGE(/TRBASE/MESSAGE_SEVERITY.INFORMATION, "deleted " + key.ORDER_ID)
  end
end

public method ON_CREATE(keys: array of key of /TRBO/ORDERS, response: /TRBASE/ENTITY_RESPONSE)
  for key in keys
    response.GLOBAL_MESSAGE(/TRBASE/MESSAGE_SEVERITY.INFORMATION, "created " + key.ORDER_ID)
  end
end
`

// recreateDeterminationAPI is /TRBO/API for recreateDeterminationRoot.
const recreateDeterminationAPI = `public class /TRBO/API

public static method CREATE(id: STRING) returns STRING
  var orders: array of new of /TRBO/ORDERS = []
  var o: new of /TRBO/ORDERS
  o.ORDER_ID = id
  o.NAME = id
  orders.APPEND(o)
  modify business object /TRBO/ORDER
    create /TRBO/ORDERS fields (ORDER_ID, NAME) from orders
    result outcome
  end
  commit business objects
  return TEXTS(outcome)
end

# Deletes an order and creates it again in one statement.
public static method RECREATE_ONE(id: STRING) returns STRING
  var keys: array of key of /TRBO/ORDERS = []
  var k: key of /TRBO/ORDERS
  k.ORDER_ID = id
  keys.APPEND(k)
  var orders: array of new of /TRBO/ORDERS = []
  var o: new of /TRBO/ORDERS
  o.ORDER_ID = id
  o.NAME = id
  orders.APPEND(o)
  modify business object /TRBO/ORDER
    delete /TRBO/ORDERS keys keys
    create /TRBO/ORDERS fields (ORDER_ID, NAME) from orders
    result outcome
  end
  rollback business objects
  return TEXTS(outcome)
end

# Deletes an order and creates it again in two statements.
public static method RECREATE_TWO(id: STRING) returns STRING
  var keys: array of key of /TRBO/ORDERS = []
  var k: key of /TRBO/ORDERS
  k.ORDER_ID = id
  keys.APPEND(k)
  var orders: array of new of /TRBO/ORDERS = []
  var o: new of /TRBO/ORDERS
  o.ORDER_ID = id
  o.NAME = id
  orders.APPEND(o)
  modify business object /TRBO/ORDER
    delete /TRBO/ORDERS keys keys
    result first
  end
  modify business object /TRBO/ORDER
    create /TRBO/ORDERS fields (ORDER_ID, NAME) from orders
    result second
  end
  rollback business objects
  return TEXTS(first) + TEXTS(second)
end

# Deletes an order, creates it again and deletes it again in one
# statement.
public static method RECREATE_DELETE(id: STRING) returns STRING
  var keys: array of key of /TRBO/ORDERS = []
  var k: key of /TRBO/ORDERS
  k.ORDER_ID = id
  keys.APPEND(k)
  var orders: array of new of /TRBO/ORDERS = []
  var o: new of /TRBO/ORDERS
  o.ORDER_ID = id
  o.NAME = id
  orders.APPEND(o)
  modify business object /TRBO/ORDER
    delete /TRBO/ORDERS keys keys
    create /TRBO/ORDERS fields (ORDER_ID, NAME) from orders
    delete /TRBO/ORDERS keys keys
    result outcome
  end
  rollback business objects
  return TEXTS(outcome)
end

private static method TEXTS(r: /TRBASE/ENTITY_RESULT) returns STRING
  var out = ""
  for m in r.MESSAGES
    out = out + m.TEXT + ";"
  end
  return out
end

end
`

// TestRecreatedInstanceDeterminationsOnModify deletes an instance and
// creates it again: the determinations on modify on delete and on create
// run whether one statement or two do it.
func TestRecreatedInstanceDeterminationsOnModify(t *testing.T) {
	t.Parallel()
	forEachDB(t, func(t *testing.T, k *kernel.Kernel) {
		ctx := context.Background()
		initialized(t, k)
		files := boFiles("1.0.0", orderBO(recreateDeterminationRoot), recreateDeterminationBehavior)
		src, errs := syntax.Format("API.class", recreateDeterminationAPI)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		files["src/API.class"] = src
		if _, err := k.Install(ctx, []*model.Package{writePackage(t, files)}, kernel.Options{}); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Tenants().Create(ctx, "ACME", model.None[string]()); err != nil {
			t.Fatal(err)
		}
		const api = "/TRBO/API"
		user := allAuthorized(t, k, "ACME", "anna")
		expectCallAs(t, k, user, api, "CREATE", `"created A1;"`, `"A1"`)
		expectCallAs(t, k, user, api, "RECREATE_TWO", `"deleted A1;created A1;"`, `"A1"`)
		expectCallAs(t, k, user, api, "RECREATE_ONE", `"deleted A1;created A1;"`, `"A1"`)
		expectCallAs(t, k, user, api, "RECREATE_DELETE", `"deleted A1;"`, `"A1"`)
	})
}
