// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates_test

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// The templates by name, with the markers of their parts in the example
// body (hints, worked solutions, appendix, in that order).
var worked = []struct {
	name, text string
	parts      []string
}{
	{"solution.typ", templates.Typst(), []string{"#hints-part[", "#solutions-part[", "#appendix["}},
	{"solution.tex", templates.LaTeX(), []string{`\hintspart`, `\solutionspart`, `\appendixpart`}},
	{"sheet.typ", templates.SheetTypst(), []string{"#hints-part[", "#solutions-part[", "#appendix["}},
	{"sheet.tex", templates.SheetLaTeX(), []string{`\hintspart`, `\solutionspart`, `\appendixpart`}},
}

// Every template has the blocks of a worked solution: the hint ladder,
// steps with checkpoints, the final answer, the verification line, common
// mistakes, another way, the rubric and the appendix of check scripts;
// and its example puts the hints first, then the solutions, then the
// appendix.
func TestTemplatesHaveTheWorkedBlocks(t *testing.T) {
	t.Parallel()
	typst := []string{"#let hints(", "#let step(", "#let checkpoint(", "#let answer(", "#let verification(",
		"#let mistakes(", "#let alternative(", "#let rubric(", "#let hints-part(", "#let solutions-part(", "#let appendix(",
		"pagebreak", "#checkpoint[", "#answer[", "#verification[", "#mistakes[", "#rubric(points:"}
	latex := []string{`\newenvironment{hints}`, `\newcommand{\step}`, `\newcommand{\checkpoint}`, `\newcommand{\answer}`,
		`\newcommand{\verification}`, `\newcommand{\mistakes}`, `\newcommand{\alternative}`, `\newenvironment{rubric}`,
		`\newcommand{\criterion}`, `\newcommand{\hintspart}`, `\newcommand{\solutionspart}`, `\newcommand{\appendixpart}`,
		`\clearpage`, `\checkpoint{`, `\answer{`, `\verification{`, `\mistakes{`, `\begin{rubric}`, "[style=output]"}
	for _, w := range worked {
		want := typst
		if strings.HasSuffix(w.name, ".tex") {
			want = latex
		}
		for _, s := range want {
			if !strings.Contains(w.text, s) {
				t.Errorf("%s lacks %q", w.name, s)
			}
		}
		last := -1
		for _, p := range w.parts {
			i := strings.LastIndex(w.text, p)
			if i <= last {
				t.Errorf("%s: %q is not after the part before it", w.name, p)
			}
			last = i
		}
		if !strings.Contains(w.text, "never retyped") {
			t.Errorf("%s does not say the numbers come from the executed output", w.name)
		}
	}
}

// pair finds a check script and its output, right after each other.
var pair = map[string]*regexp.Regexp{
	".typ": regexp.MustCompile("(?s)```python\n(.*?)```\\s*```text\n(.*?)```"),
	".tex": regexp.MustCompile(`(?s)\\begin\{lstlisting\}\[language=Python\]\n(.*?)\\end\{lstlisting\}\s*` +
		`\\begin\{lstlisting\}\[style=output\]\n(.*?)\\end\{lstlisting\}`),
}

// dedent removes the indentation all non-empty lines share.
func dedent(s string) string {
	lines := strings.Split(s, "\n")
	cut := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " "))
		if cut < 0 || n < cut {
			cut = n
		}
	}
	for i, l := range lines {
		if len(l) >= cut && cut > 0 {
			lines[i] = l[cut:]
		}
	}
	return strings.Join(lines, "\n")
}

// python runs a script with python3 and returns its output; it skips when
// python3 or SymPy is missing.
func python(t *testing.T, script string) string {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed; the check scripts are not run")
	}
	if strings.Contains(script, "sympy") {
		if err := exec.CommandContext(t.Context(), "python3", "-I", "-c", "import sympy").Run(); err != nil {
			t.Skip("SymPy is not installed; the check script is not run")
		}
	}
	out, err := exec.CommandContext(t.Context(), "python3", "-I", "-c", script).CombinedOutput() //nolint:gosec // the templates' own scripts
	if err != nil {
		t.Fatalf("python3: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// The example is backed: every check script in the appendix runs, and the
// output printed below it is exactly what it prints; the numbers the
// verification lines quote are in that output.
func TestAppendixShowsTheExecutedOutput(t *testing.T) {
	t.Parallel()
	quoted := map[string][]string{
		"solution.typ": {"Integral: 1", "Simpson: 1.000000"},
		"solution.tex": {"Integral: 1", "Simpson: 1.000000"},
		"sheet.typ":    {"(a): 3", "(b): exp(2)", "e^2 = 7.389056", "3 tests OK"},
		"sheet.tex":    {"(a): 3", "(b): exp(2)", "e^2 = 7.389056", "3 tests OK"},
	}
	for _, w := range worked {
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			ms := pair[filepath.Ext(w.name)].FindAllStringSubmatch(w.text[strings.LastIndex(w.text, w.parts[2]):], -1)
			if len(ms) == 0 {
				t.Fatal("no check script with its output in the appendix")
			}
			var all strings.Builder
			for _, m := range ms {
				got := python(t, dedent(m[1]))
				if want := strings.TrimSpace(dedent(m[2])); got != want {
					t.Errorf("the output shown is not the executed one:\nshown:\n%s\nrun:\n%s", want, got)
				}
				all.WriteString(got + "\n")
			}
			body := w.text[:strings.LastIndex(w.text, w.parts[2])]
			for _, q := range quoted[w.name] {
				if !strings.Contains(all.String(), q) {
					t.Errorf("the run does not print %q", q)
				}
				if !strings.Contains(body, q) && !strings.Contains(body, strings.ReplaceAll(q, "^", `\^{}`)) {
					t.Errorf("no verification line quotes %q", q)
				}
			}
		})
	}
}

// compileFails compiles text and wants the program to refuse it with msg.
func compileFails(t *testing.T, name, text, msg, program string, args ...string) {
	t.Helper()
	dir, out, err := run(t, name, text, program, args...)
	if err == nil || !strings.Contains(string(out)+logTail(dir, name, out), msg) {
		t.Errorf("%s compiled a rubric whose points do not add up (err %v)\n%s", name, err, logTail(dir, name, out))
	}
}

// replaceLast replaces the last old in s (the example, not the comment
// that shows the usage).
func replaceLast(s, old, repl string) string {
	i := strings.LastIndex(s, old)
	if i < 0 {
		return s
	}
	return s[:i] + repl + s[i+len(old):]
}

// A rubric whose step points do not add up to the task's points stops the
// compile, so a learner never grades against a wrong total.
func TestRubricMustAddUp(t *testing.T) {
	t.Parallel()
	const msg = "rubric: the points of the steps do not add up"
	t.Run("typst", func(t *testing.T) {
		t.Parallel()
		bad := replaceLast(templates.Typst(), "#rubric(points: 4,", "#rubric(points: 5,")
		if bad == templates.Typst() {
			t.Fatal("the example has no rubric of 4 points")
		}
		compileFails(t, "solution.typ", bad, msg, "typst", "compile", "solution.typ")
	})
	t.Run("latex", func(t *testing.T) {
		t.Parallel()
		bad := replaceLast(templates.LaTeX(), `\begin{rubric}{4}`, `\begin{rubric}{5}`)
		if bad == templates.LaTeX() {
			t.Fatal("the example has no rubric of 4 points")
		}
		compileFails(t, "solution.tex", bad, msg, "latexmk",
			"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error", "solution.tex")
	})
}

// pdfText is the text of a PDF; it skips without pdftotext.
func pdfText(t *testing.T, pdf string) string {
	t.Helper()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext is not installed; the PDF's parts are not checked")
	}
	out, err := exec.CommandContext(t.Context(), "pdftotext", pdf, "-").CombinedOutput() //nolint:gosec // a PDF of the test
	if err != nil {
		t.Fatalf("pdftotext: %v\n%s", err, out)
	}
	return string(out)
}

// The sheet's switches: with solutions the hints, the worked solutions and
// the appendix follow the tasks; without solutions only the tasks; with
// hints alone the hint page but no solution.
func TestSheetPartsFollowTheSwitches(t *testing.T) {
	t.Parallel()
	latex := []string{"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error"}
	cases := []struct {
		name                   string
		typst, tex             []string
		hints, solutions, apdx bool
	}{
		{"with solutions", nil, nil, true, true, true},
		{"without solutions", []string{"--input", "solutions=false"}, []string{`-usepretex=\def\hidesolutions{}`}, false, false, false},
		{"hints only", []string{"--input", "solutions=false", "--input", "hints=true"},
			[]string{`-usepretex=\def\hidesolutions{}\def\showhints{}`}, true, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for kind, pdf := range map[string]func() string{
				"typst": func() string {
					return compile(t, "sheet.typ", templates.SheetTypst(), "typst", append(append([]string{"compile"}, c.typst...), "sheet.typ")...)
				},
				"latex": func() string {
					return compile(t, "sheet.tex", templates.SheetLaTeX(), "latexmk", append(append(append([]string{}, latex...), c.tex...), "sheet.tex")...)
				},
			} {
				text := pdfText(t, pdf())
				for label, want := range map[string]bool{"Hinweis 1.": c.hints, "Schritt 1:": c.solutions,
					"Anhang": c.apdx, "Aufgabe 2 (Programmieren)": true} {
					if strings.Contains(text, label) != want {
						t.Errorf("%s: %q shown %v, want %v", kind, label, !want, want)
					}
				}
			}
		})
	}
}
