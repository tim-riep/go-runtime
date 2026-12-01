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

package pkgzip_test

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tim-riep/go-runtime/internal/pkgload"
	"github.com/tim-riep/go-runtime/internal/pkgzip"
	"github.com/tim-riep/go-runtime/internal/testutil"
)

// FuzzOpen reads archives of any content. dir is the directory of the
// package in the archive, which comes from the source of a dependency in
// a manifest. What Open accepts is a file system of files inside the
// package within the limits, and the loader reads it without a panic.
func FuzzOpen(f *testing.F) {
	pkg := filepath.Join(testutil.ModuleRoot(f), "examples", "TRDEMOORDER")
	whole := testutil.ZipDir(f, pkg, "")
	f.Add(whole, false, "", false)
	f.Add(testutil.ZipDir(f, pkg, "owner-repo-0123abc/"), true, "", true)
	f.Add(testutil.ZipDir(f, pkg, "owner-repo-0123abc/packages/TRDEMOORDER/"), true, "packages/TRDEMOORDER", true)
	m := entry{name: "manifest.json", data: `{"id":"TRX","version":"1.0.0","languageVersion":1}`}
	for _, entries := range [][]entry{
		{m, {name: "../x", data: "x"}},
		{m, {name: "/abs", data: "x"}},
		{m, {name: "C:/x", data: "x"}},
		{m, {name: `a\b`, data: "x"}},
		{m, {name: "src/link", data: "/etc/passwd", mode: fs.ModeSymlink | 0o777}},
		{m, {name: "a.txt", data: "1"}, {name: "a.txt", data: "2"}},
		{m, {name: "./manifest.json", data: "2"}},
		{m, {name: "", data: "x"}},
		{m, {name: ".", data: "x"}},
		{m, {name: "a/.", data: "x"}, {name: "a/b", data: "x"}},
		{m, {name: "src", data: "x"}, {name: "src/A.class", data: "x"}},
		{m, {name: "src/", mode: fs.ModeDir | 0o755}, {name: "src/A.class", data: "public class /TRX/A\nend\n"}},
	} {
		f.Add(archive(f, entries...), false, "", false)
	}
	f.Add([]byte("PK\x03\x04garbage"), false, "", false)
	f.Add(whole[:len(whole)/2], false, "", false)
	f.Add(whole, false, ".", false)
	f.Add(whole, false, "../x", false)

	limits := pkgzip.Limits{Archive: 1 << 20, Total: 1 << 20, File: 256 << 10, Entries: 200}
	f.Fuzz(func(t *testing.T, data []byte, stripTop bool, dir string, keepTop bool) {
		opts := pkgzip.Options{StripTop: stripTop, Dir: dir}
		if keepTop {
			opts.Keep = pkgload.TopLevel
		}
		fsys, err := pkgzip.Open("fuzz.zip", data, limits, opts)
		if err != nil {
			if err.Error() == "" {
				t.Fatal("an error without message")
			}
			return
		}
		files := fsys.(fstest.MapFS)
		var total int64
		var names []string
		for name, file := range files {
			if !fs.ValidPath(name) || name == "." || slices.Contains(strings.Split(name, "/"), "..") {
				t.Fatalf("path %q", name)
			}
			for d := path.Dir(name); d != "."; d = path.Dir(d) {
				if _, ok := files[d]; ok {
					t.Fatalf("%s is a file and the directory of %s", d, name)
				}
			}
			if int64(len(file.Data)) > limits.File {
				t.Fatalf("%s has %d bytes", name, len(file.Data))
			}
			total += int64(len(file.Data))
			names = append(names, name)
		}
		if total > limits.Total {
			t.Fatalf("%d bytes in all", total)
		}
		var walked []string
		err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				walked = append(walked, p)
			}
			return err
		})
		slices.Sort(names)
		slices.Sort(walked)
		if err != nil || !slices.Equal(names, walked) {
			t.Fatalf("walk %v: %v, files %v", err, walked, names)
		}
		_, _ = pkgload.Load(fsys, "fuzz")
	})
}
