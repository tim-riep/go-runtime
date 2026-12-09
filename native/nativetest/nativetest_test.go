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

package nativetest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/lang/build"
	"github.com/tim-riep/go-runtime/lang/bytecode"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/native"
	"github.com/tim-riep/go-runtime/native/gen"
	"github.com/tim-riep/go-runtime/vm"
)

func load(t *testing.T, reg *native.Registry) (*build.Result, *vm.Machine) {
	t.Helper()
	dir := filepath.Join(testutil.ModuleRoot(t), "testdata", "lang", "native", "TRTEST")
	pkg, err := pkgload.Load(os.DirFS(dir), dir)
	if err != nil {
		t.Fatal(err)
	}
	r := build.PackageWith(pkg, nil, reg)
	if !r.OK() {
		t.Fatal(r.Diagnostics)
	}
	image, err := r.Image(false)
	if err != nil {
		t.Fatal(err)
	}
	m, err := vm.New(image, vm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r, m
}

func call(t *testing.T, m *vm.Machine, method string, args ...string) (string, error) {
	t.Helper()
	return callClass(t, m, "/TRTEST/NATIVES", method, args...)
}

func callClass(t *testing.T, m *vm.Machine, class, method string, args ...string) (string, error) {
	t.Helper()
	raw := make([]json.RawMessage, len(args))
	for i, a := range args {
		raw[i] = json.RawMessage(a)
	}
	out, err := m.CallJSON(context.Background(), class, method, raw)
	return string(out), err
}

// TestBoundary passes structs, arrays, null, "" and DEC to native methods
// and back.
func TestBoundary(t *testing.T) {
	_, m := load(t, Registry)
	for _, c := range []struct {
		method string
		args   []string
		want   string
	}{
		{"ECHO", []string{`{"CODE":"A1","NAME":"abc","NOTE":"","AMOUNT":"1.50","DUE":null,"STATUS":"OPEN"}`},
			`{"CODE":"A1","NAME":"ABC","NOTE":"!","AMOUNT":"1.50","DUE":null,"STATUS":"CLOSED"}`},
		{"ECHO", []string{`{"CODE":"A2","NAME":"x","NOTE":null,"AMOUNT":"0.00","DUE":"2026-11-07","STATUS":"CLOSED"}`},
			`{"CODE":"A2","NAME":"X","NOTE":null,"AMOUNT":"0.00","DUE":"2026-11-07","STATUS":"CLOSED"}`},
		{"ECHO_ALL", []string{`[{"CODE":"A","NAME":"a","AMOUNT":"1.00","STATUS":"OPEN"},{"CODE":"B","NAME":"b","AMOUNT":"2.00","STATUS":"OPEN"}]`},
			`[{"CODE":"B","NAME":"b","NOTE":null,"AMOUNT":"2.00","DUE":null,"STATUS":"OPEN"},{"CODE":"A","NAME":"a","NOTE":null,"AMOUNT":"1.00","DUE":null,"STATUS":"OPEN"}]`},
		{"ECHO_ALL", []string{`[]`}, `[]`},
		{"TEXT", []string{`null`}, `null`},
		{"TEXT", []string{`""`}, `"[]"`},
		{"DOUBLE", []string{`"12.34"`}, `"24.68"`},
		{"FAIL_CODE", []string{`7`}, `7`},
	} {
		got, err := call(t, m, c.method, c.args...)
		if err != nil || got != c.want {
			t.Errorf("%s(%s) = %s, %v; want %s", c.method, strings.Join(c.args, ", "), got, err, c.want)
		}
	}
}

// TestErrors maps errors of implementations to exceptions; a panic does
// not stop the machine.
func TestErrors(t *testing.T) {
	_, m := load(t, Registry)
	for _, c := range []struct {
		method, class, text string
	}{
		{"FAIL", "/TRTEST/FAILED", "failed with code"},
		{"UNDECLARED", "/RT/NATIVE_ERROR", "raised /TRTEST/FAILED, which the method does not declare"},
		{"BROKEN", "/RT/NATIVE_ERROR", "/TRTEST/NATIVES.BROKEN: the disk is full"},
		{"PANIC", "/RT/NATIVE_ERROR", "panic: something impossible"},
		{"BAD_CODE", "/RT/VALUE_ERROR", ""},
	} {
		args := []string{}
		if c.method == "FAIL" {
			args = []string{"3"}
		}
		_, err := call(t, m, c.method, args...)
		var e *vm.Exception
		if !errors.As(err, &e) || e.Class != c.class || !strings.Contains(e.Text, c.text) {
			t.Errorf("%s: %v; want %s with %q", c.method, err, c.class, c.text)
		}
	}
	if got, err := call(t, m, "TEXT", `"after"`); err != nil || got != `"[after]"` {
		t.Errorf("after the panic: %s, %v", got, err)
	}
}

// TestDateRange checks that a DATE or TIMESTAMP a native method returns
// outside of the years 0001 to 9999 fails with /RT/VALUE_ERROR.
func TestDateRange(t *testing.T) {
	_, m := load(t, Registry)
	for _, c := range []struct{ method, arg, want string }{
		{"DATE_OF_DAYS", "-719162", `"0001-01-01"`},
		{"DATE_OF_DAYS", "2932896", `"9999-12-31"`},
		{"TIMESTAMP_OF_SECONDS", "-62135596800", `"0001-01-01T00:00:00Z"`},
		{"TIMESTAMP_OF_SECONDS", "253402300799", `"9999-12-31T23:59:59Z"`},
	} {
		if got, err := call(t, m, c.method, c.arg); err != nil || got != c.want {
			t.Errorf("%s(%s): %s, %v; want %s", c.method, c.arg, got, err, c.want)
		}
	}
	for _, c := range []struct{ method, arg string }{
		{"DATE_OF_DAYS", "-719163"},
		{"DATE_OF_DAYS", "2932897"},
		{"DATE_OF_DAYS", "9223372036854775807"},
		{"TIMESTAMP_OF_SECONDS", "253402300800"},
		{"TIMESTAMP_OF_SECONDS", "-62135596801"},
		{"TIMESTAMP_OF_SECONDS", "4611686018427387904"},
	} {
		_, err := call(t, m, c.method, c.arg)
		var e *vm.Exception
		if !errors.As(err, &e) || e.Class != "/RT/VALUE_ERROR" || !strings.Contains(e.Text, "0001 to 9999") {
			t.Errorf("%s(%s): %v", c.method, c.arg, err)
		}
	}
}

// TestInvalidUTF8 checks that a text in the VM is always valid UTF-8: a
// native method that returns other bytes, in a STRING, an optional, a
// structure or an array, fails with a catchable /RT/VALUE_ERROR; the
// arguments of an exception it raises get U+FFFD for those bytes and the
// exception keeps its declared class. JSON arguments with invalid UTF-8
// or a lone surrogate escape are rejected.
func TestInvalidUTF8(t *testing.T) {
	_, m := load(t, Registry)
	for _, method := range []string{"HEX_TEXT", "HEX_OPTIONAL", "HEX_ITEM", "HEX_ITEMS"} {
		for _, h := range []string{`"ff"`, `"41c3"`, `"eda080"`} {
			_, err := call(t, m, method, h)
			var e *vm.Exception
			if !errors.As(err, &e) || e.Class != "/RT/VALUE_ERROR" || !strings.Contains(e.Text, "not valid UTF-8") {
				t.Errorf("%s(%s): %v", method, h, err)
			}
		}
	}
	for method, want := range map[string]string{
		"HEX_TEXT": `"Ä"`, "HEX_OPTIONAL": `"Ä"`, "HEX_CAUGHT": `"Ä"`,
	} {
		if got, err := call(t, m, method, `"c384"`); err != nil || got != want {
			t.Errorf("%s(Ä): %s, %v", method, got, err)
		}
	}
	for method, class := range map[string]string{"HEX_FAIL": "/TRTEST/FAILED", "HEX_ITEMS_FAIL": "/TRTEST/ITEMS_FAILED"} {
		_, err := call(t, m, method, `"41ff42"`)
		var e *vm.Exception
		if !errors.As(err, &e) || e.Class != class || e.Text != "A\uFFFDB" {
			t.Errorf("%s: %v", method, err)
		}
	}
	if got, err := call(t, m, "HEX_FAIL_CAUGHT", `"41ff42"`); err != nil || got != "\"A\uFFFDB|A\uFFFDB|A\uFFFDB\"" {
		t.Errorf("HEX_FAIL_CAUGHT: %s, %v", got, err)
	}
	if got, err := call(t, m, "HEX_FAIL_CAUGHT", `"41ff"`); err != nil || got != "\"A\uFFFD|A\uFFFD|A\uFFFD\"" {
		t.Errorf("HEX_FAIL_CAUGHT: %s, %v", got, err)
	}
	// The repair is only for exceptions: results fail again afterwards.
	if _, err := call(t, m, "HEX_TEXT", `"ff"`); err == nil || !strings.Contains(err.Error(), "not valid UTF-8") {
		t.Errorf("HEX_TEXT after an exception: %v", err)
	}
	if got, err := call(t, m, "HEX_TEXT", `""`); err != nil || got != `""` {
		t.Errorf("HEX_TEXT(empty): %s, %v", got, err)
	}
	if got, err := call(t, m, "HEX_CAUGHT", `"41ff"`); err != nil || got != `"VALUE_ERROR"` {
		t.Errorf("HEX_CAUGHT: %s, %v", got, err)
	}
	for _, arg := range []string{"\"\xff\"", `"\ud800"`, `"x\udc00"`} {
		_, err := call(t, m, "TEXT", arg)
		var e *vm.Exception
		if err == nil || errors.As(err, &e) || !strings.Contains(err.Error(), "UTF-8") && !strings.Contains(err.Error(), "surrogate") {
			t.Errorf("TEXT(%q): %v", arg, err)
		}
	}
	if _, err := call(t, m, "ECHO", `{"CODE":"A1","NAME":"\udbff","AMOUNT":"1.00","STATUS":"OPEN"}`); err == nil {
		t.Error("ECHO with a lone surrogate accepted")
	}
	if got, err := call(t, m, "TEXT", `"\ud83d\ude00"`); err != nil || got != "\"[\U0001F600]\"" {
		t.Errorf("TEXT(pair): %s, %v", got, err)
	}
}

// TestLinkChecksGoTypes rejects an implementation whose Go types do not
// fit the declaration.
func TestLinkChecksGoTypes(t *testing.T) {
	reg := native.NewRegistry()
	reg.RegisterClass("TRTEST", "/TRTEST/COUNTER", (*Counter)(nil))
	for _, m := range Registry.Methods() {
		mm := *m
		if mm.Method == "DOUBLE" {
			mm.Func = func(c *native.Context, amount int64) (int64, error) { return amount, nil }
		}
		reg.Register(mm)
	}
	r, _ := load(t, Registry)
	pr, err := r.Compile(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	kernel, _ := build.KernelProgram()
	if _, err := vm.LinkWith(0, reg, kernel, pr); err == nil || !strings.Contains(err.Error(), "DOUBLE, parameter 1: needs dec.Dec, not int64") {
		t.Errorf("link: %v", err)
	}
}

// TestGeneratedTypes checks that types_gen.go is up to date.
func TestGeneratedTypes(t *testing.T) {
	r, _ := load(t, Registry)
	src, err := gen.Generate(r.Program, "nativetest")
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile("types_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(have) != string(src) {
		t.Error("types_gen.go is outdated; run go generate ./native/nativetest")
	}
}

// TestNativeClass uses objects of a native class: code holds them and
// calls their methods; closing them frees them, and the objects left
// open are freed at the end.
func TestNativeClass(t *testing.T) {
	_, m := load(t, Registry)
	if got, err := callClass(t, m, "/TRTEST/COUNTER", "SUM", "10", "3"); err != nil || got != "33" {
		t.Errorf("SUM = %s, %v", got, err)
	}
	_, err := callClass(t, m, "/TRTEST/COUNTER", "AFTER_CLOSE")
	var e *vm.Exception
	if !errors.As(err, &e) || e.Class != "/RT/NATIVE_ERROR" || !strings.Contains(e.Text, "was released") {
		t.Errorf("AFTER_CLOSE: %v", err)
	}
	before := Closed.Load()
	if _, err := callClass(t, m, "/TRTEST/COUNTER", "LEAVE_OPEN", "3"); err != nil {
		t.Fatal(err)
	}
	if err := m.ReleaseHandles(); err != nil {
		t.Fatal(err)
	}
	// SUM left one counter open and LEAVE_OPEN three; AFTER_CLOSE closed
	// its own already.
	if n := Closed.Load() - before; n != 4 {
		t.Errorf("released %d counters", n)
	}
	// Objects of native classes cannot leave or enter through JSON.
	if _, err := callClass(t, m, "/TRTEST/COUNTER", "START", "1"); err == nil {
		t.Error("rt run returned an object of a native class")
	}
}

// TestLimits stops native methods at the time limit of the execution and
// of the method, and inputs above the maximum size.
func TestLimits(t *testing.T) {
	r, _ := load(t, Registry)
	image, err := r.Image(false)
	if err != nil {
		t.Fatal(err)
	}
	m, err := vm.New(image, vm.Options{MaxNativeInput: 8})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = m.CallJSON(ctx, "/TRTEST/NATIVES", "SLOW", nil)
	var le *vm.LimitError
	if !errors.As(err, &le) || le.Limit != "time limit" || time.Since(start) > 5*time.Second {
		t.Errorf("SLOW: %v", err)
	}
	_, err = call(t, m, "SLOW_LIMITED")
	var e *vm.Exception
	if !errors.As(err, &e) || e.Class != "/RT/NATIVE_ERROR" || !strings.Contains(e.Text, "time limit of 50ms") {
		t.Errorf("SLOW_LIMITED: %v", err)
	}
	if got, err := call(t, m, "SIZE", `"AAAA"`); err != nil || got != "3" {
		t.Errorf("SIZE of 3 bytes: %s, %v", got, err)
	}
	_, err = call(t, m, "SIZE", `"AAAAAAAAAAAA"`)
	if !errors.As(err, &e) || e.Class != "/RT/INPUT_TOO_LARGE" || !strings.Contains(e.Text, "the data has 9 bytes, more than the limit of 8") {
		t.Errorf("SIZE of 9 bytes: %v", err)
	}
}

// TestCapabilities requires the capability clock in the manifest of a
// package that calls a method of a kernel package with it, directly or
// through a wrapper of the kernel package.
func TestCapabilities(t *testing.T) {
	trtest, _ := load(t, Registry)
	prog, err := trtest.Compile(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if mr, _ := prog.Method("/TRTEST/NATIVES", "TICK_TWICE"); len(mr.Capabilities) != 1 || mr.Capabilities[0] != "clock" {
		t.Fatalf("capabilities of the wrapper: %v", mr.Capabilities)
	}
	dir := filepath.Join(testutil.ModuleRoot(t), "testdata", "lang", "native", "TRCAP")
	check := func(caps []string) *build.Result {
		pkg, err := pkgload.Load(os.DirFS(dir), dir)
		if err != nil {
			t.Fatal(err)
		}
		pkg.Manifest.Capabilities = caps
		schema, err := build.Schema(pkg, []*model.Package{trtest.Package})
		if err != nil {
			t.Fatal(err)
		}
		return build.CheckPackageOpts(pkg, schema, build.Options{Natives: Registry, Programs: map[model.PackageID]*bytecode.Program{"TRTEST": prog}})
	}
	r := check(nil)
	var msgs []string
	for _, d := range r.Errors() {
		if d.Code == "capability" {
			msgs = append(msgs, d.String())
		}
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0], "/TRTEST/NATIVES.TICK needs the capability clock; add it to capabilities in the manifest") ||
		!strings.Contains(msgs[1], "TICK_TWICE needs the capability clock") {
		t.Errorf("without capability: %v", r.Diagnostics)
	}
	if r := check([]string{"clock"}); !r.OK() {
		t.Errorf("with capability: %v", r.Diagnostics)
	}
}
