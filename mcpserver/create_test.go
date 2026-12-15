// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"
)

// exercise_create scopes the tasks from the course, designs them in its
// style without copying, verifies each by an executed check or a complete
// proof, and says why each task is worth doing.
func TestExerciseCreateVerifiesEveryTask(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exercise_create", map[string]any{
		"course": "Analysis I", "topic": "Grenzwerte", "sections": "Kapitel 2", "kind": "exam", "count": "4",
		"difficulty": "exam level",
	}))
	for _, want := range []string{
		"Analysis I", "Grenzwerte", "Kapitel 2", "exam", "4", "exam level",
		// 1. scope
		"exam rules", "past exams", "point scale", "notation",
		// 2. design
		"Never copy an existing task", "inspired", "points", "estimated time", "where the course teaches the method",
		// 3. verify
		"executed check, not by reasoning alone", "say which",
		"script and its output", "reference solution", "tests", "run them", "command and the test result",
		"complete written proof", "consistent and sufficient",
		// the check tools, one line per family
		"fractions.Fraction", "never floats", "brute force", "SymPy", "simplify(a - b) == 0", "random points",
		"differentiating", "substituting it back", "NumPy/SciPy", "Octave", "Julia", "R or scipy.stats",
		"Monte Carlo run with a fixed seed", "PARI/GP", "GAP", "Maxima", "Sage", "Z3", "exhaustive enumeration",
		"Lean 4 with Mathlib", "verified by hand (not machine-checked)", "standard test runner", "pint",
		"two independent checks", "tool, version, command and output",
		"Verification:", "verified", "unverified",
		"Never call a task verified without an executed check; a complete proof without a proof assistant is verified by hand.",
		"fixed or dropped",
		// 4. meaningfulness
		"learning goal", "grading criteria", "worth doing",
		// 5. output
		"the course's language", "in the chat",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("exercise_create lacks %q", want)
		}
	}
	if strings.Contains(text, "moodlemcp://templates/") {
		t.Error("format none attached a template")
	}
}

// Defaults: practice tasks of the course's usual difficulty, solutions in
// the sheet, the topics of the latest lectures.
func TestExerciseCreateDefaults(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I"}))
	for _, want := range []string{"practice", "the latest lectures", "the course's usual level", "with their solutions"} {
		if !strings.Contains(text, want) {
			t.Errorf("exercise_create (defaults) lacks %q", want)
		}
	}
}

// format typst or latex attaches the sheet template; solutions yes, no
// or separate say which PDFs to make, with the switch of the template.
func TestExerciseCreateFormatsAndSolutions(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	cases := []struct{ format, solutions, uri, want string }{
		{"typst", "separate", "moodlemcp://templates/sheet.typ", "typst compile --input solutions=false"},
		{"latex", "separate", "moodlemcp://templates/sheet.tex", `-usepretex="\def\hidesolutions{}"`},
		{"typst", "no", "moodlemcp://templates/sheet.typ", "without solutions"},
		{"latex", "yes", "moodlemcp://templates/sheet.tex", "latexmk -pdf -no-shell-escape"},
	}
	for _, c := range cases {
		r := fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I", "format": c.format, "solutions": c.solutions})
		text := promptText(t, r)
		for _, want := range []string{c.uri, c.want, "Never overwrite an existing file", "writes nothing", "which program to install"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s/%s lacks %q", c.format, c.solutions, want)
			}
		}
		msgs, _ := r.Result["messages"].([]any)
		if len(msgs) != 2 {
			t.Fatalf("%s: %d messages", c.format, len(msgs))
		}
		m, _ := msgs[1].(map[string]any)
		content, _ := m["content"].(map[string]any)
		if res, _ := content["resource"].(map[string]any); res["uri"] != c.uri {
			t.Errorf("%s: attached %v", c.format, content)
		}
	}
	if text := promptText(t, fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I", "solutions": "separate"})); !strings.Contains(text, "two parts") {
		t.Errorf("separate in the chat: %s", text)
	}
}

func TestExerciseCreateArguments(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for arg, msg := range map[string]string{
		"kind":      "kind must be practice, exam or tutorial",
		"solutions": "solutions must be yes, no or separate",
		"format":    "format must be none, latex or typst",
		"count":     "count must be a whole number from 1 to 30",
	} {
		r := fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I", arg: "zz-bad"})
		if r.Error == nil || strings.Contains(r.Raw, "zz-bad") || !strings.Contains(r.Raw, msg) {
			t.Errorf("%s: %s", arg, r.Raw)
		}
	}
	for _, n := range []string{"0", "31", "-2", "3.5"} {
		if r := fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I", "count": n}); r.Error == nil {
			t.Errorf("count %s accepted", n)
		}
	}
	r := fx.getPrompt("exercise_create", map[string]any{"course": "Analysis I", "kind": "Tutorial", "count": "30"})
	if r.Error != nil || !strings.Contains(promptText(t, r), "tutorial") {
		t.Errorf("kind Tutorial, count 30: %s", r.Raw)
	}
}

func TestExerciseCreateCompletion(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for arg, want := range map[string]int{"kind": 3, "solutions": 3, "format": 3, "difficulty": 4} {
		p := map[string]any{
			"ref":      map[string]any{"type": "ref/prompt", "name": "exercise_create"},
			"argument": map[string]any{"name": arg, "value": ""},
			"_meta":    meta(false),
		}
		r := fx.post(v2("completion/complete", ""), "completion/complete", 4, p)
		c, _ := r.Result["completion"].(map[string]any)
		if v, _ := c["values"].([]any); len(v) != want {
			t.Errorf("%s: %s", arg, r.Raw)
		}
	}
}
