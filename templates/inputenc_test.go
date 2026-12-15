// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// encodingForms set listings' inputencoding key, which hands its value to
// inputenc's \inputencoding, and that runs \input{value.def}. %s is the
// file's path without its .def ending. The built form names the key
// through macros (keyval looks a key up with \csname), so no list of keys
// in the text can find it.
var encodingForms = map[string]string{
	"key":       "\\begin{lstlisting}[inputencoding=%s]\nx\n\\end{lstlisting}",
	"built key": "\\def\\a{input}\\def\\b{encoding}\\lstset{\\a\\b=%s}\n\\begin{lstlisting}\nx\n\\end{lstlisting}",
}

// packageLines is what the prompts' package check prints for text,
// without the line numbers: the lines that must be the template's own.
func packageLines(t *testing.T, text string) string {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no POSIX shell")
	}
	file := filepath.Join(t.TempDir(), "doc.tex")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "sh", "-c", templates.LaTeXPackageCheckCommand(file)).Output() //nolint:gosec // the check under test on the test's own file
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatalf("package check: %v\n%s", err, out)
	}
	var lines []string
	for l := range strings.Lines(string(out)) {
		_, rest, _ := strings.Cut(l, ":")
		lines = append(lines, rest)
	}
	return strings.Join(lines, "")
}

// A document that keeps a template's own preamble cannot read a file
// through listings' inputencoding key: the templates load no inputenc
// (pdfLaTeX reads UTF-8 by default since 2018), so the key changes
// nothing, written out or built. With inputenc added the key reads the
// canary into the PDF, which shows that the test sees a leak; the package
// check refuses that document, and the read check the written-out key.
//
// Not parallel: it sets openin_any for its runs.
func TestListingsInputEncodingReadsNothing(t *testing.T) {
	const canary = "CANARYmoodlemcpXQ"
	path := filepath.Join(t.TempDir(), "canary")
	if err := os.WriteFile(path+".def", []byte(canary+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("openin_any", "p")
	leaks := func(text string) bool {
		t.Helper()
		dir, _, err := run(t, "enc.tex", text, "latexmk", append(append([]string{}, latexArgs...), "enc.tex")...)
		if err != nil {
			return false // TeX stopped: nothing to read in a PDF
		}
		return strings.Contains(pdfText(t, filepath.Join(dir, "enc.pdf")), canary)
	}
	for _, tpl := range []struct{ name, text string }{{"solution.tex", templates.LaTeX()}, {"sheet.tex", templates.SheetLaTeX()}} {
		head, _, ok := strings.Cut(tpl.text, `\begin{document}`)
		if !ok {
			t.Fatalf("%s has no document", tpl.name)
		}
		own := packageLines(t, tpl.text)
		withInputenc := strings.Replace(head, `\usepackage{listings}`, "\\usepackage[utf8]{inputenc}\n\\usepackage{listings}", 1)
		for name, form := range encodingForms {
			body := "\\begin{document}\n" + strings.ReplaceAll(form, "%s", path) + "\n\\end{document}\n"
			doc := head + body
			if packageLines(t, doc) != own {
				t.Fatalf("%s %s: the document's package lines are not the template's", tpl.name, name)
			}
			if leaks(doc) {
				t.Errorf("%s %s: the canary reached the PDF with the template's own preamble", tpl.name, name)
			}
			bad := withInputenc + body
			if !leaks(bad) {
				t.Fatalf("%s %s: no leak with inputenc: the test cannot see a leak", tpl.name, name)
			}
			if packageLines(t, bad) == own {
				t.Errorf("%s %s: the package check passes inputenc", tpl.name, name)
			}
			if name == "key" && !grepFinds(t, templates.LaTeXReadCheck, bad) {
				t.Errorf("%s: the read check misses the inputencoding key", tpl.name)
			}
		}
	}
}
