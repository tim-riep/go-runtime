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

package pkgload_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/internal/testutil"
	"github.com/tim-riep/go-runtime/model"
	"github.com/tim-riep/go-runtime/rterr"
)

// The fuzz tests load packages from files of any content. The loader
// never panics, reports what it rejects as errors with a message, and
// what it accepts has the names of the package.

// badManifests are manifests that the loader rejects.
var badManifests = []string{
	`{}`, `{"id":"RT"}`, `null`, `[]`, `"x"`, `{"id":1}`, `{"id":"TRX","version":1}`, `{"id":"TRX","version":"1.0.0","requires":{}}`,
	`{"id":"TRX","version":"1.0.0","languageVersion":1,"requires":[{"id":"TRBASE","source":"github:owner/repo@1.0.0"}]}`,
	`{"id":"TRX","version":"1.0.0","languageVersion":1,"requires":[{"id":"TRBASE","source":"github:owner/repo/packages/TRBASE"}]}`,
	`{"id":"TRX","version":"1.0.0","languageVersion":99}`, `{"id":"trx","version":"1.0.0"}`, `{"id":"TRX","version":"1.0.0"`,
	`{"id":"TRX","version":"1.0.0","capabilities":["clock","clock"]}`, `{"id":"TRX","version":"x.y"}`, ``,
}

// packageDirs are the packages whose files seed the fuzz tests.
func packageDirs(tb testing.TB) []string {
	root := testutil.ModuleRoot(tb)
	dirs := []string{filepath.Join(root, "kernelpkg", "TRBASE"), filepath.Join(root, "testdata", "odata", "TRODATA")}
	for _, pattern := range []string{"examples/*/manifest.json", "examples/upgrade/*/manifest.json"} {
		ms, _ := filepath.Glob(filepath.Join(root, pattern))
		for _, m := range ms {
			dirs = append(dirs, filepath.Dir(m))
		}
	}
	return dirs
}

// checkLoad checks the result of a load.
func checkLoad(t *testing.T, pkg *model.Package, err error) {
	t.Helper()
	if (err == nil) != (pkg != nil) {
		t.Fatalf("package %v and error %v", pkg != nil, err)
	}
	if err != nil {
		leaves := 0
		var walk func(error)
		walk = func(e error) {
			if u, ok := e.(interface{ Unwrap() []error }); ok {
				for _, x := range u.Unwrap() {
					walk(x)
				}
				return
			}
			leaves++
			if e.Error() == "" {
				t.Fatalf("an error without message: %#v", e)
			}
			if v, ok := e.(*rterr.ValidationError); ok && (v.Code == "" || v.Message == "") {
				t.Fatalf("validation error without code or message: %#v", v)
			}
		}
		walk(err)
		if leaves == 0 {
			t.Fatalf("an empty error list: %#v", err)
		}
		return
	}
	own := "/" + string(pkg.Manifest.ID) + "/"
	var names []string
	for _, d := range pkg.Domains {
		names = append(names, d.Name)
	}
	for _, x := range pkg.Tables {
		names = append(names, x.Name)
	}
	for _, x := range pkg.Structures {
		names = append(names, x.Name)
	}
	for _, x := range pkg.Services {
		names = append(names, x.Name)
	}
	for _, x := range pkg.BusinessObjects {
		names = append(names, x.Name)
	}
	for _, n := range names {
		if !strings.HasPrefix(n, own) {
			t.Fatalf("%s is not in the namespace %s", n, own)
		}
	}
}

func FuzzLoad(f *testing.F) {
	for _, dir := range packageDirs(f) {
		manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(manifest, "schema/domains/X.json", []byte(`{}`))
		err = fs.WalkDir(os.DirFS(dir), ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || p == "manifest.json" {
				return err
			}
			b, err := os.ReadFile(filepath.Join(dir, p))
			f.Add(manifest, p, b)
			return err
		})
		if err != nil {
			f.Fatal(err)
		}
	}
	for _, m := range badManifests {
		f.Add([]byte(m), "schema/tables/X.json", []byte(`{"name":"/TRX/X"}`))
	}
	f.Fuzz(func(t *testing.T, manifest []byte, name string, content []byte) {
		if !fs.ValidPath(name) || name == "." || name == "manifest.json" || strings.HasPrefix(name, "manifest.json/") || strings.ContainsRune(name, 0) {
			t.Skip()
		}
		fsys := fstest.MapFS{"manifest.json": {Data: manifest}, name: {Data: content}}
		pkg, err := pkgload.Load(fsys, "fuzz")
		checkLoad(t, pkg, err)
	})
}

func FuzzLoadManifest(f *testing.F) {
	for _, dir := range packageDirs(f) {
		manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(manifest)
	}
	for _, m := range badManifests {
		f.Add([]byte(m))
	}
	f.Fuzz(func(t *testing.T, manifest []byte) {
		pkg, err := pkgload.Load(fstest.MapFS{"manifest.json": {Data: manifest}}, "fuzz")
		checkLoad(t, pkg, err)
	})
}
