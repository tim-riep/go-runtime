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

package bytecode_test

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/internal/testutil"
	_ "github.com/tim-riep/go-runtime/kernel" // registers the native methods of the kernel packages
	"github.com/tim-riep/go-runtime/kernelpkg"
	"github.com/tim-riep/go-runtime/lang/build"
	"github.com/tim-riep/go-runtime/lang/bytecode"
	"github.com/tim-riep/go-runtime/lang/syntax"
	"github.com/tim-riep/go-runtime/model"
)

// packageDirs returns the folders with a manifest below examples/,
// packages/ and kernelpkg/.
func packageDirs(t *testing.T) []string {
	t.Helper()
	root := testutil.ModuleRoot(t)
	var dirs []string
	for _, top := range []string{"examples", "packages", "kernelpkg"} {
		n := len(dirs)
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && d.Name() == pkgload.ManifestFile {
				dirs = append(dirs, filepath.Dir(path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(dirs) == n {
			t.Fatalf("no package below %s", top)
		}
	}
	sort.Strings(dirs)
	return dirs
}

// loadDir loads the package in dir without the other things beside it,
// such as the sources of a user interface.
func loadDir(t *testing.T, dir string) *model.Package {
	t.Helper()
	pkg, err := pkgload.Load(pkgload.TopLevelOnly(os.DirFS(dir)), dir)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

// buildDir compiles the package in dir with its test classes. Required
// packages come from index, by ID, or from the kernel; unlike build.Dir
// this finds packages of other folders, so examples that require packages
// of packages/ and the second version of an example build too.
func buildDir(t *testing.T, dir string, index map[model.PackageID]string) *bytecode.Program {
	t.Helper()
	pkg := loadDir(t, dir)
	var deps []*model.Package
	seen := map[model.PackageID]bool{pkg.Manifest.ID: true}
	var visit func(p *model.Package)
	visit = func(p *model.Package) {
		for _, r := range p.Manifest.Requires {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			var dep *model.Package
			if d, ok := index[r.ID]; ok {
				dep = loadDir(t, d)
			} else if kernelpkg.Is(r.ID) {
				var err error
				if dep, err = kernelpkg.Load(r.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Fatalf("%s requires the unknown package %s", p.Manifest.ID, r.ID)
			}
			visit(dep)
			deps = append(deps, dep)
		}
	}
	visit(pkg)
	schema, err := build.Schema(pkg, deps)
	if err != nil {
		t.Fatal(err)
	}
	programs := map[model.PackageID]*bytecode.Program{}
	for _, dep := range deps {
		if len(dep.Sources) == 0 {
			continue
		}
		dr := build.CheckPackageOpts(dep, schema, build.Options{Programs: programs})
		if !dr.OK() {
			t.Fatalf("%s: %v", dep.Manifest.ID, dr.Errors())
		}
		p, err := dr.Compile(false, programs)
		if err != nil {
			t.Fatal(err)
		}
		programs[dep.Manifest.ID] = p
	}
	r := build.CheckPackageOpts(pkg, schema, build.Options{Programs: programs})
	for _, d := range r.Errors() {
		t.Error(d)
	}
	if !r.OK() {
		t.FailNow()
	}
	p, err := r.Compile(true, programs)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// small compiles a package of one class in memory.
func small(t *testing.T, class string) *bytecode.Program {
	t.Helper()
	src, errs := syntax.Format("src/C.class", class)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	pkg, err := pkgload.Load(fstest.MapFS{
		"manifest.json": {Data: []byte(`{"id":"TRBC","version":"1.0.0","languageVersion":1}`)},
		"src/C.class":   {Data: []byte(src)},
	}, "mem")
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
	p, err := r.Compile(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const smallClass = `public class /TRBC/C
public static method SUM(n: INT4) returns STRING
  var s = 0
  for i from 1 to n
    if i mod 2 = 0
      continue
    end
    s = s + i
  end
  try
    return "sum {s}"
  catch e: /RT/RUNTIME_ERROR
    return "none"
  end
end
end
`

// roundTrip encodes p, decodes it and encodes it again.
func roundTrip(t *testing.T, p *bytecode.Program) {
	t.Helper()
	b := bytecode.Encode(p)
	q, err := bytecode.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if b2 := bytecode.Encode(q); !bytes.Equal(b, b2) {
		t.Fatalf("the encoding changes after decoding: %d and %d bytes", len(b), len(b2))
	}
	if err := q.Verify(); err != nil {
		t.Fatal(err)
	}
}

func TestEncodeDecodeKernel(t *testing.T) {
	p, err := build.KernelProgram()
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, p)
}

func TestEncodeDecodePackages(t *testing.T) {
	dirs := packageDirs(t)
	// The index of packages by ID; a package that exists twice, such as an
	// example in a later version, is found in its first folder.
	index := map[model.PackageID]string{}
	for _, dir := range dirs {
		if strings.Contains(filepath.ToSlash(dir), "/upgrade/") {
			continue
		}
		id := loadDir(t, dir).Manifest.ID
		if _, ok := index[id]; ok {
			t.Fatalf("package %s exists twice", id)
		}
		index[id] = dir
	}
	// TRFRONTEND requires TRUI, which the tests provide.
	index["TRUI"] = filepath.Join(testutil.ModuleRoot(t), "testdata", "frontend", "TRUI")
	for _, dir := range dirs {
		rel, _ := filepath.Rel(testutil.ModuleRoot(t), dir)
		t.Run(filepath.ToSlash(rel), func(t *testing.T) {
			roundTrip(t, buildDir(t, dir, index))
		})
	}
}

// decodeSafely decodes b and reports a panic as an error. A program that
// decodes must encode the same way twice.
func decodeSafely(b []byte) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	q, derr := bytecode.Decode(b)
	if derr != nil {
		return nil
	}
	if !bytes.Equal(bytecode.Encode(q), bytecode.Encode(q)) {
		return fmt.Errorf("the encoding is not deterministic")
	}
	return nil
}

// TestDecodeDamaged decodes truncated and changed programs: they are
// rejected or decode to a valid program, but never panic. A changed byte
// may decode, for example inside a string constant.
func TestDecodeDamaged(t *testing.T) {
	b := bytecode.Encode(small(t, smallClass))
	for n := 0; n < len(b); n++ {
		if err := decodeSafely(b[:n]); err != nil {
			t.Fatalf("prefix of %d bytes: %v", n, err)
		}
		if _, err := bytecode.Decode(b[:n]); err == nil {
			t.Fatalf("the prefix of %d bytes decodes", n)
		}
	}
	for i := range b {
		for _, x := range []byte{0x01, 0x80, 0xff} {
			c := bytes.Clone(b)
			c[i] ^= x
			if err := decodeSafely(c); err != nil {
				t.Fatalf("byte %d xor %#x: %v", i, x, err)
			}
		}
	}

	kernel, err := build.KernelProgram()
	if err != nil {
		t.Fatal(err)
	}
	k := bytecode.Encode(kernel)
	const samples = 2000
	for s := 0; s < samples; s++ {
		i := s * len(k) / samples
		if err := decodeSafely(k[:i]); err != nil {
			t.Fatalf("kernel prefix of %d bytes: %v", i, err)
		}
		c := bytes.Clone(k)
		c[i] ^= 0xff
		if err := decodeSafely(c); err != nil {
			t.Fatalf("kernel byte %d changed: %v", i, err)
		}
	}
	if _, err := bytecode.Decode(append(bytes.Clone(b), 0)); err == nil {
		t.Fatal("data after the program is accepted")
	}
}

// valid returns a small valid program: F loads a string constant into its
// local and returns it; G is a class with one method.
func valid() *bytecode.Program {
	return &bytecode.Program{
		Package: "TRBC",
		Strings: []string{"x"},
		Types: []bytecode.TypeDesc{
			{Kind: bytecode.TString},
			{Kind: bytecode.TStruct, Name: "/TRBC/ROW", Layout: 0},
		},
		Layouts: []bytecode.Layout{{Name: "/TRBC/ROW"}},
		Classes: []bytecode.Class{{Name: "/TRBC/C", Base: -1, Layout: -1, Statics: -1, Ctor: -1, Init: -1,
			VTable: []bytecode.Ref{0}, VSlots: []string{"F"}}},
		Funcs: []bytecode.Func{{Name: "/TRBC/C.F", Locals: 1, Result: 0, Code: []int32{
			int32(bytecode.CONST_STR), 0,
			int32(bytecode.STORE), 0,
			int32(bytecode.LOAD), 0,
			int32(bytecode.JUMP), 10,
			int32(bytecode.NOP), int32(bytecode.NOP),
			int32(bytecode.RETURN_VALUE),
		}, Handlers: []bytecode.Handler{{Start: 0, End: 6, Target: 10, Class: 0}}}},
		Queries: []bytecode.Query{{Kind: bytecode.QSelect, Table: "/TRBC/ROWS", Row: 1, Where: -1}},
	}
}

func TestVerify(t *testing.T) {
	if err := valid().Verify(); err != nil {
		t.Fatalf("the valid program: %v", err)
	}
	end := valid()
	end.Funcs[0].Code[7] = 11 // a jump to the end of the code
	end.Funcs[0].Handlers[0].End = 11
	if err := end.Verify(); err != nil {
		t.Fatalf("a jump to the end: %v", err)
	}
	code := func(p *bytecode.Program) []int32 { return p.Funcs[0].Code }
	for _, c := range []struct {
		name     string
		change   func(p *bytecode.Program)
		contains string
	}{
		{"invalid opcode", func(p *bytecode.Program) { code(p)[8] = 255 }, "invalid instruction at 8"},
		{"negative opcode", func(p *bytecode.Program) { code(p)[8] = -1 }, "invalid instruction at 8"},
		{"missing operand", func(p *bytecode.Program) { p.Funcs[0].Code = append(code(p), int32(bytecode.LOAD)) }, "invalid instruction at 11"},
		{"jump past the end", func(p *bytecode.Program) { code(p)[7] = 12 }, "invalid operand of JUMP at 6"},
		{"negative jump", func(p *bytecode.Program) { code(p)[7] = -1 }, "invalid operand of JUMP"},
		{"jump into an operand", func(p *bytecode.Program) { code(p)[7] = 1 }, "jump at 6 into the middle of an instruction"},
		{"loop exit into an operand", func(p *bytecode.Program) {
			p.Funcs[0].Code = append(code(p), int32(bytecode.FOR_TEST), 0, 0, 0, 5)
		}, "jump at 11 into the middle of an instruction"},
		{"cursor exit into an operand", func(p *bytecode.Program) {
			code(p)[8], code(p)[9] = int32(bytecode.DB_NEXT), 3
		}, "jump at 8 into the middle of an instruction"},
		{"handler target in an operand", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].Target = 3 }, "invalid exception handler"},
		{"handler start in an operand", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].Start = 1 }, "invalid exception handler"},
		{"handler end in an operand", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].End = 5 }, "invalid exception handler"},
		{"handler end before start", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].Start = 8 }, "invalid exception handler"},
		{"handler end past the code", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].End = 12 }, "invalid exception handler"},
		{"string out of range", func(p *bytecode.Program) { code(p)[1] = 1 }, "invalid operand of CONST_STR at 0"},
		{"local out of range", func(p *bytecode.Program) { code(p)[3] = 1 }, "invalid operand of STORE at 2"},
		{"function out of range", func(p *bytecode.Program) {
			p.Funcs[0].Code = append([]int32{int32(bytecode.CALL), 5, 0}, code(p)...)
		}, "invalid operand of CALL at 0"},
		{"type out of range", func(p *bytecode.Program) {
			p.Funcs[0].Code = append([]int32{int32(bytecode.ZERO), 2}, code(p)...)
		}, "invalid operand of ZERO at 0"},
		{"class out of range", func(p *bytecode.Program) {
			p.Funcs[0].Code = append([]int32{int32(bytecode.NEW_OBJ), 1}, code(p)...)
		}, "invalid operand of NEW_OBJ at 0"},
		{"import beyond the imports", func(p *bytecode.Program) {
			p.Funcs[0].Code = append([]int32{int32(bytecode.NEW_OBJ), int32(bytecode.MakeRef(1, 0))}, code(p)...)
		}, "invalid operand of NEW_OBJ at 0"},
		{"query out of range", func(p *bytecode.Program) {
			p.Funcs[0].Code = append([]int32{int32(bytecode.DB_QUERY), 1}, code(p)...)
		}, "invalid operand of DB_QUERY at 0"},
		{"handler target", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].Target = 11 }, "invalid exception handler"},
		{"handler class", func(p *bytecode.Program) { p.Funcs[0].Handlers[0].Class = 1 }, "invalid exception handler"},
		{"raised class", func(p *bytecode.Program) { p.Funcs[0].Raises = []bytecode.Ref{3} }, "invalid exception class"},
		{"method table", func(p *bytecode.Program) { p.Classes[0].VTable[0] = 1 }, "invalid method table"},
		{"method slots", func(p *bytecode.Program) { p.Classes[0].VSlots = nil }, "invalid method table"},
		{"query row type", func(p *bytecode.Program) { p.Queries[0].Row = 0 }, "invalid query on /TRBC/ROWS"},
		{"optional query row", func(p *bytecode.Program) { p.Types[1].Optional = true }, "invalid query"},
		{"query condition", func(p *bytecode.Program) { p.Queries[0].Where = 0 }, "invalid query"},
		{"query kind", func(p *bytecode.Program) { p.Queries[0].Kind = 0 }, "invalid query"},
		{"transform", func(p *bytecode.Program) {
			p.Transforms = []bytecode.Transform{{Name: "/TRBC/T", Source: 0, Into: 2}}
		}, "invalid transform with /TRBC/T"},
		{"entity statement", func(p *bytecode.Program) {
			p.Entities = []bytecode.EntityStmt{{BusinessObject: "/TRBC/BO", Result: 2}}
		}, "invalid entity statement on /TRBC/BO"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := valid()
			c.change(p)
			err := p.Verify()
			if err == nil || !strings.Contains(err.Error(), c.contains) {
				t.Fatalf("got %v, want an error with %q", err, c.contains)
			}
			// Decode verifies, so the encoding of the program is rejected.
			if _, err := bytecode.Decode(bytecode.Encode(p)); err == nil {
				t.Fatal("Decode accepts the program")
			}
		})
	}
}

func TestOps(t *testing.T) {
	invalid := 0
	names := map[string]bytecode.Op{}
	for o := bytecode.Op(-1); o < 256; o++ {
		if !o.Valid() {
			invalid++
			if !strings.HasPrefix(o.String(), "OP(") || o.Operands() != 0 {
				t.Errorf("%d: invalid op %s with %d operands", int32(o), o, o.Operands())
			}
			continue
		}
		if o.String() == "" || strings.HasPrefix(o.String(), "OP(") {
			t.Errorf("%d has no name", o)
		}
		if o.Operands() < 0 || o.Operands() > 5 {
			t.Errorf("%s has %d operands", o, o.Operands())
		}
		if prev, ok := names[o.String()]; ok {
			t.Errorf("%s names %d and %d", o, prev, o)
		}
		names[o.String()] = o
	}
	if invalid == 0 {
		t.Fatal("every op is valid")
	}
	if len(names) < 50 {
		t.Fatalf("only %d ops", len(names))
	}
}

func TestDisassemble(t *testing.T) {
	p := small(t, smallClass)
	m, ok := p.Method("/TRBC/C", "SUM")
	if !ok {
		t.Fatal("no method SUM")
	}
	f := &p.Funcs[bytecode.RefIndex(m.Func)]
	testutil.Golden(t, "bytecode/disassemble.txt", bytecode.Disassemble(f))
	src, errs := syntax.Format("src/C.class", smallClass)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	lines := strings.Split(src, "\n")
	kernel, err := build.KernelProgram()
	if err != nil {
		t.Fatal(err)
	}
	imports := func(slot int) *bytecode.Program {
		if slot == 1 {
			return kernel
		}
		return nil
	}
	testutil.Golden(t, "bytecode/listing.txt", bytecode.Listing(p, f, imports, func(path string) []string {
		if path == "src/C.class" {
			return lines
		}
		return nil
	}))
	// A damaged function is listed without a panic.
	g := *f
	g.Code = append([]int32{int32(bytecode.CALL)}, 300)
	if s := bytecode.Disassemble(&g); !strings.HasPrefix(s, "   0 CALL 300") {
		t.Fatalf("%q", s)
	}
}
