// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// The LaTeX prompts give the name check for their own template, in sh
// and PowerShell, and send a document the check refuses to Typst. The
// command as the prompt gives it passes the template and refuses a
// document that builds the name of a read.
func TestLaTeXOutputRunsTheNameCheck(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, c := range []struct{ name, file, tex string }{
		{"exercise_solve", "solution.tex", templates.LaTeX()},
		{"exercise_create", "sheet.tex", templates.SheetLaTeX()},
	} {
		text := promptText(t, fx.getPrompt(c.name, map[string]any{"course": "Analysis I", "sheet": "Blatt 3", "format": "latex"}))
		allowed := templates.LaTeXAllowed(c.tex)
		for _, want := range []string{
			templates.LaTeXNameCheck(allowed, c.file),
			templates.LaTeXNameCheckPowerShell(allowed, c.file),
			"each must print nothing", "write it in Typst instead", `never add \makeatletter, \ExplSyntaxOn, \csname`,
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s latex lacks %.80q", c.name, want)
			}
		}
		if _, err := exec.LookPath("sh"); err != nil {
			continue
		}
		_, rest, _ := strings.Cut(text, "The name check (every command and environment must be the template's own or a common math or text one): ")
		cmd, _, _ := strings.Cut(rest, " (PowerShell: ")
		for _, d := range []struct {
			doc  string
			pass bool
		}{
			{c.tex, true},
			{strings.Replace(c.tex, `\end{document}`, `\UseName{input}{../secret.txt}`+"\n"+`\end{document}`, 1), false},
			{strings.Replace(c.tex, `\end{document}`, `\begin{input}{../secret.txt}`+"\n"+`\end{document}`, 1), false},
		} {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, c.file), []byte(d.doc), 0o600); err != nil {
				t.Fatal(err)
			}
			run := exec.CommandContext(t.Context(), "sh", "-c", cmd) //nolint:gosec // the prompt's own check on the test's own file
			run.Dir = dir
			out, err := run.Output()
			var exit *exec.ExitError
			if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
				t.Fatalf("%s: the name check failed to run: %v", c.name, err)
			}
			if passed := len(out) == 0; passed != d.pass {
				t.Errorf("%s: the name check printed %q, want pass %v", c.name, out, d.pass)
			}
		}
	}
}

// A LaTeX template carries the safety line in its listed description and
// in its own header, for a client that reads it without a prompt.
func TestLaTeXTemplatesCarryTheSafetyLine(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.post(v2("resources/list", ""), "resources/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := r.Result["resources"].([]any)
	seen := 0
	for _, x := range list {
		res, _ := x.(map[string]any)
		if res["mimeType"] != "text/x-tex" {
			continue
		}
		seen++
		if d, _ := res["description"].(string); !strings.Contains(d, "run the read check and the name check") ||
			!strings.Contains(d, "no TeX setting stops it") {
			t.Errorf("%v: the description lacks the safety line: %s", res["uri"], d)
		}
	}
	if seen != 2 {
		t.Errorf("%d LaTeX templates listed", seen)
	}
	for name, tex := range map[string]string{"solution.tex": templates.LaTeX(), "sheet.tex": templates.SheetLaTeX()} {
		head, _, _ := strings.Cut(tex, `\documentclass`)
		if !strings.Contains(head, "% Safety: TeX reads any file you can read into the PDF") || !strings.Contains(head, "name check") {
			t.Errorf("%s: the header lacks the safety line", name)
		}
	}
}
