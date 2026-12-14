// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// compile writes text to dir/name and runs the compile command there; it
// skips when the program is not installed.
func compile(t *testing.T, name, text, program string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath(program); err != nil {
		t.Skipf("%s is not installed; the template is not compiled", program)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), program, args...) //nolint:gosec // fixed programs and arguments of the test
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", program, err, out)
	}
	pdf, err := os.Stat(filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+".pdf"))
	if err != nil || pdf.Size() < 1000 {
		t.Fatalf("no PDF: %v", err)
	}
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
}

func TestSheetLaTeXCompilesWithAndWithoutSolutions(t *testing.T) {
	t.Parallel()
	args := []string{"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error"}
	compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(args, "sheet.tex")...)
	compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(args, `-usepretex=\def\hidesolutions{}`, "sheet.tex")...)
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

// python runs a check script with python3; it skips when python3 or one
// of the modules is missing.
func python(t *testing.T, script string, modules ...string) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed; the sample's checks are not run")
	}
	for _, m := range modules {
		if err := exec.CommandContext(t.Context(), "python3", "-I", "-c", "import "+m).Run(); err != nil { //nolint:gosec // fixed module names of the test
			t.Skipf("the python module %s is not installed; the check is not run", m)
		}
	}
	out, err := exec.CommandContext(t.Context(), "python3", "-I", "-c", script).CombinedOutput() //nolint:gosec // fixed scripts of the test
	if err != nil {
		t.Fatalf("python3: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// The sheet's sample marks its tasks verified; the checks it names hold:
// the limits by SymPy and numerically at large n, and the programming
// task's reference solution by tests (exact, with fractions).
func TestSheetSampleChecksHold(t *testing.T) {
	t.Parallel()
	t.Run("limits", func(t *testing.T) {
		t.Parallel()
		out := python(t, `
import random
from sympy import symbols, limit, oo, exp, simplify, Rational
n = symbols("n", positive=True)
a = limit((3*n**2 + 1) / (n**2 - n), n, oo)
b = limit((1 + 2/n)**n, n, oo)
assert simplify(a - 3) == 0 and simplify(b - exp(2)) == 0
rng = random.Random(7)
for _ in range(5):
    k = rng.randint(10**6, 10**7)
    assert abs((1 + 2/k)**k - float(exp(2))) < 1e-4
print(f"{float(b):.6f}")
`, "sympy")
		if out != "7.389056" {
			t.Errorf("e^2: %s", out)
		}
	})
	t.Run("program", func(t *testing.T) {
		t.Parallel()
		out := python(t, `
from fractions import Fraction
def mittel(xs):
    return sum(xs) / len(xs)
assert mittel([1, 2, 3]) == 2
assert mittel([Fraction(1, 3), Fraction(2, 3)]) == Fraction(1, 2)
assert mittel([5]) == 5
print("3 tests OK")
`)
		if out != "3 tests OK" {
			t.Errorf("mittel: %s", out)
		}
	})
}
