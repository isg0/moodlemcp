// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	cb  = "CONDITIONALS_BOUNDARY"
	cn  = "CONDITIONALS_NEGATION"
	ab  = "ARITHMETIC_BASE"
	all = "ARITHMETIC_BASE,CONDITIONALS_BOUNDARY,CONDITIONALS_NEGATION,INCREMENT_DECREMENT,INVERT_NEGATIVES"
)

// fixture is a module with package pkg (a.go, b.go, a_test.go) whose
// tests import package dep, and a fake go command that lists them.
type fixture struct {
	t         *testing.T
	root      string
	goVersion string
	n         int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, root: t.TempDir(), goVersion: "go1.27.5"}
	for key, body := range map[string]string{
		"go.mod": "module example.org/m\n", "go.sum": "",
		"pkg/a.go": "package pkg\n\nfunc A(x int) bool { return x > 0 }\n", "pkg/b.go": "package pkg\n// b\n",
		"pkg/a_test.go": "package pkg\n", "dep/dep.go": "package dep\n",
	} {
		f.write(key, body)
	}
	return f
}

func (f *fixture) write(key, body string) {
	f.t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) remove(key string) {
	f.t.Helper()
	if err := os.Remove(filepath.Join(f.root, filepath.FromSlash(key))); err != nil {
		f.t.Fatal(err)
	}
}

// goCmd answers go list as the go command does: the package, its test
// variant, dep, a standard package, a package of another module and the
// generated test main.
func (f *fixture) goCmd(args ...string) ([]byte, error) {
	if len(args) == 2 && args[0] == "env" {
		return []byte(f.goVersion + "\n"), nil
	}
	if len(args) < 1 || args[0] != "list" || args[len(args)-1] != "./pkg" {
		return nil, fmt.Errorf("unexpected go %q", args)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	for _, p := range []map[string]any{
		{"ImportPath": "fmt", "Dir": "/usr/lib/go/src/fmt", "GoFiles": []string{"print.go"}, "Standard": true},
		{"ImportPath": "example.org/other", "Dir": filepath.Join(filepath.Dir(f.root), "elsewhere"), "GoFiles": []string{"o.go"}},
		{"ImportPath": "example.org/m/dep", "Dir": filepath.Join(f.root, "dep"), "GoFiles": []string{"dep.go"}},
		{"ImportPath": "example.org/m/pkg", "Dir": filepath.Join(f.root, "pkg"), "GoFiles": f.sources()},
		{"ImportPath": "example.org/m/pkg [example.org/m/pkg.test]", "Dir": filepath.Join(f.root, "pkg"), "GoFiles": append(f.sources(), f.tests()...)},
		{"ImportPath": "example.org/m/pkg_test [example.org/m/pkg.test]", "Dir": filepath.Join(f.root, "pkg"), "GoFiles": f.tests()},
		{"ImportPath": "example.org/m/pkg.test", "Dir": filepath.Join(f.root, "cache"), "GoFiles": []string{"_testmain.go"}},
	} {
		if err := enc.Encode(p); err != nil {
			return nil, err
		}
	}
	return b.Bytes(), nil
}

func (f *fixture) sources() []string { return f.goFiles(false) }

func (f *fixture) tests() []string { return f.goFiles(true) }

func (f *fixture) goFiles(tests bool) []string {
	var out []string
	ents, _ := os.ReadDir(filepath.Join(f.root, "pkg"))
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".go") && strings.HasSuffix(n, "_test.go") == tests {
			out = append(out, n)
		}
	}
	return out
}

func (f *fixture) run(args ...string) (int, string, string) {
	f.t.Helper()
	var out, errs bytes.Buffer
	e := env{root: f.root, goCmd: f.goCmd, now: func() time.Time { return time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC) }}
	args = append([]string{"-ledger", filepath.Join(f.root, ".cache", "ledger.json"), "-equivalent", filepath.Join(f.root, "equivalent.txt")}, args...)
	code := run(args, e, &out, &errs)
	return code, strings.TrimSpace(out.String()), errs.String()
}

// result writes a gremlins result: file name to its mutants as
// "TYPE STATUS LINE COLUMN", with "_" for the space in "TIMED OUT" and
// "NOT COVERED".
func (f *fixture) result(files map[string][]string) string {
	f.t.Helper()
	type file struct {
		Name      string   `json:"file_name"`
		Mutations []Mutant `json:"mutations"`
	}
	var res struct {
		Files []file `json:"files"`
	}
	for name, ms := range files {
		fl := file{Name: name}
		for _, m := range ms {
			var mu Mutant
			if _, err := fmt.Sscanf(m, "%s %s %d %d", &mu.Type, &mu.Status, &mu.Line, &mu.Column); err != nil {
				f.t.Fatal(err)
			}
			mu.Status = strings.ReplaceAll(mu.Status, "_", " ")
			fl.Mutations = append(fl.Mutations, mu)
		}
		res.Files = append(res.Files, fl)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		f.t.Fatal(err)
	}
	f.n++
	p := filepath.Join(f.root, fmt.Sprintf("result-%d.json", f.n))
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		f.t.Fatal(err)
	}
	return p
}

func (f *fixture) record(files, types string, res map[string][]string) {
	f.t.Helper()
	if code, _, errs := f.run("record", "-files", files, "-types", types, "pkg", f.result(res)); code != 0 {
		f.t.Fatalf("record: %d %s", code, errs)
	}
}

func (f *fixture) plan(chunk int, dry map[string][]string) string {
	f.t.Helper()
	code, out, errs := f.run("plan", "-chunk", strconv.Itoa(chunk), "pkg", f.result(dry))
	if code != 0 {
		f.t.Fatalf("plan: %d %s", code, errs)
	}
	return out
}

// allFound is a run of both files in which every mutant was found.
var allFound = map[string][]string{"a.go": {cb + " KILLED 3 31", cb + " KILLED 3 33", ab + " KILLED 3 20"}, "b.go": {cn + " KILLED 2 1"}}

// dry is a dry run: a.go with two CONDITIONALS_BOUNDARY mutants and one
// ARITHMETIC_BASE, b.go with one CONDITIONALS_NEGATION.
var dry = map[string][]string{
	"a.go": {cb + " RUNNABLE 3 31", cb + " RUNNABLE 3 33", ab + " RUNNABLE 3 20"},
	"b.go": {cn + " RUNNABLE 2 1"},
}

// Before any run every file is planned, whole files packed into one run
// per set of types while they fit.
func TestPlanPacksWholeFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if got := f.plan(10, dry); got != "ARITHMETIC_BASE,CONDITIONALS_BOUNDARY\ta.go\t3\nCONDITIONALS_NEGATION\tb.go\t1" {
		t.Errorf("plan: %q", got)
	}
	both := map[string][]string{"a.go": {cn + " RUNNABLE 3 1"}, "b.go": {cn + " RUNNABLE 2 1"}}
	if got := f.plan(10, both); got != "CONDITIONALS_NEGATION\ta.go,b.go\t2" {
		t.Errorf("plan of two files of one type: %q", got)
	}
	if got := f.plan(1, both); got != "CONDITIONALS_NEGATION\ta.go\t1\nCONDITIONALS_NEGATION\tb.go\t1" {
		t.Errorf("plan of two files over the chunk: %q", got)
	}
}

// A file over the chunk is split by type; a NOT COVERED mutant of the dry
// run is not counted, since it is never run.
func TestPlanSplitsALargeFileByType(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	d := map[string][]string{"a.go": append([]string{cn + " NOT_COVERED 3 9"}, dry["a.go"]...)}
	if got := f.plan(2, d); got != "ARITHMETIC_BASE\ta.go\t1\nCONDITIONALS_BOUNDARY\ta.go\t2" {
		t.Errorf("plan: %q", got)
	}
}

// A pair whose mutants were all found is not planned again; a pair with a
// survivor is not planned again either until a test file is added, since
// running it would find the same.
func TestPlanSkipsWhatIsDone(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.record("a.go,b.go", all, map[string][]string{
		"a.go": {cb + " KILLED 3 31", cb + " LIVED 3 33", ab + " TIMED_OUT 3 20"},
		"b.go": {cn + " NOT_VIABLE 2 1"},
	})
	if got := f.plan(10, dry); got != "" {
		t.Errorf("plan after the run: %q", got)
	}
	f.write("pkg/new_test.go", "package pkg\n")
	if got := f.plan(10, dry); got != "CONDITIONALS_BOUNDARY\ta.go\t2" {
		t.Errorf("plan after a test was added: %q", got)
	}
}

// The package starts over when anything its results depend on changed:
// any of its source files, a package its tests import, go.mod, go.sum,
// the mutation tester's module, the Go version, or a test or testdata
// file that changed or went away. A test or testdata file added does not
// matter.
func TestAChangeStartsThePackageOver(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(f *fixture){
		"own file":         func(f *fixture) { f.write("pkg/a.go", "package pkg\n// changed\n") },
		"sibling file":     func(f *fixture) { f.write("pkg/b.go", "package pkg\n// changed\n") },
		"new source":       func(f *fixture) { f.write("pkg/c.go", "package pkg\n") },
		"dependency":       func(f *fixture) { f.write("dep/dep.go", "package dep\n// changed\n") },
		"go.sum":           func(f *fixture) { f.write("go.sum", "example.org/x v1.0.0 h1:x\n") },
		"gremlins":         func(f *fixture) { f.write("devtools/mutation/go.sum", "x\n") },
		"go version":       func(f *fixture) { f.goVersion = "go1.28.0" },
		"test changed":     func(f *fixture) { f.write("pkg/a_test.go", "package pkg\n// changed\n") },
		"test removed":     func(f *fixture) { f.remove("pkg/a_test.go") },
		"testdata changed": func(f *fixture) { f.write("pkg/testdata/in.txt", "new\n") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.write("pkg/testdata/in.txt", "old\n")
			f.record("a.go,b.go", all, allFound)
			if got := f.plan(10, dry); got != "" {
				t.Fatalf("plan before the change: %q", got)
			}
			change(f)
			if got := f.plan(10, dry); got == "" {
				t.Error("nothing planned after the change")
			}
		})
	}
	t.Run("files added", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		f.record("a.go,b.go", all, allFound)
		f.write("pkg/added_test.go", "package pkg\n")
		f.write("pkg/testdata/more.txt", "x\n")
		if got := f.plan(10, dry); got != "" {
			t.Errorf("an added test or testdata file started the package over: %q", got)
		}
	})
}

// A survivor listed as equivalent counts as found while its line is the
// same: the pair is done even after a test was added, and the report
// counts it apart. A changed line, column or type does not match.
func TestEquivalentMutants(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.record("a.go", cb, map[string][]string{"a.go": {cb + " KILLED 3 31", cb + " LIVED 3 33"}})
	code, out, _ := f.run("report", "pkg")
	if code != 0 || out != "pkg/a.go:3:33 CONDITIONALS_BOUNDARY LIVED\npkg: 1 found, 0 string joins, 0 equivalent, 1 open" {
		t.Fatalf("report: %d %q", code, out)
	}
	line := hashString("func A(x int) bool { return x > 0 }")
	f.write("equivalent.txt", "# reviewed\n\npkg/a.go CONDITIONALS_BOUNDARY 32 "+line+" wrong column\npkg/a.go CONDITIONALS_NEGATION 33 "+line+" wrong type\n")
	if _, out, _ = f.run("report", "pkg"); !strings.HasSuffix(out, "1 open") {
		t.Errorf("a wrong column or type matched: %q", out)
	}
	f.write("equivalent.txt", "pkg/a.go CONDITIONALS_BOUNDARY 33 "+line+" x is an int: x > 0 and x >= 1 agree\n")
	if _, out, _ = f.run("report", "pkg"); out != "pkg: 1 found, 0 string joins, 1 equivalent, 0 open" {
		t.Errorf("report with the equivalent: %q", out)
	}
	f.write("pkg/new_test.go", "package pkg\n")
	if got := f.plan(10, map[string][]string{"a.go": {cb + " RUNNABLE 3 31", cb + " RUNNABLE 3 33"}}); got != "" {
		t.Errorf("an equivalent survivor was planned again: %q", got)
	}
	f.write("equivalent.txt", "pkg/a.go CONDITIONALS_BOUNDARY 33 "+hashString("other line")+" stale\n")
	if _, out, _ = f.run("report", "pkg"); !strings.HasSuffix(out, "1 open") {
		t.Errorf("an entry for another line matched: %q", out)
	}
	for _, broken := range []string{"pkg/a.go CONDITIONALS_BOUNDARY 33\n", "pkg/a.go CONDITIONALS_BOUNDARY x " + line + " reason\n"} {
		f.write("equivalent.txt", broken)
		if code, _, errs := f.run("report", "pkg"); code != 1 || !strings.Contains(errs, "equivalent.txt:1") {
			t.Errorf("broken entry %q: %d %q", broken, code, errs)
		}
	}
}

// The report says when the results no longer hold, and when there are
// none; reset drops a package.
func TestReportAndReset(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if _, out, _ := f.run("report", "pkg"); out != "pkg: no results" {
		t.Errorf("report before a run: %q", out)
	}
	f.record("b.go", cn, map[string][]string{"b.go": {cn + " NOT_COVERED 2 1"}})
	f.write("dep/dep.go", "package dep\n// changed\n")
	if _, out, _ := f.run("report", "pkg"); !strings.Contains(out, "out of date") {
		t.Errorf("report after a change: %q", out)
	}
	if code, _, errs := f.run("reset", "pkg"); code != 0 {
		t.Fatalf("reset: %s", errs)
	}
	if _, out, _ := f.run("report", "pkg"); out != "pkg: no results" {
		t.Errorf("report after reset: %q", out)
	}
}

// record takes only a full run of the files and types it names: a dry
// run, a file the run did not test, a file that is not there and an
// unknown type are refused, and the ledger is not written.
func TestRecordRefusesWhatProvesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for name, c := range map[string]struct {
		files, types string
		res          map[string][]string
	}{
		"dry run":      {"a.go", cb, map[string][]string{"a.go": {cb + " RUNNABLE 3 31"}}},
		"other file":   {"a.go", cb, map[string][]string{"b.go": {cb + " KILLED 2 1"}}},
		"missing file": {"gone.go", cb, nil},
		"path":         {"../dep/dep.go", cb, nil},
		"unknown type": {"a.go", "INVERT_LOOPCTRL", nil},
	} {
		if code, _, errs := f.run("record", "-files", c.files, "-types", c.types, "pkg", f.result(c.res)); code != 1 || errs == "" {
			t.Errorf("%s: %d %q", name, code, errs)
		}
	}
	if _, err := os.Stat(filepath.Join(f.root, ".cache", "ledger.json")); !os.IsNotExist(err) {
		t.Errorf("a refused record wrote the ledger: %v", err)
	}
}

// A run that made no mutant of a type in a file still records the pair
// as done.
func TestRecordAPairWithoutMutants(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.record("a.go,b.go", cn, map[string][]string{})
	if got := f.plan(10, map[string][]string{"b.go": {cn + " RUNNABLE 2 1"}}); got != "" {
		t.Errorf("plan: %q", got)
	}
}

// A ledger of another format version is read as empty; a damaged one is
// an error that says how to start over, and it is kept.
func TestLedgerVersionAndDamage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write(".cache/ledger.json", `{"version":1,"files":{"pkg/a.go":{"hash":"x"}}}`)
	if got := f.plan(10, dry); got == "" {
		t.Error("an old ledger skipped files")
	}
	f.write(".cache/ledger.json", `{"version":`)
	code, _, errs := f.run("report", "pkg")
	if code != 1 || !strings.Contains(errs, "delete it to start over") {
		t.Errorf("damaged ledger: %d %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(f.root, ".cache", "ledger.json")); err != nil {
		t.Errorf("the damaged ledger is gone: %v", err)
	}
}

// A go command that fails stops plan instead of skipping anything.
func TestGoFailureIsAnError(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	var errs bytes.Buffer
	e := env{root: f.root, now: time.Now, goCmd: func(...string) ([]byte, error) { return nil, errors.New("no go") }}
	code := run([]string{"-ledger", filepath.Join(f.root, "l.json"), "plan", "pkg", f.result(dry)}, e, &bytes.Buffer{}, &errs)
	if code != 1 || !strings.Contains(errs.String(), "no go") {
		t.Errorf("plan with a failing go: %d %q", code, errs.String())
	}
}

// Wrong arguments print the usage and exit 2.
func TestUsage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, args := range [][]string{nil, {"plan", "pkg"}, {"record", "pkg", "r.json"}, {"report"}, {"other", "pkg"}, {"-nope"}, {"plan", "-chunk", "0", "pkg", "d.json"}, {"plan", "-bad", "pkg"}} {
		if code, _, errs := f.run(args...); code != 2 || errs == "" {
			t.Errorf("%q: %d %q", args, code, errs)
		}
	}
}

// A + next to a string literal is a string join: its mutants cannot
// compile, so they count apart and do not keep the pair open. A + of
// numbers, a rune literal or another column stays open.
func TestStringJoinsAreNotOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.write("pkg/b.go", "package pkg\n\nconst S = \"a\" + `b` +\n\tC + \"d\"\nvar N = 'a' + x + 1\n")
	f.record("b.go", ab, map[string][]string{"b.go": {
		ab + " NOT_COVERED 3 15", // "a" + `b`
		ab + " NOT_COVERED 3 21", // `b` + at the line's end
		ab + " LIVED 4 4",        // C + "d"
		ab + " LIVED 5 13",       // 'a' + x
		ab + " LIVED 5 17",       // x + 1
		ab + " LIVED 5 9",        // not a +
	}})
	code, out, _ := f.run("report", "pkg")
	want := "pkg/b.go:5:13 ARITHMETIC_BASE LIVED\npkg/b.go:5:17 ARITHMETIC_BASE LIVED\npkg/b.go:5:9 ARITHMETIC_BASE LIVED\npkg: 0 found, 3 string joins, 0 equivalent, 3 open"
	if code != 0 || out != want {
		t.Errorf("report: %d\n%s\nwant\n%s", code, out, want)
	}
}

// Mutants outside the changed lines (gremlins --diff) are neither planned
// nor counted.
func TestSkippedMutantsCountNowhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	d := map[string][]string{"a.go": {cb + " RUNNABLE 3 31", cb + " SKIPPED 3 33", ab + " SKIPPED 3 20"}, "b.go": {cn + " SKIPPED 2 1"}}
	if got := f.plan(10, d); got != cb+"\ta.go\t1" {
		t.Errorf("plan: %q", got)
	}
	f.record("a.go", cb, map[string][]string{"a.go": {cb + " KILLED 3 31", cb + " SKIPPED 3 33"}})
	if _, got, _ := f.run("report", "pkg"); got != "pkg: 1 found, 0 string joins, 0 equivalent, 0 open" {
		t.Errorf("report: %q", got)
	}
}
