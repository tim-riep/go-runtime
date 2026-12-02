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

package testutil

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tim-riep/go-runtime/native/gen"
)

// licenseHeader is the Apache 2.0 header every Go source file starts with,
// after the copyright line (licenseCopyright), which may name any year.
const licenseHeader = `//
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
// limitations under the License.`

var licenseCopyright = regexp.MustCompile(`^// Copyright \d{4} The go-runtime Authors$`)

// headerProblem returns why a Go source file does not start with the
// license header, or "" if it does. The line after the header must be
// empty, so the header never becomes the doc comment of the package.
func headerProblem(src string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	want := strings.Split(licenseHeader, "\n")
	if len(lines) < len(want)+2 {
		return "file too short for the license header"
	}
	if !licenseCopyright.MatchString(lines[0]) {
		return "line 1 is not the copyright line"
	}
	for i, w := range want {
		if lines[i+1] != w {
			return fmt.Sprintf("line %d differs from the license header", i+2)
		}
	}
	if lines[len(want)+1] != "" {
		return fmt.Sprintf("line %d after the license header is not empty", len(want)+2)
	}
	return ""
}

// TestLicenseHeaders verifies that every Go source file of the module
// starts with the Apache 2.0 license header. Hidden directories, testdata,
// node_modules and dist are skipped.
func TestLicenseHeaders(t *testing.T) {
	root := ModuleRoot(t)
	var bad []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if p := headerProblem(string(data)); p != "" {
			rel, _ := filepath.Rel(root, path)
			bad = append(bad, rel+": "+p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Errorf("%d Go files lack the license header:\n  %s\n\nexpected header (any year), followed by an empty line:\n// Copyright 2026 The go-runtime Authors\n%s",
			len(bad), strings.Join(bad, "\n  "), licenseHeader)
	}
}

// TestHeaderProblem checks the matcher with headers that are missing,
// truncated or have a wrong copyright line.
func TestHeaderProblem(t *testing.T) {
	good := "// Copyright 2031 The go-runtime Authors\n" + licenseHeader + "\n\npackage x\n"
	if p := headerProblem(good); p != "" {
		t.Errorf("good header: %s", p)
	}
	if p := headerProblem(strings.ReplaceAll(good, "\n", "\r\n")); p != "" {
		t.Errorf("good header with CRLF: %s", p)
	}
	cases := map[string]string{
		"missing":       "package x\n",
		"truncated":     "// Copyright 2026 The go-runtime Authors\n//\n// Licensed under the Apache License, Version 2.0 (the \"License\");\n\npackage x\n" + strings.Repeat("\n", 20),
		"short year":    strings.Replace(good, "2031", "26", 1),
		"other holder":  strings.Replace(good, "go-runtime Authors", "someone", 1),
		"altered text":  strings.Replace(good, "WITHOUT WARRANTIES", "WITH WARRANTIES", 1),
		"doc comment":   "// Copyright 2031 The go-runtime Authors\n" + licenseHeader + "\npackage x\n",
		"leading blank": "\n" + good,
	}
	for name, src := range cases {
		if headerProblem(src) == "" {
			t.Errorf("%s: header accepted", name)
		}
	}
}

// TestGeneratedHeader checks that generated Go files get the same header.
func TestGeneratedHeader(t *testing.T) {
	if p := headerProblem(gen.License + "package x\n"); p != "" {
		t.Errorf("gen.License: %s", p)
	}
}
