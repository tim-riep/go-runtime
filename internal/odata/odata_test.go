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
	"testing"

	"github.com/tim-riep/go-runtime/internal/odata"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/internal/validate"
	"github.com/tim-riep/go-runtime/model"
)

// itemsModel returns the model of the service /TRODATA/ITEMS of the test
// package TRODATA.
func itemsModel(tb testing.TB) *odata.Model {
	tb.Helper()
	dir := filepath.Join(testutil.ModuleRoot(tb), "testdata", "odata", "TRODATA")
	return serviceModel(tb, "/TRODATA/ITEMS", testutil.LoadDir(tb, dir))
}

// companyModel returns the model of the service /TRDEMOFIN/COMPANY_SERVICE,
// whose exchange rates have a key of three properties.
func companyModel(tb testing.TB) *odata.Model {
	tb.Helper()
	return serviceModel(tb, "/TRDEMOFIN/COMPANY_SERVICE", testutil.Example(tb, "TRDEMOFIN"))
}

func serviceModel(tb testing.TB, service string, pkgs ...*model.Package) *odata.Model {
	tb.Helper()
	s := testutil.AddPackages(tb, testutil.KernelSchema(tb), append([]*model.Package{testutil.Example(tb, "TRBASE")}, pkgs...)...)
	if err := validate.Schema(s, validate.Options{}); err != nil {
		tb.Fatal(err)
	}
	m, problems := odata.Build(s, nil, s.Services[service])
	if len(problems) > 0 {
		tb.Fatal(odata.Problems(problems))
	}
	return m
}

func TestKeyNamesAPropertyTwice(t *testing.T) {
	m := companyModel(t)
	for _, path := range []string{
		"ExchangeRates(FROM_CURRENCY='EUR',FROM_CURRENCY='USD',VALID_FROM=2026-01-01)",
		"ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',TO_CURRENCY='USD')",
	} {
		if p, e := odata.ParsePath(m, path); e == nil || e.Status != http.StatusBadRequest {
			t.Errorf("%s: %+v %v", path, p, e)
		}
	}
	p, e := odata.ParsePath(m, "ExchangeRates(TO_CURRENCY='USD',FROM_CURRENCY='EUR',VALID_FROM=2026-01-01)")
	if e != nil || len(p.Key) != 3 {
		t.Fatalf("key in another order: %+v %v", p, e)
	}
}

func TestExpandOptionsNeedTheirParenthesis(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	for _, expand := range []string{"Parts(", "Parts($select=NAME", "Parts()", "Parts(),Regions"} {
		if q, e := odata.ParseQuery(map[string][]string{"$expand": {expand}}, items); e == nil || e.Status != http.StatusBadRequest {
			t.Errorf("$expand=%s: %+v %v", expand, q, e)
		}
	}
	q, e := odata.ParseQuery(map[string][]string{"$expand": {"Parts($select=NAME),Regions"}}, items)
	if e != nil || len(q.Expand) != 2 || len(q.Expand[0].Select) != 1 {
		t.Fatalf("$expand with options: %+v %v", q, e)
	}
}

func TestDateLiteralsAreDates(t *testing.T) {
	m := itemsModel(t)
	items := m.Set("Items").Type
	for _, filter := range []string{"DUE_ON eq 2026-13-45", "DUE_ON in (2026-01-01, 2026-02-30)", "DUE_ON gt -2026-01-01"} {
		if x, e := odata.ParseFilter(filter, items); e == nil || e.Status != http.StatusBadRequest || e.Code != odata.CodeInvalidValue {
			t.Errorf("%s: %+v %v", filter, x, e)
		}
	}
	if _, e := odata.ParseFilter("DUE_ON eq 2028-02-29", items); e != nil {
		t.Fatal(e)
	}
	if p, e := odata.ParsePath(companyModel(t), "ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',VALID_FROM=2026-02-30)"); e == nil {
		t.Errorf("key with a wrong date: %+v", p)
	}
}

// Year 0000 matches the pattern of a date and parses in Go, but no
// database stores it; neither does a timestamp that reaches it in UTC.
func TestDateLiteralsStayInTheYearRange(t *testing.T) {
	items := itemsModel(t).Set("Items").Type
	for _, filter := range []string{
		"DUE_ON eq 0000-01-01", "DUE_ON in (2026-01-01, 0000-12-31)",
		"DONE_AT eq 0000-06-01T00:00:00Z", "DONE_AT lt 0001-01-01T00:30:00+01:00",
		"DONE_AT gt 9999-12-31T23:00:00-05:00",
	} {
		if x, e := odata.ParseFilter(filter, items); e == nil || e.Status != http.StatusBadRequest || e.Code != odata.CodeInvalidValue {
			t.Errorf("%s: %+v %v", filter, x, e)
		}
	}
	for _, filter := range []string{"DUE_ON eq 0001-01-01", "DUE_ON eq 9999-12-31", "DONE_AT ge 0001-01-01T00:00:00Z", "DONE_AT le 9999-12-31T23:59:59.999999Z"} {
		if _, e := odata.ParseFilter(filter, items); e != nil {
			t.Errorf("%s: %v", filter, e)
		}
	}
	if p, e := odata.ParsePath(companyModel(t), "ExchangeRates(FROM_CURRENCY='EUR',TO_CURRENCY='USD',VALID_FROM=0000-01-01)"); e == nil {
		t.Errorf("key in year 0000: %+v", p)
	}
	date, ts := &model.Domain{Type: model.Date}, &model.Domain{Type: model.Timestamp}
	for _, c := range []struct {
		d   *model.Domain
		raw string
	}{{date, `"0000-01-01"`}, {ts, `"0000-01-01T00:00:00Z"`}, {ts, `"0001-01-01T00:00:00+01:00"`}, {ts, `"9999-12-31T23:00:00-05:00"`}} {
		if v, err := odata.DecodeValue(c.d, json.RawMessage(c.raw)); err == nil {
			t.Errorf("body value %s: %v", c.raw, v)
		}
	}
	if _, err := odata.DecodeValue(date, json.RawMessage(`"0001-01-01"`)); err != nil {
		t.Error(err)
	}
}
