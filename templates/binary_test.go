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

// binaryDocs are documents with a byte that makes grep take a file for
// binary (a NUL, which TeX ignores, or a byte that is not UTF-8) before a
// read and a built read.
var binaryDocs = map[string]string{
	"nul":      "\\documentclass{article}\n\\begin{document}\n%\x00\n\\input{../secret.txt}\n\\UseName{input}{x}\n\\end{document}\n",
	"not utf8": "\\documentclass{article}\n\\begin{document}\n%\xff\xfe\n\\input{../secret.txt}\n\\UseName{input}{x}\n\\end{document}\n",
}

// The checks read a file with a binary byte as text: the read check
// prints the read and the name check the built one, in sh and in
// PowerShell, instead of printing nothing.
func TestChecksReadPastBinaryBytes(t *testing.T) {
	t.Parallel()
	allowed := templates.LaTeXAllowed(templates.LaTeX())
	_, errPwsh := exec.LookPath("pwsh")
	for name, text := range binaryDocs {
		if !grepFinds(t, templates.LaTeXReadCheck, text) {
			t.Errorf("%s: the read check prints nothing", name)
		}
		if got := nameCheck(t, allowed, text); !strings.Contains(strings.Join(got, " "), `\UseName`) {
			t.Errorf("%s: the name check prints %q", name, got)
		}
		if errPwsh != nil {
			continue
		}
		file := filepath.Join(t.TempDir(), "doc.tex")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		for check, want := range map[string]string{
			templates.LaTeXReadCheckPowerShell(file):          "secret.txt",
			templates.LaTeXNameCheckPowerShell(allowed, file): "UseName",
		} {
			out, err := exec.CommandContext(t.Context(), "pwsh", "-NoProfile", "-NonInteractive", "-Command", check).CombinedOutput() //nolint:gosec // the check under test on the test's own file
			if err != nil {
				t.Fatalf("pwsh: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: PowerShell prints %q, want %q", name, out, want)
			}
		}
	}
}
