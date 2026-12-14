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

