// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// latexArgs are the prompts' compile flags (no shell escape).
var latexArgs = []string{"-pdf", "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error"}

// grepFinds runs the check the prompts give (grep -nE with the pattern)
// on text, or Go's regexp where grep is missing, and tells whether it
// found anything.
func grepFinds(t *testing.T, pattern, text string) bool {
	t.Helper()
	if _, err := exec.LookPath("grep"); err != nil {
		return regexp.MustCompile(pattern).MatchString(text)
	}
	file := filepath.Join(t.TempDir(), "doc.tex")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "grep", "-nE", pattern, file).CombinedOutput() //nolint:gosec // the check under test on the test's own file
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false
	}
	if err != nil {
		t.Fatalf("grep: %v\n%s", err, out)
	}
	return true
}

// readForms are the ways a LaTeX document can pull in another file's
// text; %s is the file's path.
var readForms = map[string]string{
	"input":         `\input{%s}`,
	"include":       `\include{%s}`,
	"lstinput":      `\lstinputlisting{%s}`,
	"verbatiminput": `\verbatiminput{%s}`,
	"openin":        `\newread\r\openin\r=%s \read\r to\x \x`,
	"iffileexists":  `\IfFileExists{%s}{yes}{no}`,
	"inputif":       `\InputIfFileExists{%s}{}{}`,
	"catchfile":     `\CatchFileDef{\x}{%s}{}\x`,
	"filedump":      `\pdffiledump length 100 {%s}`,
	"pdfobj":        `\immediate\pdfobj file {%s}`,
	"csname":        `\csname in` + `put\endcsname{%s}`,
	"caret":         `^^5cinput{%s}`,
	"expl3":         `\ExplSyntaxOn \file_input:n {%s} \ExplSyntaxOff`,
	"lua":           `\directlua{tex.print(io.open("%s"):read("*a"))}`,
}

// The read check the prompts give finds every way a document can read a
// file, and nothing in the templates themselves.
func TestLaTeXReadCheckFindsEveryReadForm(t *testing.T) {
	t.Parallel()
	for name, form := range readForms {
		doc := "\\documentclass{article}\n\\begin{document}\n" + strings.ReplaceAll(form, "%s", "../secret.txt") + "\n\\end{document}\n"
		if !grepFinds(t, templates.LaTeXReadCheck, doc) {
			t.Errorf("the read check misses %s: %s", name, form)
		}
	}
	for _, tpl := range []struct{ name, text string }{{"solution.tex", templates.LaTeX()}, {"sheet.tex", templates.SheetLaTeX()}} {
		if grepFinds(t, templates.LaTeXReadCheck, tpl.text) {
			t.Errorf("the read check finds something in %s", tpl.name)
		}
		if !grepFinds(t, templates.LaTeXPackageCheck, tpl.text) {
			t.Errorf("the package check finds no package line in %s", tpl.name)
		}
	}
}

// A canary file outside the compile folder, made for this test: TeX reads
// it into the PDF (openin_any is a no-op since TeX Live 2026, so no
// setting blocks it), which is why the prompts make the client run the
// read check before every compile; the check finds this document.
//
// Not parallel: it sets openin_any for its run.
func TestLaTeXCanaryReadIsCaughtByTheCheck(t *testing.T) {
	const canary = "CANARYmoodlemcpXQ"
	canaryFile := filepath.Join(t.TempDir(), "canary.txt")
	if err := os.WriteFile(canaryFile, []byte(canary+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := "\\documentclass{article}\n\\usepackage{listings}\n\\begin{document}\n" +
		"\\input{" + canaryFile + "}\n" +
		"\\newread\\r\\openin\\r=" + canaryFile + " \\read\\r to\\x \\x\\closein\\r\n" +
		"\\lstinputlisting{" + canaryFile + "}\n\\end{document}\n"
	if !grepFinds(t, templates.LaTeXReadCheck, doc) {
		t.Fatal("the read check misses the canary document")
	}
	// The paranoid setting once proposed, to show whether this
	// TeX honors it.
	t.Setenv("openin_any", "p")
	dir, out, err := run(t, "leak.tex", doc, "latexmk", append(append([]string{}, latexArgs...), "leak.tex")...)
	if err != nil {
		t.Fatalf("latexmk: %v\n%s", err, logTail(dir, "leak.tex", out))
	}
	text := pdfText(t, filepath.Join(dir, "leak.pdf"))
	if strings.Contains(text, canary) {
		t.Log("TeX read the canary outside the folder with openin_any=p: only the read check protects")
	} else {
		t.Log("this TeX refused to read the canary outside the folder")
	}
}

// Decimal points add up despite TeX's dimension rounding and Typst's
// floats (0.1 + 0.2 is not 0.3 in either); a wrong total still stops the
// compile.
func TestRubricWithDecimalPoints(t *testing.T) {
	t.Parallel()
	const msg = "rubric: the points of the steps do not add up"
	latex := func(base, total, rows string) string {
		return replaceLast(base, `\begin{rubric}{`+total, `\begin{rubric}{0.3}`+rows+`\end{rubric}`+"\n"+`\begin{rubric}{`+total)
	}
	typst := func(base, total, rows string) string {
		return replaceLast(base, "#rubric(points: "+total+",", "#rubric(points: 0.3, "+rows+")\n  #rubric(points: "+total+",")
	}
	for _, c := range []struct {
		name, text, total string
		tex               bool
	}{
		{"solution.tex", templates.LaTeX(), "4", true},
		{"sheet.tex", templates.SheetLaTeX(), "6", true},
		{"solution.typ", templates.Typst(), "4", false},
		{"sheet.typ", templates.SheetTypst(), "6", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.tex {
				good := latex(c.text, c.total, `\criterion{a}{0.1}\criterion{b}{0.1}\criterion{c}{0.1}`)
				good = latex(good, c.total, `\criterion{a}{0.1}\criterion{b}{0.2}`)
				compile(t, c.name, good, "latexmk", append(append([]string{}, latexArgs...), c.name)...)
				bad := latex(c.text, c.total, `\criterion{a}{0.1}\criterion{b}{0.3}`)
				compileFails(t, c.name, bad, msg, "latexmk", append(append([]string{}, latexArgs...), c.name)...)
				return
			}
			good := typst(c.text, c.total, `([a], 0.1), ([b], 0.2)`)
			good = typst(good, c.total, `([a], 0.1), ([b], 0.1), ([c], 0.1)`)
			compile(t, c.name, good, "typst", "compile", c.name)
			bad := typst(c.text, c.total, `([a], 0.1), ([b], 0.3)`)
			compileFails(t, c.name, bad, msg, "typst", "compile", c.name)
		})
	}
}

// The no-solutions switch survives every shell: double quotes keep the
// backslashes in POSIX shells, PowerShell and cmd alike.
func TestNoSolutionsSwitchSurvivesTheShell(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX shell")
	}
	out, err := exec.CommandContext(t.Context(), "sh", "-c", "printf %s "+templates.LaTeXNoSolutions).CombinedOutput() //nolint:gosec // a fixed constant of the package
	if err != nil {
		t.Fatal(err)
	}
	if want := `-usepretex=\def\hidesolutions{}`; string(out) != want {
		t.Errorf("the shell passes %q, want %q", out, want)
	}
	if strings.Contains(templates.LaTeXNoSolutions, "'") {
		t.Error("single quotes do not quote in cmd.exe")
	}
}
