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

package vm

import (
	"strings"
	"testing"

	. "github.com/tim-riep/go-runtime/lang/bytecode"
)

func TestXMLForbidden(t *testing.T) {
	rejected := []string{"\u0008", "\u000b", "\u000c", "\u001f", "￾", "￿"}
	for _, s := range rejected {
		r, bad := xmlForbidden("a" + s + "b")
		if !bad || string(r) != s {
			t.Errorf("%U: got %U, %v; want rejected", []rune(s)[0], r, bad)
		}
	}
	accepted := []string{"\u0009", "\u000a", "\u000d", " ", "퟿", "", "�", "\U00010000", "\U0010ffff", ""}
	for _, s := range accepted {
		if r, bad := xmlForbidden("a" + s + "b"); bad {
			t.Errorf("%q: got %U rejected, want accepted", s, r)
		}
	}
	if r, bad := xmlForbidden("a\xffb"); !bad || r != '�' {
		t.Errorf("invalid UTF-8: got %U, %v", r, bad)
	}
	if r, bad := xmlForbidden("ok\x01\x02"); !bad || r != 1 {
		t.Errorf("position: got %U, %v; want U+0001", r, bad)
	}
}

func TestEncodeXMLForbiddenCharacters(t *testing.T) {
	m := &Machine{}
	mapProg := &Program{Types: []TypeDesc{{Kind: TMap, Key: 1, Elem: 1}, {Kind: TString}}}
	arrProg := &Program{Types: []TypeDesc{{Kind: TArray, Elem: 1}, {Kind: TString}}}
	strProg := &Program{Types: []TypeDesc{{Kind: TString}}}
	mapOf := func(k, v string) Value {
		return Value{R: &Map{Key: 1, Elem: 1, Keys: []Value{Str(k)}, Vals: []Value{Str(v)}}}
	}
	cases := []struct {
		p    *Program
		v    Value
		want string
	}{
		{mapProg, mapOf("k\x01", "v"), "/value/entry[1]/key contains U+0001"},
		{mapProg, mapOf("k", "v\x0b"), "/value/entry[1]/value contains U+000B"},
		{arrProg, Value{R: &Array{Elem: 1, Vals: []Value{Str("ok"), Str("x￾")}}}, "/value/item[2] contains U+FFFE"},
		{strProg, Str("\x1f"), "/value contains U+001F"},
		{strProg, Str("a\xffb"), "/value contains a byte that is no valid UTF-8"},
	}
	for _, c := range cases {
		data, err := m.EncodeXML(c.p, 0, c.v)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) || data != nil {
			t.Errorf("got %q, %v; want error %q", data, err, c.want)
		}
	}
	data, err := m.EncodeXML(mapProg, 0, mapOf("a", "t\t\n\r"))
	want := `<value xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><entry><key>a</key><value>t&#x9;&#xA;&#xD;</value></entry></value>`
	if err != nil || string(data) != want {
		t.Errorf("got %q, %v; want %q", data, err, want)
	}
}
