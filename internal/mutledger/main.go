// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Command mutledger keeps the mutation ledger of scripts/check.sh
// mutation, so a run does not test again what an earlier run proved,
// and splits a package into runs small enough for the disk.
//
//	mutledger [flags] plan -chunk N PKG DRYRUN.json
//	mutledger [flags] record -files a.go,b.go -types T1,T2 PKG RESULT.json
//	mutledger [flags] report PKG
//	mutledger [flags] reset PKG
//
// A package's results hold while nothing they depend on changed: its
// source and embedded files, every package of this module its tests
// import (directly or not, test helpers and fakes included), go.mod,
// go.sum, the mutation tester's module and the Go version. Its test
// files and testdata may only gain files; a test file that changed or
// went away drops the results too. Otherwise the package starts over.
//
// Within a package that holds, the results are kept per file and
// mutant type. A (file, type) pair is done when every mutant was killed
// (TIMED OUT and NOT VIABLE count as found, as gremlins counts them) or
// is listed as equivalent or a string join (a + next to a string
// literal, whose mutants cannot compile), and also when it left survivors but no test
// file was added since: running it again would find the same.
//
// plan reads a gremlins dry run of PKG and prints the runs still to do,
// one per line as "TYPES<TAB>FILES<TAB>MUTANTS" (types and files
// comma-separated), each with at most
// -chunk mutants where a file and type allow it: a file goes whole when
// it fits, else one type at a time. record stores one run's result for
// exactly the files and types it ran. Mutants that gremlins skipped
// (--diff) count nowhere: such runs need a ledger of their own.
//
// The equivalent file (-equivalent, default
// devtools/mutation/equivalent.txt) lists mutants no test can tell from
// the code, one per line:
//
//	PKG/file.go TYPE COLUMN SHA256-OF-THE-LINE reason
//
// An entry holds while that line's text is the same; the reason is a
// claim for review, like a nolint comment.
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// version of the ledger format; a ledger of another version is read as
// empty and replaced on the next record.
const version = 2

// The mutant types gremlins enables by default, in its order.
var defaultTypes = []string{"ARITHMETIC_BASE", "CONDITIONALS_BOUNDARY", "CONDITIONALS_NEGATION", "INCREMENT_DECREMENT", "INVERT_NEGATIVES"}

// Ledger is the file .cache/mutation/ledger.json.
type Ledger struct {
	Version  int             `json:"version"`
	Packages map[string]*Pkg `json:"packages"`
}

// Pkg is what the ledger knows of one package.
type Pkg struct {
	Context string            `json:"context"` // see context
	Tests   map[string]string `json:"tests"`   // test file or testdata path to its hash
	Files   map[string]*File  `json:"files"`   // by file name
}

// File holds the results of one source file per mutant type.
type File struct {
	Types map[string]*Result `json:"types"`
}

// Result is one run of one file and mutant type.
type Result struct {
	Killed     int      `json:"killed"`
	Lived      int      `json:"lived"`
	TimedOut   int      `json:"timedOut"`
	NotCovered int      `json:"notCovered"`
	NotViable  int      `json:"notViable"`
	Survivors  []Mutant `json:"survivors,omitempty"` // LIVED and NOT COVERED
	TestSet    string   `json:"testSet"`             // hash of the test files it ran with
	At         string   `json:"at"`                  // day of the run, UTC
}

// Mutant is one mutant of a gremlins result.
type Mutant struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// result is the part of a gremlins JSON result the ledger reads.
type result struct {
	Files []resultFile `json:"files"`
}

type resultFile struct {
	Name      string   `json:"file_name"` // relative to the package
	Mutations []Mutant `json:"mutations"`
}

// env is where mutledger runs: the module root, the ledger and the
// equivalent list, the clock and the go command.
type env struct {
	root, ledger, equivalent string
	now                      func() time.Time
	goCmd                    func(args ...string) ([]byte, error)
}

func main() {
	e := env{root: ".", now: time.Now, goCmd: func(args ...string) ([]byte, error) {
		return exec.CommandContext(context.Background(), "go", args...).Output() //nolint:gosec // fixed go subcommands
	}}
	os.Exit(run(os.Args[1:], e, os.Stdout, os.Stderr))
}

// run is main over its arguments and outputs.
func run(args []string, e env, stdout, stderr io.Writer) int {
	top := flag.NewFlagSet("mutledger", flag.ContinueOnError)
	top.SetOutput(stderr)
	top.StringVar(&e.ledger, "ledger", ".cache/mutation/ledger.json", "the ledger file")
	top.StringVar(&e.equivalent, "equivalent", "devtools/mutation/equivalent.txt", "the list of equivalent mutants")
	if top.Parse(args) != nil || top.NArg() == 0 {
		usage(stderr)
		return 2
	}
	cmd, rest := top.Arg(0), top.Args()[1:]
	sub := flag.NewFlagSet(cmd, flag.ContinueOnError)
	sub.SetOutput(stderr)
	chunk := sub.Int("chunk", 250, "plan: the most mutants of one run")
	files := sub.String("files", "", "record: the files the run tested")
	types := sub.String("types", "", "record: the mutant types the run tested")
	if sub.Parse(rest) != nil {
		return 2
	}
	pos := sub.Args()
	var out []string
	var err error
	switch {
	case cmd == "plan" && len(pos) == 2 && *chunk > 0:
		out, err = e.plan(pos[0], pos[1], *chunk)
	case cmd == "record" && len(pos) == 2 && *files != "" && *types != "":
		err = e.record(pos[0], pos[1], strings.Split(*files, ","), strings.Split(*types, ","))
	case cmd == "report" && len(pos) == 1:
		out, err = e.report(pos[0])
	case cmd == "reset" && len(pos) == 1:
		err = e.reset(pos[0])
	default:
		usage(stderr)
		return 2
	}
	for _, l := range out {
		_, _ = fmt.Fprintln(stdout, l)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "mutledger:", err)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	_, _ = fmt.Fprintln(w, "usage: mutledger [-ledger FILE] [-equivalent FILE] plan -chunk N PKG DRYRUN.json | record -files F -types T PKG RESULT.json | report PKG | reset PKG")
}

// current is the package's entry if it still holds, else a fresh one
// with the present context and test files.
func (e env) current(l *Ledger, pkg string) (*Pkg, error) {
	ctx, err := e.context(pkg)
	if err != nil {
		return nil, err
	}
	tests, err := e.testFiles(pkg)
	if err != nil {
		return nil, err
	}
	if p := l.Packages[pkg]; p != nil && p.Context == ctx && covers(tests, p.Tests) {
		p.Tests = tests
		return p, nil
	}
	return &Pkg{Context: ctx, Tests: tests, Files: map[string]*File{}}, nil
}

// covers tells whether now holds every file of then, unchanged.
func covers(now, then map[string]string) bool {
	for f, h := range then {
		if now[f] != h {
			return false
		}
	}
	return true
}

// done tells whether the pair needs no run: every survivor is listed as
// equivalent, or no test file came since it ran.
func (e env) done(pkg, file string, r *Result, testSet string, eq equivalents) bool {
	if r == nil {
		return false
	}
	return r.TestSet == testSet || e.open(pkg, file, r, eq) == 0
}

// open counts the survivors of r not listed as equivalent and not a
// string join.
func (e env) open(pkg, file string, r *Result, eq equivalents) int {
	n := 0
	for _, m := range r.Survivors {
		if !eq.has(e.root, pkg+"/"+file, m) && !stringJoin(e.root, pkg+"/"+file, m) {
			n++
		}
	}
	return n
}

// stringJoin tells whether m turns a + next to a string literal into
// another operator. Go makes both operands strings then, and no other
// arithmetic operator takes strings, so the mutant cannot compile;
// gremlins still lists it, as NOT COVERED when the + joins constants. A
// rune literal (') is a number, so it does not count.
func stringJoin(root, file string, m Mutant) bool {
	line, ok := lineOf(filepath.Join(root, filepath.FromSlash(file)), m.Line)
	i := m.Column - 1
	if !ok || m.Type != "ARITHMETIC_BASE" || i < 0 || i >= len(line) || line[i] != '+' {
		return false
	}
	left, right := strings.TrimRight(line[:i], " \t"), strings.TrimLeft(line[i+1:], " \t")
	isQuote := func(b byte) bool { return b == '"' || b == '`' }
	return left != "" && isQuote(left[len(left)-1]) || right != "" && isQuote(right[0])
}

// plan prints the runs still to do for pkg.
func (e env) plan(pkg, dryPath string, chunk int) ([]string, error) {
	pkg = path.Clean(pkg)
	dry, err := readResult(dryPath)
	if err != nil {
		return nil, err
	}
	l, err := load(e.ledger)
	if err != nil {
		return nil, err
	}
	p, err := e.current(l, pkg)
	if err != nil {
		return nil, err
	}
	eq, err := loadEquivalents(e.equivalent)
	if err != nil {
		return nil, err
	}
	testSet := hashMap(p.Tests)
	// unit is a file and the types of it still to run, with their
	// mutant count.
	type unit struct {
		file  string
		types []string
		n     int
	}
	var units []unit
	// By name, so the plan does not depend on the dry run's order.
	slices.SortFunc(dry.Files, func(a, b resultFile) int { return strings.Compare(a.Name, b.Name) })
	for _, f := range dry.Files {
		count := map[string]int{}
		for _, m := range f.Mutations {
			if m.Status == "RUNNABLE" {
				count[m.Type]++
			}
		}
		var types []string
		n := 0
		for _, t := range defaultTypes {
			var r *Result
			if pf := p.Files[f.Name]; pf != nil {
				r = pf.Types[t]
			}
			if count[t] > 0 && !e.done(pkg, f.Name, r, testSet, eq) {
				types = append(types, t)
				n += count[t]
			}
		}
		switch {
		case len(types) == 0:
		case n <= chunk:
			units = append(units, unit{f.Name, types, n})
		default:
			for _, t := range types {
				units = append(units, unit{f.Name, []string{t}, count[t]})
			}
		}
	}
	// Pack units of the same types into runs of at most chunk mutants;
	// a run tests every pair of its files and types, so only units of
	// the same types may share one.
	var out []string
	for len(units) > 0 {
		files, n, types := []string{units[0].file}, units[0].n, units[0].types
		var rest []unit
		for _, u := range units[1:] {
			if slices.Equal(u.types, types) && n+u.n <= chunk {
				files, n = append(files, u.file), n+u.n
			} else {
				rest = append(rest, u)
			}
		}
		out = append(out, strings.Join(types, ",")+"\t"+strings.Join(files, ",")+"\t"+strconv.Itoa(n))
		units = rest
	}
	return out, nil
}

// record stores the result of a run of files and types of pkg.
func (e env) record(pkg, resultPath string, files, types []string) error {
	pkg = path.Clean(pkg)
	res, err := readResult(resultPath)
	if err != nil {
		return err
	}
	for _, t := range types {
		if !slices.Contains(defaultTypes, t) {
			return fmt.Errorf("unknown mutant type %q", t)
		}
	}
	got := map[string][]Mutant{}
	for _, f := range res.Files {
		if !slices.Contains(files, f.Name) {
			return fmt.Errorf("%s: %s/%s is not one of the files the run tested", resultPath, pkg, f.Name)
		}
		got[f.Name] = f.Mutations
	}
	l, err := load(e.ledger)
	if err != nil {
		return err
	}
	p, err := e.current(l, pkg)
	if err != nil {
		return err
	}
	testSet := hashMap(p.Tests)
	at := e.now().UTC().Format(time.DateOnly)
	for _, name := range files {
		if strings.Contains(name, "/") || hashFile(filepath.Join(e.root, filepath.FromSlash(pkg), name)) == "" {
			return fmt.Errorf("%s/%s is not a file of the package", pkg, name)
		}
		pf := p.Files[name]
		if pf == nil {
			pf = &File{Types: map[string]*Result{}}
			p.Files[name] = pf
		}
		for _, t := range types {
			r := &Result{TestSet: testSet, At: at}
			for _, m := range got[name] {
				if m.Type != t {
					continue
				}
				switch m.Status {
				case "KILLED":
					r.Killed++
				case "LIVED":
					r.Lived++
					r.Survivors = append(r.Survivors, m)
				case "TIMED OUT":
					r.TimedOut++
				case "NOT COVERED":
					r.NotCovered++
					r.Survivors = append(r.Survivors, m)
				case "NOT VIABLE":
					r.NotViable++
				case "SKIPPED":
					// Outside the lines gremlins was asked for (--diff).
				default:
					// RUNNABLE (a dry run) or a status of a newer gremlins:
					// nothing was proved.
					return fmt.Errorf("%s: %s/%s has a mutant with status %q; record takes the result of a full run", resultPath, pkg, name, m.Status)
				}
			}
			pf.Types[t] = r
		}
	}
	l.Packages[pkg] = p
	return save(e.ledger, l)
}

// report prints the open survivors of pkg, one per line as
// "PKG/file.go:LINE:COLUMN TYPE STATUS", and a last line with the counts.
func (e env) report(pkg string) ([]string, error) {
	pkg = path.Clean(pkg)
	l, err := load(e.ledger)
	if err != nil {
		return nil, err
	}
	p := l.Packages[pkg]
	if p == nil {
		return []string{pkg + ": no results"}, nil
	}
	if cur, err := e.current(l, pkg); err != nil {
		return nil, err
	} else if cur != p {
		return []string{pkg + ": the results are out of date (the package or what it depends on changed)"}, nil
	}
	eq, err := loadEquivalents(e.equivalent)
	if err != nil {
		return nil, err
	}
	var out []string
	var found, open, accepted, joins int
	for _, name := range sortedKeys(p.Files) {
		for _, t := range defaultTypes {
			r := p.Files[name].Types[t]
			if r == nil {
				continue
			}
			found += r.Killed + r.TimedOut + r.NotViable
			for _, m := range r.Survivors {
				switch {
				case stringJoin(e.root, pkg+"/"+name, m):
					joins++
					continue
				case eq.has(e.root, pkg+"/"+name, m):
					accepted++
					continue
				}
				open++
				out = append(out, fmt.Sprintf("%s/%s:%d:%d %s %s", pkg, name, m.Line, m.Column, m.Type, m.Status))
			}
		}
	}
	return append(out, fmt.Sprintf("%s: %d found, %d string joins, %d equivalent, %d open", pkg, found, joins, accepted, open)), nil
}

// reset drops what the ledger knows of pkg.
func (e env) reset(pkg string) error {
	l, err := load(e.ledger)
	if err != nil {
		return err
	}
	delete(l.Packages, path.Clean(pkg))
	return save(e.ledger, l)
}

// context is the hash of everything a package's mutation results depend
// on besides its tests: the source and embedded files of the package and
// of every package of this module its tests import, go.mod, go.sum, the
// mutation tester's module files and the Go version.
func (e env) context(pkg string) (string, error) {
	raw, err := e.goCmd("list", "-deps", "-test", "-json=ImportPath,Dir,GoFiles,CgoFiles,EmbedFiles,Standard", "./"+pkg)
	if err != nil {
		return "", fmt.Errorf("go list ./%s: %w", pkg, err)
	}
	root, err := filepath.Abs(e.root)
	if err != nil {
		return "", err
	}
	parts := map[string]string{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	for {
		var lp struct {
			ImportPath, Dir               string
			GoFiles, CgoFiles, EmbedFiles []string
			Standard                      bool
		}
		if err := dec.Decode(&lp); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return "", fmt.Errorf("go list ./%s: %w", pkg, err)
		}
		rel, err := filepath.Rel(root, lp.Dir)
		if lp.Standard || lp.Dir == "" || err != nil || strings.HasPrefix(rel, "..") || strings.HasSuffix(lp.ImportPath, ".test") {
			continue // the standard library, other modules, the generated test main
		}
		// The test variants list the test files among GoFiles; those are
		// tracked apart (testFiles), so that an added test file keeps the
		// results.
		for _, f := range slices.Concat(lp.GoFiles, lp.CgoFiles, lp.EmbedFiles) {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			parts[filepath.ToSlash(filepath.Join(rel, f))] = hashFile(filepath.Join(lp.Dir, f))
		}
	}
	for _, f := range []string{"go.mod", "go.sum", "devtools/mutation/go.mod", "devtools/mutation/go.sum"} {
		parts[f] = hashFile(filepath.Join(e.root, filepath.FromSlash(f)))
	}
	ver, err := e.goCmd("env", "GOVERSION")
	if err != nil {
		return "", fmt.Errorf("go env GOVERSION: %w", err)
	}
	parts["go version"] = strings.TrimSpace(string(ver))
	return hashMap(parts), nil
}

// testFiles hashes the package's test files and its testdata tree.
func (e env) testFiles(pkg string) (map[string]string, error) {
	dir := filepath.Join(e.root, filepath.FromSlash(pkg))
	out := map[string]string{}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range ents {
		if !d.IsDir() && strings.HasSuffix(d.Name(), "_test.go") {
			out[d.Name()] = hashFile(filepath.Join(dir, d.Name()))
		}
	}
	err = filepath.WalkDir(filepath.Join(dir, "testdata"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = hashFile(p)
		return err
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return out, nil
}

// equivalents is the list of equivalent mutants by file, type, column
// and line hash.
type equivalents map[string]bool

func equivalentKey(file, typ string, column int, lineHash string) string {
	return file + " " + typ + " " + strconv.Itoa(column) + " " + lineHash
}

// has tells whether m of file (a module path) is listed, for the line
// as it is now.
func (eq equivalents) has(root, file string, m Mutant) bool {
	line, ok := lineOf(filepath.Join(root, filepath.FromSlash(file)), m.Line)
	return ok && eq[equivalentKey(file, m.Type, m.Column, hashString(line))]
}

func loadEquivalents(p string) (equivalents, error) {
	eq := equivalents{}
	f, err := os.Open(p) //nolint:gosec // a path the check script names
	if errors.Is(err, fs.ErrNotExist) {
		return eq, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 || len(fields[3]) != 64 {
			return nil, fmt.Errorf("%s:%d: want PKG/file.go TYPE COLUMN SHA256 reason", p, n)
		}
		col, err := strconv.Atoi(fields[2])
		if err != nil {
			return nil, fmt.Errorf("%s:%d: want PKG/file.go TYPE COLUMN SHA256 reason", p, n)
		}
		eq[equivalentKey(fields[0], fields[1], col, fields[3])] = true
	}
	return eq, sc.Err()
}

// lineOf is line n (from 1) of the file, without its line ending.
func lineOf(p string, n int) (string, bool) {
	raw, err := os.ReadFile(p) //nolint:gosec // the module's own files
	if err != nil || n < 1 {
		return "", false
	}
	lines := strings.Split(string(raw), "\n")
	if n > len(lines) {
		return "", false
	}
	return strings.TrimSuffix(lines[n-1], "\r"), true
}

func readResult(p string) (*result, error) {
	raw, err := os.ReadFile(p) //nolint:gosec // a path the check script names
	if err != nil {
		return nil, err
	}
	var r result
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return &r, nil
}

// hashFile is the hex SHA-256 of the file, or "" when it cannot be read.
func hashFile(p string) string {
	raw, err := os.ReadFile(p) //nolint:gosec // the module's own files
	if err != nil {
		return ""
	}
	return hashString(string(raw))
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// hashMap hashes a map by its sorted keys and values.
func hashMap(m map[string]string) string {
	var b strings.Builder
	for _, k := range sortedKeys(m) {
		b.WriteString(k + "\x00" + m[k] + "\n")
	}
	return hashString(b.String())
}

// load reads the ledger; a missing ledger, or one of another version,
// is empty.
func load(p string) (*Ledger, error) {
	empty := &Ledger{Version: version, Packages: map[string]*Pkg{}}
	raw, err := os.ReadFile(p) //nolint:gosec // a path the check script names
	if errors.Is(err, fs.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return nil, err
	}
	var l Ledger
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, fmt.Errorf("%s: %w (delete it to start over)", p, err)
	}
	if l.Version != version || l.Packages == nil {
		return empty, nil
	}
	return &l, nil
}

// save writes the ledger through a temporary file, so a run cut short
// never leaves half a ledger.
func save(p string, l *Ledger) error {
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".ledger-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
