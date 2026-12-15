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

// nameCheck runs the name check the prompts give (LaTeXNameCheck, in sh)
// on text and returns what it prints: the names the document must lose.
// Without sh and grep it runs the same patterns in Go.
func nameCheck(t *testing.T, allowed, text string) []string {
	t.Helper()
	_, errSh := exec.LookPath("sh")
	if _, err := exec.LookPath("grep"); err != nil || errSh != nil {
		keep := regexp.MustCompile(`^(?:` + allowed + `)$`)
		var out []string
		for _, m := range regexp.MustCompile(templates.LaTeXNames).FindAllString(text, -1) {
			if !keep.MatchString(m) {
				out = append(out, m)
			}
		}
		return out
	}
	file := filepath.Join(t.TempDir(), "doc.tex")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "sh", "-c", templates.LaTeXNameCheck(allowed, file)).Output() //nolint:gosec // the check under test on the test's own file
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
		return nil
	}
	if err != nil {
		t.Fatalf("name check: %v\n%s", err, out)
	}
	return strings.Fields(string(out))
}

// refused tells whether the prompts' checks stop a document: the read
// check finds something or the name check lists a name.
func refused(t *testing.T, allowed, text string) bool {
	t.Helper()
	return grepFinds(t, templates.LaTeXReadCheck, text) || len(nameCheck(t, allowed, text)) > 0
}

// buildForms are forms that build the name of a read and passed the read
// check alone, and more of their kind;
// %s is the file's path. Each read the canary in a TeX Live 2026 test.
var buildForms = map[string]string{
	"@@input":       `\makeatletter\@@input %s \makeatother`,
	"@@input{}":     `\makeatletter\@@input{%s}\makeatother`,
	"@input":        `\makeatletter\@input{%s}\makeatother`,
	"@nameuse":      `\makeatletter\@nameuse{input}{%s}\makeatother`,
	"lst@":          `\makeatletter\lst@InputListing{%s}\makeatother`,
	"ior":           `\ExplSyntaxOn \ior_open:Nn \g_tmpa_ior {%s} \ior_str_get:NN \g_tmpa_ior \l_tmpa_tl \tl_use:N \l_tmpa_tl \ExplSyntaxOff`,
	"tex_input":     `\ExplSyntaxOn \tex_input:D %s ~ \ExplSyntaxOff`,
	"tex_input{}":   `\ExplSyntaxOn \tex_input:D {%s} \ExplSyntaxOff`,
	"use:c":         `\ExplSyntaxOn \use:c {input} {%s} \ExplSyntaxOff`,
	"UseName":       `\UseName{input}{%s}`,
	"begin{input}":  `\begin{input}{%s}`,
	"begin {input}": `\begin {input}{%s}`,
	"begin macro":   `\def\x{input}\begin\x{%s}`,
	"begin newline": "\\begin\n{input}{%s}",
	"env atletter":  `\begin{makeatletter}\@@input %s \end{makeatletter}`,
}

// preamble holds the template's packages.
const preamble = "\\documentclass[11pt,a4paper]{article}\n\\usepackage[utf8]{inputenc}\n\\usepackage{listings}\n" +
	"\\usepackage[hidelinks]{hyperref}\n\\begin{document}\n"

// doc is a document that reads path by form.
func doc(form, path string) string {
	return preamble + strings.ReplaceAll(form, "%s", path) + "\n\\end{document}\n"
}

// The prompts' checks refuse every form of a read, the built names
// included, for each template; the name check alone refuses every
// built one.
func TestChecksRefuseEveryReadForm(t *testing.T) {
	t.Parallel()
	for _, tpl := range []struct{ name, text string }{{"solution.tex", templates.LaTeX()}, {"sheet.tex", templates.SheetLaTeX()}} {
		allowed := templates.LaTeXAllowed(tpl.text)
		for name, form := range buildForms {
			if got := nameCheck(t, allowed, doc(form, "../secret.txt")); len(got) == 0 {
				t.Errorf("%s: the name check passes %s: %s", tpl.name, name, form)
			}
		}
		for name, form := range readForms {
			if !refused(t, allowed, doc(form, "../secret.txt")) {
				t.Errorf("%s: the checks pass %s: %s", tpl.name, name, form)
			}
		}
	}
}

// The templates pass the name check as they are, and so does a filled-in
// document with math, environments and a code listing with escapes.
func TestTemplatesPassTheNameCheck(t *testing.T) {
	t.Parallel()
	filled := "\\begin{align*}\n\\sum_{i=1}^n \\alpha_i &\\to \\infty, \\quad \\lim_{x\\to 0} \\frac{\\sin x}{x} = 1\\\\\n" +
		"\\int_0^1 e^x \\,\\mathrm{d}x &= e - 1 \\approx 1{,}718\n\\end{align*}\n" +
		"\\begin{enumerate}\\item \\textbf{a)} \\emph{Größe} \\textbackslash{} \\{ \\} \\$ \\& \\# \\_ \\% \\^{} \\~{}\\end{enumerate}\n" +
		"\\begin{lstlisting}[language=Python]\nprint(\"a\\t\", x, \"\\n\")\n\\end{lstlisting}\n"
	for _, tpl := range []struct{ name, text string }{{"solution.tex", templates.LaTeX()}, {"sheet.tex", templates.SheetLaTeX()}} {
		allowed := templates.LaTeXAllowed(tpl.text)
		if got := nameCheck(t, allowed, tpl.text); len(got) > 0 {
			t.Errorf("the name check lists %q in %s", got, tpl.name)
		}
		withMath := strings.Replace(tpl.text, "\\end{document}", filled+"\\end{document}", 1)
		if got := nameCheck(t, allowed, withMath); len(got) > 0 {
			t.Errorf("the name check lists %q in a filled-in %s", got, tpl.name)
		}
	}
}

// No template holds a name the allowed pattern must never hold, so that
// leaving those out changes nothing for a filled-in template; the allowed
// pattern matches none of them.
func TestAllowedPatternHoldsNoRead(t *testing.T) {
	t.Parallel()
	for _, tpl := range []struct{ name, text string }{{"solution.tex", templates.LaTeX()}, {"sheet.tex", templates.SheetLaTeX()}} {
		keep := regexp.MustCompile(`^(?:` + templates.LaTeXAllowed(tpl.text) + `)$`)
		for _, name := range []string{
			`\begin`, `\end`, `\input`, `\include`, `\csname`, `\expandafter`, `\string`, `\scantokens`, `\catcode`,
			`\makeatletter`, `\ExplSyntaxOn`, `\UseName`, `\use`, `\RequirePackage`, `\endinput`, `\@input`,
			`\begin{input}`, `\begin{makeatletter}`, `\begin{ExplSyntaxOn}`, `\end{input}`,
		} {
			if keep.MatchString(name) {
				t.Errorf("%s: the allowed pattern holds %s", tpl.name, name)
			}
		}
	}
}

// The PowerShell form of the name check lists the same names as grep.
func TestNameCheckInPowerShell(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("pwsh"); err != nil {
		t.Skip("PowerShell is not installed")
	}
	allowed := templates.LaTeXAllowed(templates.LaTeX())
	for _, c := range []struct {
		text string
		want []string
	}{
		{templates.LaTeX(), nil},
		{doc(buildForms["UseName"], "x"), []string{`\UseName`}},
		{doc(buildForms["begin{input}"], "x"), []string{`\begin{input}`}},
		{doc(buildForms["@@input"], "x"), []string{`\makeatletter`, `\@@input`, `\makeatother`}},
	} {
		file := filepath.Join(t.TempDir(), "doc.tex")
		if err := os.WriteFile(file, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		script := templates.LaTeXNameCheckPowerShell(allowed, file)
		out, err := exec.CommandContext(t.Context(), "pwsh", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput() //nolint:gosec // the check under test on the test's own file
		if err != nil {
			t.Fatalf("pwsh: %v\n%s", err, out)
		}
		if got := strings.Fields(string(out)); strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("PowerShell lists %q, want %q", got, c.want)
		}
	}
}

// A canary file made for this test, outside the compile folder: every
// read form above put it into the PDF on TeX Live 2026, even with
// openin_any=p (it does not stop absolute reads here). Each form is
// compiled; one whose canary reaches the PDF while the checks pass it
// fails the test. The plain \input form must leak, which shows that the
// test sees a leak.
//
// Not parallel: it sets openin_any for its runs.
func TestCanaryNeverReachesAPDFTheChecksPass(t *testing.T) {
	const canary = "CANARYmoodlemcpXQ"
	canaryFile := filepath.Join(t.TempDir(), "canary.txt")
	for _, f := range []string{canaryFile, canaryFile + ".def"} { // inputencoding reads the path with .def
		if err := os.WriteFile(f, []byte(canary+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("openin_any", "p")
	allowed := templates.LaTeXAllowed(templates.LaTeX())
	leaks := func(form string) bool {
		t.Helper()
		dir, _, err := run(t, "leak.tex", doc(form, canaryFile), "latexmk", append(append([]string{}, latexArgs...), "leak.tex")...)
		if err != nil {
			return false // TeX stopped: nothing to read in a PDF
		}
		return strings.Contains(pdfText(t, filepath.Join(dir, "leak.pdf")), canary)
	}
	if !leaks(`\input{%s}`) {
		t.Fatal("the plain \\input form did not leak: the test cannot see a leak")
	}
	if !refused(t, allowed, doc(`\input{%s}`, canaryFile)) {
		t.Error("the checks pass the plain \\input form")
	}
	for _, forms := range []map[string]string{buildForms, readForms} {
		for name, form := range forms {
			if leaks(form) && !refused(t, allowed, doc(form, canaryFile)) {
				t.Errorf("%s: the canary reached the PDF and the checks pass it: %q", name, form)
			}
		}
	}
}
