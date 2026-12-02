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
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// markdownDoc is what the link check reads from a Markdown file: the
// anchors of its headings and its links with their line numbers.
type markdownDoc struct {
	anchors map[string]bool
	links   []markdownLink
}

type markdownLink struct {
	line   int
	target string
}

var (
	headingLine = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?[ \t]*$`)
	closingHash = regexp.MustCompile(`(?:^|[ \t]+)#+$`)
	inlineLink  = regexp.MustCompile(`!?\[([^\]]*)\]\(([^()\s]+)(?:[ \t]+"[^"]*")?\)`)
	urlScheme   = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)
)

// stripCodeSpans removes the code spans of a line, so that text inside
// backticks is never read as a link.
func stripCodeSpans(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '`' {
			b.WriteByte(s[i])
			i++
			continue
		}
		n := 0
		for i+n < len(s) && s[i+n] == '`' {
			n++
		}
		run := s[i : i+n]
		// The span ends at the next run of exactly n backticks.
		end := -1
		for j := i + n; j < len(s); {
			k := strings.Index(s[j:], run)
			if k < 0 {
				break
			}
			k += j
			m := k + n
			if (k == 0 || s[k-1] != '`') && (m == len(s) || s[m] != '`') {
				end = m
				break
			}
			for m < len(s) && s[m] == '`' {
				m++
			}
			j = m
		}
		if end < 0 {
			b.WriteString(run)
			i += n
			continue
		}
		i = end
	}
	return b.String()
}

// headingAnchor returns the anchor GitHub gives a heading: the text of
// the heading in lower case without characters other than letters,
// digits, spaces, hyphens and underscores, with spaces as hyphens.
func headingAnchor(text string) string {
	text = inlineLink.ReplaceAllString(text, "$1")
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// parseMarkdown reads the headings and links of a Markdown file outside
// fenced code blocks. Fences may be indented, as inside list items.
func parseMarkdown(src string) markdownDoc {
	doc := markdownDoc{anchors: map[string]bool{}}
	seen := map[string]int{}
	fence := ""
	for i, line := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			n := 0
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			fence = trimmed[:n]
			continue
		}
		if m := headingLine.FindStringSubmatch(line); m != nil {
			text := strings.TrimSpace(closingHash.ReplaceAllString(m[2], ""))
			a := headingAnchor(text)
			if n := seen[a]; n > 0 {
				seen[a]++
				a = fmt.Sprintf("%s-%d", a, n)
			} else {
				seen[a] = 1
			}
			doc.anchors[a] = true
		}
		for _, m := range inlineLink.FindAllStringSubmatch(stripCodeSpans(line), -1) {
			doc.links = append(doc.links, markdownLink{line: i + 1, target: m[2]})
		}
	}
	return doc
}

func TestHeadingAnchor(t *testing.T) {
	tests := []struct{ heading, want string }{
		{"Package format", "package-format"},
		{"The node /trfin/reports", "the-node-trfinreports"},
		{"`rt serve`: HTTP services", "rt-serve-http-services"},
		{"Users and signing in", "users-and-signing-in"},
		{"Größen und Maße", "größen-und-maße"},
		{"snake_case names", "snake_case-names"},
		{"A [link](x.md) inside", "a-link-inside"},
		{"Version 1.2 (beta)", "version-12-beta"},
	}
	for _, tt := range tests {
		if got := headingAnchor(tt.heading); got != tt.want {
			t.Errorf("headingAnchor(%q) = %q, want %q", tt.heading, got, tt.want)
		}
	}
}

func TestParseMarkdown(t *testing.T) {
	src := strings.Join([]string{
		"# Title",
		"## Part",
		"## Part",
		"## Part ##",
		"- item",
		"",
		"  ```",
		"  # not a heading",
		"  [not a link](nowhere.md)",
		"  ```",
		"See [a](b.md#part-1) and `[/<dir>][@<spec>]` and `[x](code.md)`.",
		"![image](img/a.png) [web](https://example.com)",
		"~~~",
		"# also not a heading",
		"~~~",
	}, "\n")
	doc := parseMarkdown(src)
	var anchors []string
	for a := range doc.anchors {
		anchors = append(anchors, a)
	}
	slices.Sort(anchors)
	if want := []string{"part", "part-1", "part-2", "title"}; !slices.Equal(anchors, want) {
		t.Errorf("anchors = %v, want %v", anchors, want)
	}
	want := []markdownLink{{11, "b.md#part-1"}, {12, "img/a.png"}, {12, "https://example.com"}}
	if !slices.Equal(doc.links, want) {
		t.Errorf("links = %v, want %v", doc.links, want)
	}
}

// TestMarkdownLinks verifies that every relative link of the Markdown
// files of the repository names an existing file and, for a link into a
// Markdown file, an existing heading. Hidden directories, testdata,
// node_modules and dist are skipped.
func TestMarkdownLinks(t *testing.T) {
	root := ModuleRoot(t)
	docs := map[string]markdownDoc{}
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
		if !strings.HasSuffix(path, ".md") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		docs[path] = parseMarkdown(string(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) == 0 {
		t.Fatal("no Markdown files found")
	}
	anchorsOf := func(path string) (map[string]bool, error) {
		if doc, ok := docs[path]; ok {
			return doc.anchors, nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		doc := parseMarkdown(string(data))
		docs[path] = doc
		return doc.anchors, nil
	}
	var bad []string
	paths := make([]string, 0, len(docs))
	for p := range docs {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, path := range paths {
		rel, _ := filepath.Rel(root, path)
		for _, l := range docs[path].links {
			if urlScheme.MatchString(l.target) || strings.HasPrefix(l.target, "//") {
				continue
			}
			file, anchor, _ := strings.Cut(l.target, "#")
			target := path
			if file != "" {
				name, err := url.PathUnescape(file)
				if err != nil {
					bad = append(bad, fmt.Sprintf("%s:%d: %s: %v", rel, l.line, l.target, err))
					continue
				}
				if strings.HasPrefix(name, "/") {
					target = filepath.Join(root, filepath.FromSlash(name))
				} else {
					target = filepath.Join(filepath.Dir(path), filepath.FromSlash(name))
				}
				if _, err := os.Stat(target); err != nil {
					bad = append(bad, fmt.Sprintf("%s:%d: %s: no such file", rel, l.line, l.target))
					continue
				}
			}
			if anchor == "" || !strings.HasSuffix(target, ".md") {
				continue
			}
			anchors, err := anchorsOf(target)
			if err != nil {
				bad = append(bad, fmt.Sprintf("%s:%d: %s: %v", rel, l.line, l.target, err))
				continue
			}
			if !anchors[strings.ToLower(anchor)] {
				bad = append(bad, fmt.Sprintf("%s:%d: %s: no such heading", rel, l.line, l.target))
			}
		}
	}
	if len(bad) > 0 {
		t.Errorf("%d broken links in Markdown files:\n  %s", len(bad), strings.Join(bad, "\n  "))
	}
}
