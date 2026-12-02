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

package compile_test

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/lang/build"
	"github.com/tim-riep/go-runtime/lang/bytecode"
	"github.com/tim-riep/go-runtime/lang/compile"
	"github.com/tim-riep/go-runtime/lang/syntax"
	"github.com/tim-riep/go-runtime/lang/types"
)

// check parses and checks a package TRCO with the given source files.
func check(t *testing.T, files map[string]string) (*types.Program, map[string]string) {
	t.Helper()
	fsys := fstest.MapFS{
		"manifest.json":            {Data: []byte(`{"id":"TRCO","version":"1.0.0","languageVersion":1}`)},
		"schema/domains/TEXT.json": {Data: []byte(`{"name":"/TRCO/TEXT","type":"STRING"}`)},
		"schema/structures/ITEM.json": {Data: []byte(`{"name":"/TRCO/ITEM","texts":{"en":{"label":"Item"}},"components":[
			{"name":"NAME","domain":"/TRCO/TEXT","notNull":true},{"name":"NOTE","domain":"/TRCO/TEXT"}]}`)},
	}
	sources := map[string]string{}
	for path, text := range files {
		out, errs := syntax.Format(path, text)
		if len(errs) > 0 {
			t.Fatalf("%s: %v", path, errs)
		}
		fsys[path] = &fstest.MapFile{Data: []byte(out)}
		sources[path] = out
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
	return r.Program, sources
}

// compileWith compiles a checked program against the kernel.
func compileWith(t *testing.T, tp *types.Program, opts compile.Options) *bytecode.Program {
	t.Helper()
	kernel, err := build.KernelProgram()
	if err != nil {
		t.Fatal(err)
	}
	opts.Imports = []*bytecode.Program{kernel}
	p, err := compile.Compile(tp, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Verify(); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestListings compiles small methods and compares their listings with
// testdata/golden/compile. After an intended change to the code the
// compiler generates, refresh them with: go test ./lang/compile -update
func TestListings(t *testing.T) {
	kernel, err := build.KernelProgram()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, body string }{
		{"decimal-constants", `public static method RUN(a: DEC(15,2)) returns DEC(15,4)
  return a * 1.5 + 2 / 4 - 0.25
end`},
		{"if-else", `public static method RUN(a: INT4) returns STRING
  if a < 0
    return "negative"
  elseif a = 0
    return "zero"
  else
    return "positive"
  end
end`},
		{"loop-break", `public static method RUN(n: INT4) returns INT4
  var s = 0
  for i from 1 to n
    if s > 100
      break
    end
    s = s + i
  end
  while s > 10
    s = s - 10
  end
  return s
end`},
		{"try-catch-finally", `public static method RUN(a: INT4) returns STRING
  var out = ""
  try
    out = "{10 / a}"
  catch e: /RT/DIVISION_BY_ZERO
    out = e.MESSAGE()
  finally
    out = out + "."
  end
  return out
end`},
		{"closure", `public static method RUN(n: INT4) returns array of INT4
  var k = n * 2
  var f = function (x: INT4) => x + k
  return [1, 2].MAP(f)
end`},
		{"interpolation", `public static method RUN(name: STRING?, n: INT8) returns STRING
  return "{name default "nobody"} has {n} items"
end`},
		{"struct-copy", `public static method RUN() returns array of /TRCO/ITEM
  var a = new /TRCO/ITEM(NAME: "a")
  var b = a
  b.NOTE = ""
  return [a, b]
end`},
	} {
		t.Run(c.name, func(t *testing.T) {
			tp, sources := check(t, map[string]string{"src/C.class": "public class /TRCO/C\n" + c.body + "\nend\n"})
			p := compileWith(t, tp, compile.Options{Sources: sources, LanguageVersion: 1})
			m, ok := p.Method("/TRCO/C", "RUN")
			if !ok {
				t.Fatal("no method RUN")
			}
			f := &p.Funcs[bytecode.RefIndex(m.Func)]
			imports := func(slot int) *bytecode.Program {
				if slot == 1 {
					return kernel
				}
				return nil
			}
			listing := bytecode.Listing(p, f, imports, func(path string) []string {
				return strings.Split(sources[path], "\n")
			})
			testutil.Golden(t, "compile/"+c.name+".txt", listing)
		})
	}
}

func TestOptions(t *testing.T) {
	files := map[string]string{
		"src/C.class":      "public class /TRCO/C\npublic static method ONE() returns INT4\n  return 1\nend\nend\n",
		"src/C_TEST.class": "public test class /TRCO/C_TEST\npublic test method ONE()\n  assert /TRCO/C.ONE() = 1\nend\nend\n",
	}
	tp, sources := check(t, files)

	shipped := compileWith(t, tp, compile.Options{Sources: sources, LanguageVersion: 1})
	if shipped.Tests || shipped.Class("/TRCO/C_TEST") != -1 || shipped.Class("/TRCO/C") == -1 {
		t.Fatalf("without tests: Tests %v, classes %v", shipped.Tests, shipped.Classes)
	}
	tested := compileWith(t, tp, compile.Options{Tests: true, Sources: sources, LanguageVersion: 7})
	if !tested.Tests || tested.Class("/TRCO/C_TEST") == -1 || !tested.Classes[tested.Class("/TRCO/C_TEST")].Test {
		t.Fatalf("with tests: Tests %v, classes %v", tested.Tests, tested.Classes)
	}
	if shipped.LanguageVersion != 1 || tested.LanguageVersion != 7 {
		t.Fatalf("language versions %d and %d", shipped.LanguageVersion, tested.LanguageVersion)
	}
	if len(tested.Imports) != 1 || tested.Imports[0] != "RT" {
		t.Fatalf("imports %v", tested.Imports)
	}
	if len(tested.Files) == 0 {
		t.Fatal("no files")
	}
	for _, f := range tested.Files {
		text, ok := sources[f.Path]
		if !ok {
			t.Fatalf("unknown file %s", f.Path)
		}
		sum := sha256.Sum256([]byte(text))
		if f.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("%s: hash %s", f.Path, f.SHA256)
		}
	}
	// The same input compiles to the same program.
	again := compileWith(t, tp, compile.Options{Tests: true, Sources: sources, LanguageVersion: 7})
	if string(bytecode.Encode(again)) != string(bytecode.Encode(tested)) {
		t.Fatal("the compiler is not deterministic")
	}
}
