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
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// termsRepo is a scratch git repository for tests of
// scripts/check-terms.sh, isolated from the git configuration and hooks of
// the machine.
type termsRepo struct {
	t      *testing.T
	dir    string
	script string
	env    []string
}

func newTermsRepo(t *testing.T) *termsRepo {
	t.Helper()
	for _, tool := range []string{"bash", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	r := &termsRepo{t: t, dir: t.TempDir(), script: filepath.Join(ModuleRoot(t), "scripts", "check-terms.sh")}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") && !strings.HasPrefix(e, "RT_BANNED_TERMS_FILE=") {
			r.env = append(r.env, e)
		}
	}
	r.env = append(r.env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	r.git("init", "-q", "-b", "main")
	r.write("README.txt", "A clean file.\n")
	r.commit("Start")
	return r
}

func (r *termsRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *termsRepo) write(name, content string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *termsRepo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--no-verify", "-m", msg)
}

// run runs the script with the terms file (none if "") and returns its
// combined output and exit status.
func (r *termsRepo) run(terms string, args ...string) (string, int) {
	r.t.Helper()
	cmd := exec.Command("bash", append([]string{r.script}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = r.env
	if terms != "" {
		cmd.Env = append(cmd.Env, "RT_BANNED_TERMS_FILE="+terms)
	}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &exit):
		return string(out), exit.ExitCode()
	}
	r.t.Fatalf("check-terms: %v\n%s", err, out)
	return "", -1
}

// termsFile writes a terms list outside the repository.
func termsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "terms.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantExit(t *testing.T, what string, out string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s: exit %d, want %d\n%s", what, got, want, out)
	}
}

func TestCheckTermsUnset(t *testing.T) {
	r := newTermsRepo(t)
	out, rc := r.run("", "--all")
	wantExit(t, "unset", out, rc, 0)
	if !strings.Contains(out, "not set") {
		t.Errorf("no notice: %s", out)
	}
}

func TestCheckTermsFiles(t *testing.T) {
	r := newTermsRepo(t)
	terms := termsFile(t, "# placeholder terms\r\n\r\nzorbled\n  qwibble  \n")

	out, rc := r.run(terms, "--all")
	wantExit(t, "clean tree", out, rc, 0)

	r.write("a.txt", "one\nThe ZORBLED value.\n")
	r.write("b.txt", "unzorbledness and qwibbles stay\n")
	r.commit("Add files")
	out, rc = r.run(terms, "--all")
	wantExit(t, "hit", out, rc, 1)
	if !strings.Contains(out, "a.txt:2: The ZORBLED value.") {
		t.Errorf("case-insensitive hit not reported:\n%s", out)
	}
	if strings.Contains(out, "b.txt") {
		t.Errorf("substring reported as hit:\n%s", out)
	}

	excl := termsFile(t, "zorbled\n!zorbled value\n")
	out, rc = r.run(excl, "--all")
	wantExit(t, "exclusion", out, rc, 0)

	empty := termsFile(t, "# only a comment\n\n!excluded\n")
	out, rc = r.run(empty, "--all")
	wantExit(t, "no terms", out, rc, 0)
}

func TestCheckTermsRange(t *testing.T) {
	r := newTermsRepo(t)
	terms := termsFile(t, "zorbled\n")
	base := r.git("rev-parse", "HEAD")
	r.write("c.txt", "clean\n")
	r.commit("Add the zorbled file")
	out, rc := r.run(terms, "--range", base+"..HEAD")
	wantExit(t, "message", out, rc, 1)
	if !strings.Contains(out, "commit ") || !strings.Contains(out, "Add the zorbled file") {
		t.Errorf("commit message hit not reported:\n%s", out)
	}

	// Old hits outside the range are not reported.
	r2 := newTermsRepo(t)
	r2.write("old.txt", "zorbled\n")
	r2.commit("Old")
	base = r2.git("rev-parse", "HEAD")
	r2.write("new.txt", "clean\n")
	r2.commit("New")
	out, rc = r2.run(terms, "--range", base+"..HEAD")
	wantExit(t, "old hit", out, rc, 0)
	r2.write("new.txt", "Zorbled\n")
	r2.commit("Change")
	out, rc = r2.run(terms, "--range", base+"..HEAD")
	wantExit(t, "changed file", out, rc, 1)
	if !strings.Contains(out, "new.txt:1: Zorbled") {
		t.Errorf("changed file not reported:\n%s", out)
	}
}

func TestCheckTermsInsideRepository(t *testing.T) {
	r := newTermsRepo(t)
	r.write("terms.txt", "zorbled\n")
	out, rc := r.run(filepath.Join(r.dir, "terms.txt"), "--all")
	wantExit(t, "terms inside", out, rc, 2)
	out, rc = r.run(filepath.Join(t.TempDir(), "missing.txt"), "--all")
	wantExit(t, "missing terms", out, rc, 2)
}

func TestCheckTermsMessage(t *testing.T) {
	r := newTermsRepo(t)
	terms := termsFile(t, "zorbled\n")
	msg := filepath.Join(t.TempDir(), "COMMIT_EDITMSG")
	write := func(s string) {
		if err := os.WriteFile(msg, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Fix things\n\n# zorbled in a comment\n# ------------------------ >8 ------------------------\nzorbled in the diff\n")
	out, rc := r.run(terms, "--message", msg)
	wantExit(t, "comments and scissors", out, rc, 0)
	write("Fix the zorbled thing\n")
	out, rc = r.run(terms, "--message", msg)
	wantExit(t, "message hit", out, rc, 1)
}

func TestCheckTermsStaged(t *testing.T) {
	r := newTermsRepo(t)
	terms := termsFile(t, "zorbled\n")
	r.write("d.txt", "clean\n")
	r.git("add", "d.txt")
	r.write("d.txt", "zorbled only in the working tree\n")
	out, rc := r.run(terms, "--staged")
	wantExit(t, "staged clean", out, rc, 0)

	r.write("d.txt", "zorbled staged\n")
	r.git("add", "d.txt")
	r.write("d.txt", "clean again in the working tree\n")
	out, rc = r.run(terms, "--staged")
	wantExit(t, "staged hit", out, rc, 1)
	if !strings.Contains(out, "d.txt:1: zorbled staged") {
		t.Errorf("staged content not reported:\n%s", out)
	}
}
