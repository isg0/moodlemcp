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

// latexOne lets one LaTeX run go at a time and guards latexRoot: no
// entry of latexRoot comes or goes while latexmk runs.
var latexOne sync.Mutex

// latexRoot holds the LaTeX runs' directories, outside the system's temp
// dir: TeX's kpathsea (xgetcwd) finds the working directory by walking up
// and stat'ing the entries of every parent, and stops with "No such file
// or directory" (latexmk exit 12) when an entry vanishes in between. The
// temp dir is full of such entries while tests run (the C compiler's
// cc*.cdtor.c of -race builds, go-build dirs). The repository's ignored
// .cache dir only changes when a step creates a subdir.
func latexRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".cache", "latex-test"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

// latexDir is a fresh directory under latexRoot; it is removed after the
// test. Call it with latexOne held.
func latexDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(latexRoot(t), "run-") //nolint:usetesting // t.TempDir lies under the system temp dir, which LaTeX must stay out of
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		latexOne.Lock()
		defer latexOne.Unlock()
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// run writes text to a fresh dir/name and runs the program there, with
// its own TEXMFVAR and, for latexmk, one run at a time in a directory
// under latexRoot. It skips when the program is not installed. On a
// failure it gives the tail of the log, or the program's output when
// there is no log.
func run(t *testing.T, name, text, program string, args ...string) (dir string, out []byte, err error) {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skipf("%s is not installed; the template is not compiled", program)
	}
	if program == "latexmk" {
		latexOne.Lock()
		defer latexOne.Unlock()
		dir = latexDir(t)
	} else {
		dir = t.TempDir()
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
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
	return tail(text)
}

// tail is the last 40 lines of text.
func tail(text string) string {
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
		t.Fatalf("%s: %v\n%s\n-- output:\n%s", program, err, logTail(dir, name, out), tail(string(out)))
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
