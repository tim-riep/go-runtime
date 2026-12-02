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

package vm_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/internal/testutil"
	_ "github.com/tim-riep/go-runtime/kernel" // registers the native methods of TRBASE
	"github.com/tim-riep/go-runtime/lang/build"
	"github.com/tim-riep/go-runtime/native"
	"github.com/tim-riep/go-runtime/vm"
)

// fakeStore is a transaction buffer that records every request and
// answers with canned rows and results. It never normalizes values, so
// the tests see null and "" as the VM passes them.
type fakeStore struct {
	modifies []vm.ModifyRequest
	reads    []vm.ReadRequest
	saves    int
	discards int

	result  *vm.EntityResult
	intos   []any
	rows    map[string][]map[string]any // by entity
	saveOK  bool
	err     error
	pending bool
}

func (s *fakeStore) Modify(_ context.Context, req vm.ModifyRequest) (*vm.EntityResult, []any, error) {
	req.Behavior = nil
	s.modifies = append(s.modifies, req)
	if s.err != nil {
		return nil, nil, s.err
	}
	return s.res(), s.intos, nil
}

func (s *fakeStore) Read(_ context.Context, req vm.ReadRequest) ([]map[string]any, *vm.EntityResult, error) {
	s.reads = append(s.reads, req)
	if s.err != nil {
		return nil, nil, s.err
	}
	return s.rows[req.Entity], s.res(), nil
}

func (s *fakeStore) Save(_ context.Context, _ vm.Behavior) (*vm.EntityResult, bool, error) {
	s.saves++
	if s.err != nil {
		return nil, false, s.err
	}
	return s.res(), s.saveOK, nil
}

func (s *fakeStore) Discard(context.Context) error {
	s.discards++
	return s.err
}

func (s *fakeStore) Pending() bool { return s.pending }

func (s *fakeStore) res() *vm.EntityResult {
	if s.result == nil {
		return &vm.EntityResult{}
	}
	return s.result
}

// entityImage builds the test package TRENT, which requires TRBASE.
func entityImage(t *testing.T) *vm.Image {
	t.Helper()
	r, err := build.Dir(filepath.Join(testutil.ModuleRoot(t), "testdata", "lang", "entities", "TRENT"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range r.Errors() {
		t.Error(d)
	}
	if !r.OK() {
		t.FailNow()
	}
	image, err := r.Image(false)
	if err != nil {
		t.Fatal(err)
	}
	return image
}

func ptr(s string) *string { return &s }

func TestEntityStatements(t *testing.T) {
	image := entityImage(t)
	api := "/TRENT/API"
	check := func(t *testing.T, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v\nwant %#v", got, want)
		}
	}

	t.Run("create", func(t *testing.T) {
		s := &fakeStore{result: &vm.EntityResult{
			Created:  []vm.EntityCreated{{Entity: "/TRENT/ORDERS", Link: ptr("o1"), Key: `{"ID":"A"}`}},
			Messages: []vm.EntityMessage{{Severity: "information", Text: "fine"}},
		}}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "CREATE", `"A"`, `null`)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.modifies) != 1 {
			t.Fatalf("%d requests", len(s.modifies))
		}
		req := s.modifies[0]
		check(t, req.BusinessObject, "/TRENT/ORDER")
		check(t, req.Local, false)
		check(t, req.Caller, native.CheckLocation{Package: "TRENT", Class: api, Method: "CREATE", Line: 14})
		check(t, req.Steps, []vm.ModifyStep{
			{Op: "create", Entity: "/TRENT/ORDERS", Fields: []string{"ID", "NOTE", "STATUS"},
				Rows: []map[string]any{{"LINK": "o1", "ID": "A", "NOTE": nil, "STATUS": ""}}},
			{Op: "create", Entity: "/TRENT/ITEMS", ByParent: true, Fields: []string{"ITEM_NO", "TEXT"},
				Rows: []map[string]any{{"LINK": nil, "PARENT_LINK": "o1", "ID": "", "ITEM_NO": int64(1), "TEXT": nil}}},
		})
		var res map[string]any
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatal(err)
		}
		check(t, res["CREATED"], []any{map[string]any{"ENTITY": "/TRENT/ORDERS", "LINK": "o1", "KEY": `{"ID":"A"}`}})
		check(t, res["FAILURES"], []any{})
		msgs, _ := res["MESSAGES"].([]any)
		if len(msgs) != 1 || msgs[0].(map[string]any)["TEXT"] != "fine" || msgs[0].(map[string]any)["FIELD"] != nil {
			t.Fatalf("messages: %v", res["MESSAGES"])
		}
		// "" stays a value, null stays null.
		s = &fakeStore{}
		if _, err := callWith(t, image, vm.Options{Entities: s}, api, "CREATE", `"B"`, `""`); err != nil {
			t.Fatal(err)
		}
		check(t, s.modifies[0].Steps[0].Rows[0]["NOTE"], "")
	})

	t.Run("update execute delete", func(t *testing.T) {
		s := &fakeStore{intos: []any{nil, []any{map[string]any{"ID": "A", "NOTE": "", "STATUS": "closed"}}, nil}}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "CHANGE", `"A"`)
		if err != nil {
			t.Fatal(err)
		}
		check(t, out, `[{"ID":"A","NOTE":"","STATUS":"closed"}]`)
		req := s.modifies[0]
		check(t, len(req.Steps), 3)
		check(t, req.Steps[0], vm.ModifyStep{Op: "update", Entity: "/TRENT/ORDERS", Fields: []string{"NOTE"},
			Rows: []map[string]any{{"ID": "A", "NOTE": "", "STATUS": ""}}})
		check(t, req.Steps[1], vm.ModifyStep{Op: "execute", Entity: "/TRENT/ORDERS", Action: "CLOSE",
			Rows: []map[string]any{{"ID": "A"}}, Param: map[string]any{"TEXT": "done"}})
		check(t, req.Steps[2], vm.ModifyStep{Op: "delete", Entity: "/TRENT/ITEMS",
			Rows: []map[string]any{{"ID": "A", "ITEM_NO": int64(1)}}})
	})

	t.Run("static action", func(t *testing.T) {
		s := &fakeStore{intos: []any{map[string]any{"N": int64(42)}}}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "COUNT")
		if err != nil {
			t.Fatal(err)
		}
		check(t, out, "42")
		check(t, s.modifies[0].Steps, []vm.ModifyStep{{Op: "execute", Entity: "/TRENT/ORDERS", Action: "COUNT"}})
	})

	t.Run("read", func(t *testing.T) {
		s := &fakeStore{rows: map[string][]map[string]any{
			"/TRENT/ORDERS": {{"ID": "A", "NOTE": nil}, {"ID": "B", "NOTE": ""}},
			"/TRENT/ITEMS":  {{"ID": "A", "ITEM_NO": int64(1), "TEXT": ""}, {"ID": "A", "ITEM_NO": int64(2), "TEXT": nil}},
		}}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "READ", `"A"`)
		if err != nil {
			t.Fatal(err)
		}
		check(t, out, `["A:null","B:","A/1:","A/2:null"]`)
		check(t, len(s.reads), 2)
		r := s.reads[0]
		r.Caller = native.CheckLocation{}
		// The key fields are always read.
		check(t, r, vm.ReadRequest{BusinessObject: "/TRENT/ORDER", Entity: "/TRENT/ORDERS", Fields: []string{"ID", "NOTE"},
			Keys: []map[string]any{{"ID": "A"}}})
		check(t, s.reads[1].ByParent, true)
		check(t, s.reads[1].Entity, "/TRENT/ITEMS")
		check(t, s.reads[1].Caller.Method, "READ")
	})

	t.Run("commit", func(t *testing.T) {
		s := &fakeStore{saveOK: true, result: &vm.EntityResult{Created: []vm.EntityCreated{{Entity: "/TRENT/ORDERS", Key: `{"ID":"A"}`}}}}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "SAVE")
		if err != nil {
			t.Fatal(err)
		}
		if s.saves != 1 || !strings.Contains(out, `"LINK":null`) || !strings.Contains(out, `"KEY":"{\"ID\":\"A\"}"`) {
			t.Fatalf("%d saves: %s", s.saves, out)
		}
	})

	t.Run("commit fails with result", func(t *testing.T) {
		s := &fakeStore{result: &vm.EntityResult{Failures: []vm.EntityFailure{{Entity: "/TRENT/ORDERS", Operation: "create", Key: ptr(`{"ID":"A"}`), Reason: "MANDATORY"}}}}
		if !s.result.Failed() {
			t.Fatal("Failed")
		}
		out, err := callWith(t, image, vm.Options{Entities: s}, api, "SAVE")
		if err != nil || !strings.Contains(out, `"REASON":"MANDATORY"`) || !strings.Contains(out, `"ORIGIN":null`) {
			t.Fatalf("%s %v", out, err)
		}
	})

	t.Run("commit fails without result", func(t *testing.T) {
		s := &fakeStore{result: &vm.EntityResult{Messages: []vm.EntityMessage{{Severity: "error", Text: "no way"}}}}
		_, err := callWith(t, image, vm.Options{Entities: s}, api, "SAVE_OR_RAISE")
		var e *vm.Exception
		if !errors.As(err, &e) || e.Class != "/RT/SAVE_FAILED" || !strings.Contains(e.Text, "no way") {
			t.Fatalf("%v", err)
		}
	})

	t.Run("rollback", func(t *testing.T) {
		s := &fakeStore{}
		if _, err := callWith(t, image, vm.Options{Entities: s}, api, "DISCARD"); err != nil {
			t.Fatal(err)
		}
		check(t, s.discards, 1)
		check(t, s.saves, 0)
	})

	// ReadOnly restricts sessions in the VM; the transaction buffer of the
	// kernel enforces it for business objects, so the VM passes commit
	// business objects on to the store.
	t.Run("read only leaves commit to the store", func(t *testing.T) {
		s := &fakeStore{saveOK: true}
		if _, err := callWith(t, image, vm.Options{Entities: s, ReadOnly: true}, api, "SAVE_OR_RAISE"); err != nil {
			t.Fatal(err)
		}
		check(t, s.saves, 1)
	})

	t.Run("store error", func(t *testing.T) {
		s := &fakeStore{err: errors.New("the buffer is gone")}
		_, err := callWith(t, image, vm.Options{Entities: s}, api, "CREATE", `"A"`, `null`)
		var e *vm.Exception
		if err == nil || errors.As(err, &e) || !strings.Contains(err.Error(), "the buffer is gone") {
			t.Fatalf("%v", err)
		}
	})

	t.Run("runtime error of the store", func(t *testing.T) {
		s := &fakeStore{err: &native.RuntimeError{Class: "/RT/VALUE_ERROR", Text: "bad value"}}
		_, err := callWith(t, image, vm.Options{Entities: s}, api, "DISCARD")
		var e *vm.Exception
		if !errors.As(err, &e) || e.Class != "/RT/VALUE_ERROR" || e.Text != "bad value" {
			t.Fatalf("%v", err)
		}
	})

	t.Run("no store", func(t *testing.T) {
		_, err := callWith(t, image, vm.Options{}, api, "DISCARD")
		if err == nil || !strings.Contains(err.Error(), "no transaction buffer") {
			t.Fatalf("%v", err)
		}
	})
}
