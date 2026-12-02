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

package testrun_test

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/lang/build"
	"github.com/tim-riep/go-runtime/lang/syntax"
	"github.com/tim-riep/go-runtime/lang/testrun"
	"github.com/tim-riep/go-runtime/vm"
)

var sources = map[string]string{
	"src/CALC.class": `public class /TRTR/CALC
public static method HALF(n: INT4) returns INT4
  return n / 2
end
end
`,
	"src/CALC_TEST.class": `public test class /TRTR/CALC_TEST
public test method PASSES()
  log info "half of 4"
  assert /TRTR/CALC.HALF(4) = 2
end
public test method FAILS()
  assert /TRTR/CALC.HALF(5) = 3, "rounds up"
end
public test method RAISES()
  var a: array of INT4 = []
  assert a[1] = 0
end
public method HELPER()
end
end
`,
}

// image builds the package TRTR, with its test classes when tests is set.
func image(t *testing.T, tests bool) *vm.Image {
	t.Helper()
	fsys := fstest.MapFS{"manifest.json": {Data: []byte(`{"id":"TRTR","version":"1.0.0","languageVersion":1}`)}}
	for path, text := range sources {
		out, errs := syntax.Format(path, text)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", path, errs)
		}
		fsys[path] = &fstest.MapFile{Data: []byte(out)}
	}
	pkg, err := pkgload.Load(fsys, "mem")
	if err != nil {
		t.Fatal(err)
	}
	r := build.Package(pkg, nil)
	for _, d := range r.Errors() {
		t.Error(d)
	}
	if !r.OK() {
		t.FailNow()
	}
	img, err := r.Image(tests)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// TestRun runs the test class; the lines are those of the canonical form,
// which puts a blank line between the methods.
func TestRun(t *testing.T) {
	results, err := testrun.Run(context.Background(), image(t, true), "TRTR", vm.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 {
		t.Fatalf("%d results: %+v", len(results), results)
	}
	byName := map[string]testrun.Result{}
	for _, r := range results {
		if r.Class != "/TRTR/CALC_TEST" {
			t.Fatalf("class %s", r.Class)
		}
		byName[r.Method] = r
	}
	pass := byName["PASSES"]
	if !pass.Passed || pass.Message != "" || len(pass.Log) != 1 || pass.Log[0].Text != "half of 4" {
		t.Fatalf("PASSES: %+v", pass)
	}
	fail := byName["FAILS"]
	if fail.Passed || fail.Message != "/RT/ASSERTION_FAILED: rounds up" || fail.Line != 9 || !strings.HasSuffix(fail.File, "src/CALC_TEST.class") {
		t.Fatalf("FAILS: %+v", fail)
	}
	raise := byName["RAISES"]
	if raise.Passed || !strings.HasPrefix(raise.Message, "/RT/INDEX_ERROR: ") || raise.Line != 14 {
		t.Fatalf("RAISES: %+v", raise)
	}
}

func TestRunErrors(t *testing.T) {
	if _, err := testrun.Run(context.Background(), image(t, false), "TRTR", vm.Options{}); err == nil || !strings.Contains(err.Error(), "without test classes") {
		t.Fatalf("without tests: %v", err)
	}
	if _, err := testrun.Run(context.Background(), image(t, true), "TRXX", vm.Options{}); err == nil || !strings.Contains(err.Error(), "no package TRXX") {
		t.Fatalf("unknown package: %v", err)
	}
	// A wrap sees every test method and can stop it.
	calls := 0
	results, err := testrun.RunEach(context.Background(), image(t, true), "TRTR", vm.Options{}, func(ctx context.Context, o vm.Options, run func(vm.Options) error) error {
		calls++
		if calls == 1 {
			return context.Canceled
		}
		return run(o)
	})
	if err != nil || calls != 3 || results[0].Passed || results[0].Message != context.Canceled.Error() {
		t.Fatalf("%d calls, %+v, %v", calls, results, err)
	}
}
