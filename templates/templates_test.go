// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// latexOne lets one LaTeX run go at a time: parallel latexmk runs (the
// parallel tests, or another checkout's tests) have been seen to lose a
// log file through TeX's shared per-user state.
var latexOne sync.Mutex

// run writes text to a fresh dir/name and runs the program there, with
// its own TEXMFVAR and, for latexmk, one run at a time. It skips when the
// program is not installed. On a failure it gives the tail of the log, or
// the program's output when there is no log.
func run(t *testing.T, name, text, program string, args ...string) (dir string, out []byte, err error) {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skipf("%s is not installed; the template is not compiled", program)
	}
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if program == "latexmk" {
		latexOne.Lock()
		defer latexOne.Unlock()
	}
	cmd := exec.CommandContext(t.Context(), program, args...) //nolint:gosec // fixed programs and arguments of the test
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEXMFVAR="+t.TempDir())
	out, err = cmd.CombinedOutput()
	return dir, out, err
}

// logTail is the end of the run's log, or of its output without a log.
func logTail(dir, name string, out []byte) string {
	text := string(out)
	if log, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+".log")); err == nil { //nolint:gosec // the log of the test's own run in its temp dir
		text = string(log)
	}
	if lines := strings.Split(text, "\n"); len(lines) > 40 {
		text = strings.Join(lines[len(lines)-40:], "\n")
	}
	return text
}

// compile compiles text and returns the PDF's path.
func compile(t *testing.T, name, text, program string, args ...string) string {
	t.Helper()
	dir, out, err := run(t, name, text, program, args...)
	if err != nil {
		t.Fatalf("%s: %v\n%s", program, err, logTail(dir, name, out))
	}
	path := filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+".pdf")
	pdf, err := os.Stat(path)
	if err != nil || pdf.Size() < 1000 {
		t.Fatalf("no PDF: %v\n%s", err, logTail(dir, name, out))
	}
	return path
}

// The templates hold a sample with umlauts, math, a footnote and a code
// listing; each compiles as it is.
func TestTemplatesHoldTheSample(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"typst": templates.Typst(), "latex": templates.LaTeX(),
		"sheet typst": templates.SheetTypst(), "sheet latex": templates.SheetLaTeX(),
	} {
		for _, want := range []string{"Übungsblatt", "Größe", "Python", "Skript.pdf"} {
			if !strings.Contains(strings.ToLower(text), strings.ToLower(want)) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
}

func TestTypstTemplateCompiles(t *testing.T) {
	t.Parallel()
	compile(t, "solution.typ", templates.Typst(), "typst", "compile", "solution.typ")
}

func TestLaTeXTemplateCompiles(t *testing.T) {
	t.Parallel()
	compile(t, "solution.tex", templates.LaTeX(), "latexmk",
		"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error", "solution.tex")
}

// The sheet compiles with its solutions and without them.
func TestSheetTypstCompilesWithAndWithoutSolutions(t *testing.T) {
	t.Parallel()
	compile(t, "sheet.typ", templates.SheetTypst(), "typst", "compile", "sheet.typ")
	compile(t, "sheet.typ", templates.SheetTypst(), "typst", "compile", "--input", "solutions=false", "sheet.typ")
	compile(t, "sheet.typ", templates.SheetTypst(), "typst", "compile", "--input", "solutions=false", "--input", "hints=true", "sheet.typ")
}

func TestSheetLaTeXCompilesWithAndWithoutSolutions(t *testing.T) {
	t.Parallel()
	args := []string{"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error"}
	compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(args, "sheet.tex")...)
	compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(args, `-usepretex=\def\hidesolutions{}`, "sheet.tex")...)
	compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(args, `-usepretex=\def\hidesolutions{}\def\showhints{}`, "sheet.tex")...)
}

// The switch is where the prompt says it is.
func TestSheetSolutionSwitch(t *testing.T) {
	t.Parallel()
	for _, want := range []string{`sys.inputs.at("solutions", default: "true")`, "#let solution(body) = if show-solutions",
		"#let verification(body) = if show-solutions", "--input solutions=false"} {
		if !strings.Contains(templates.SheetTypst(), want) {
			t.Errorf("sheet.typ lacks %q", want)
		}
	}
	for _, want := range []string{`\ifdefined\hidesolutions\solutionsfalse\fi`, `\newcommand{\solution}`,
		`\newcommand{\verification}`, "-no-shell-escape"} {
		if !strings.Contains(templates.SheetLaTeX(), want) {
			t.Errorf("sheet.tex lacks %q", want)
		}
	}
}
