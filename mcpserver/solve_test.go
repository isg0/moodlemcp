// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/mcpserver"
)

// exercise_solve does the research of exercise_help, then solves every
// subtask in the course's method, checks the results, states its
// assumptions and mentions the course's AI rule without refusing.
func TestExerciseSolveFollowsTheCourse(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exercise_solve", map[string]any{
		"course": "Analysis I", "sheet": "Blatt 3", "exercise": "Aufgabe 2",
	}))
	for _, want := range []string{
		"Blatt 3", "Aufgabe 2", "Analysis I",
		"mode outline", "Read the whole",
		"script", "tutorial slides", "published solutions",
		"Solve every subtask completely",
		"the way the course does", "notation", "level of detail",
		"the sheet's language",
		"only what the exercise asks",
		"method from:",
		"units", "plausib", "numeric check", "executed check", "SymPy", "fractions.Fraction", "pint",
		"two independent checks", "unverified with the reason",
		"assumptions",
		"AI", "one line", "do not refuse",
		"in the chat",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("exercise_solve lacks %q", want)
		}
	}
	for _, bad := range []string{"Mode: hints", "never write the text to hand in", "moodlemcp://templates/"} {
		if strings.Contains(text, bad) {
			t.Errorf("exercise_solve (no format) holds %q", bad)
		}
	}
}

// Without an exercise the prompt solves the whole sheet in order; lang
// sets the language of the solution.
func TestExerciseSolveWholeSheetAndLanguage(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exercise_solve", map[string]any{"course": "Analysis I", "sheet": "Blatt 3", "lang": "en"}))
	for _, want := range []string{"every exercise on the sheet, in order", `Write the solution in "en"`} {
		if !strings.Contains(text, want) {
			t.Errorf("exercise_solve lacks %q", want)
		}
	}
	if strings.Contains(text, "the sheet's language") {
		t.Error("lang did not replace the sheet's language")
	}
}

// format typst or latex: the template is attached as a resource, the
// compile commands are given (LaTeX without shell escape), files never
// overwritten, a missing program named, and the server writes nothing.
func TestExerciseSolveFormats(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	cases := []struct{ format, uri, command, mime string }{
		{"typst", "moodlemcp://templates/solution.typ", "typst compile ", "text/x-typst"},
		{"latex", "moodlemcp://templates/solution.tex", "latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error ", "text/x-tex"},
	}
	for _, c := range cases {
		r := fx.getPrompt("exercise_solve", map[string]any{"course": "Analysis I", "sheet": "Blatt 3", "format": c.format})
		text := promptText(t, r)
		for _, want := range []string{
			c.uri, c.command, "Never overwrite an existing file", "which program to install", "math syntax", "language set",
			"footnote", "current directory", "writes nothing",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s lacks %q", c.format, want)
			}
		}
		if c.format == "latex" && !strings.Contains(text, "never enable shell escape") {
			t.Errorf("latex lacks the shell escape rule")
		}
		msgs, _ := r.Result["messages"].([]any)
		if len(msgs) != 2 {
			t.Fatalf("%s: %d messages, want the text and the template", c.format, len(msgs))
		}
		m, _ := msgs[1].(map[string]any)
		content, _ := m["content"].(map[string]any)
		res, _ := content["resource"].(map[string]any)
		if content["type"] != "resource" || res["uri"] != c.uri || res["mimeType"] != c.mime ||
			!strings.Contains(res["text"].(string), "Übungsblatt") {
			t.Errorf("%s: attached %v", c.format, content)
		}
	}
}

func TestExerciseSolveArguments(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.getPrompt("exercise_solve", map[string]any{"course": "Analysis I", "sheet": "Blatt 3", "format": "zz-docx"})
	if r.Error == nil || strings.Contains(r.Raw, "zz-docx") || !strings.Contains(r.Raw, "format must be none, latex or typst") {
		t.Errorf("an unknown format: %s", r.Raw)
	}
	r = fx.getPrompt("exercise_solve", map[string]any{"course": "Analysis I"})
	if r.Error == nil {
		t.Errorf("a missing sheet was accepted: %s", r.Raw)
	}
	r = fx.getPrompt("exercise_solve", map[string]any{"course": "Analysis I", "sheet": "Blatt 3", "format": "TYPST"})
	if r.Error != nil || !strings.Contains(promptText(t, r), "typst compile") {
		t.Errorf("format in capitals: %s", r.Raw)
	}
	if text := promptText(t, fx.getPrompt("exercise_solve", map[string]any{
		"course": "Analysis I", "sheet": "Blatt 3", "format": "none",
	})); !strings.Contains(text, "in the chat") {
		t.Errorf("format none: %s", text)
	}
}

func TestExerciseSolveFormatCompletion(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	p := map[string]any{
		"ref":      map[string]any{"type": "ref/prompt", "name": "exercise_solve"},
		"argument": map[string]any{"name": "format", "value": "t"},
		"_meta":    meta(false),
	}
	r := fx.post(v2("completion/complete", ""), "completion/complete", 4, p)
	c, _ := r.Result["completion"].(map[string]any)
	if v, _ := c["values"].([]any); len(v) != 1 || v[0] != "typst" {
		t.Errorf("format t: %s", r.Raw)
	}
}

// Through the SDK's own client, the template arrives as an embedded
// resource next to the text.
func TestExerciseSolveThroughTheSDKClient(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	cs := sdkClient(t, mcpserver.NewServer(fx.reg, fx.sess, fx.pol, mcpserver.Options{}))
	res, err := cs.GetPrompt(t.Context(), &mcp.GetPromptParams{Name: "exercise_solve", Arguments: map[string]string{
		"course": "Analysis I", "sheet": "Blatt 3", "format": "latex",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("%d messages", len(res.Messages))
	}
	er, _ := res.Messages[1].Content.(*mcp.EmbeddedResource)
	if er == nil || er.Resource == nil || !strings.Contains(er.Resource.Text, `\documentclass`) {
		t.Errorf("template: %+v", res.Messages[1].Content)
	}
}
