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

package repo

import (
	"testing"

	"github.com/tim-riep/go-runtime/model"
)

func TestDefaults(t *testing.T) {
	for _, d := range []model.Default{model.NoDefault(), model.NullDefault(), model.ValueDefault(""), model.ValueDefault("x")} {
		kind, value := writeDefault(d)
		if got := readDefault(kind, value); got != d {
			t.Errorf("%v written as %#v/%#v reads back as %v", d, kind, value, got)
		}
		if d.Kind != model.DefaultValue && value != nil {
			t.Errorf("%v writes the value %#v", d, value)
		}
	}
	// Repositories without DEFAULT_KIND knew only values: NULL is no
	// default, "" is the default "".
	for _, c := range []struct {
		kind, value any
		want        model.Default
	}{
		{nil, nil, model.NoDefault()},
		{nil, "", model.ValueDefault("")},
		{"", nil, model.NoDefault()},
		{"", "a", model.ValueDefault("a")},
		{"NONE", "ignored", model.NoDefault()},
		{"NULL", "ignored", model.NullDefault()},
		{"VALUE", nil, model.ValueDefault("")},
	} {
		if got := readDefault(c.kind, c.value); got != c.want {
			t.Errorf("readDefault(%#v, %#v) = %v, want %v", c.kind, c.value, got, c.want)
		}
	}
}

func TestOptionalValues(t *testing.T) {
	if opt(nil) != model.None[string]() || opt("") != model.Some("") || opt("a") != model.Some("a") {
		t.Error("opt")
	}
	if val(model.None[string]()) != nil || val(model.Some("")) != "" || val(model.Some("a")) != "a" {
		t.Error("val")
	}
	if optBool(nil) != model.None[bool]() || optBool(false) != model.Some(false) || optBool(true) != model.Some(true) {
		t.Error("optBool")
	}
	if valBool(model.None[bool]()) != nil || valBool(model.Some(false)) != false {
		t.Error("valBool")
	}
	if owner(nil) != model.Kernel || owner("TRA") != "TRA" {
		t.Error("owner")
	}
	if ownerValue(model.Kernel) != nil || ownerValue("TRA") != "TRA" {
		t.Error("ownerValue")
	}
	if str(nil) != "" || num(int64(7)) != 7 || num(nil) != 0 || flag(nil) || !flag(true) {
		t.Error("str, num, flag")
	}
	if nullableInt(5, false) != nil || nullableInt(5, true) != int64(5) {
		t.Error("nullableInt")
	}
}
