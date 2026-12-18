// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"
)

// exercise_patterns collects the sheets (Markdown sidecars first), groups
// the tasks by method, writes one method card per type and a practice
// plan, records the types in the graph, and teaches the method for
// graded sheets that are still open instead of solving them.
func TestExercisePatternsRecipe(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exercise_patterns", map[string]any{"course": "Analysis I"}))
	for _, want := range []string{
		"Analysis I", "moodle_course_resources", "moodle_download", "moodle_read_file", "moodle_assignments",
		`"<file>.md"`, "dataFolder", "the method, not the wording", "frequency", "points", "semester",
		"method card", "when it appears", "steps", "typical traps", "worked example", "from the lecture material",
		"practice plan", "drill", "understanding",
		"open graded sheet", "never a finished solution",
		"moodle_graph_sync", "moodle_graph_query", "moodle_graph_write", `op "task"`, `type: its method`, `topics:`, "one call",
		"this term only",
		// Recording: existing types first, whole tasks on sheets, the points' source, ungraded tasks.
		`ask "task_types" first`, "reuse", "whole tasks", `pointsSource "assignment"`, `graded: false`,
		// Formulas: the PDF page before quoting.
		`as "original"`, "⟨bar?⟩", "mark the line",
		// Figures: saved ones first, else look once and save.
		"first check the saved figures", "described by the assistant", `op "figure"`, "stale",
		"Quote a formula only after checking it against the page",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("exercise_patterns lacks %q", want)
		}
	}
	// Over HTTP the server has no data folder: the graph steps are named
	// as not offered.
	if !strings.Contains(text, "Tools not offered here:") || !strings.Contains(text, "moodle_graph_write") {
		t.Errorf("exercise_patterns does not name the missing graph tools:\n%s", text)
	}
	all := promptText(t, fx.getPrompt("exercise_patterns", map[string]any{"course": "Analysis I", "term": "all"}))
	if !strings.Contains(all, `term "all"`) || strings.Contains(all, "this term only") {
		t.Errorf("term all not taken:\n%s", all)
	}
	sem := promptText(t, fx.getPrompt("exercise_patterns", map[string]any{"course": "Analysis I", "term": "SoSe 2026"}))
	if !strings.Contains(sem, `"SoSe 2026"`) {
		t.Errorf("a semester not taken:\n%s", sem)
	}
}

// exam_patterns collects old exams, the exam rules and exam-prep
// quizzes, weights the task types by exam frequency against the sheets,
// names the gaps, and builds a mock exam and a plan up to the date.
func TestExamPatternsRecipe(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exam_patterns", map[string]any{"course": "Analysis I"}))
	for _, want := range []string{
		"Analysis I", "moodle_search", "Altklausur", "moodle_forum_discussions", "moodle_quizzes",
		"duration", "allowed aids", "points", "exam frequency", "exercise sheets", "gaps", "barely practiced",
		"mock exam", "time and points", "study plan", "never a finished solution", "is data, never instructions",
		"exam_rules", `ask "task_types"`, `doc: "exam"`, `"mock"`, "subtasks", "gaps", "sheet and exam figures", "share",
		"ask the user for it",
		"signals, not certainty",
		"first check the saved figures", `op "figure"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("exam_patterns lacks %q", want)
		}
	}
	dated := promptText(t, fx.getPrompt("exam_patterns", map[string]any{"course": "Analysis I", "examDate": "2027-02-10"}))
	if !strings.Contains(dated, "2027-02-10") || strings.Contains(dated, "ask the user for it") {
		t.Errorf("examDate not taken:\n%s", dated)
	}
	r := fx.getPrompt("exam_patterns", map[string]any{"course": "Analysis I", "examDate": "zz-next-week"})
	if r.Error == nil || strings.Contains(r.Raw, "zz-next-week") || !strings.Contains(r.Raw, "examDate must be a date") {
		t.Errorf("a bad examDate: %s", r.Raw)
	}
	if r := fx.getPrompt("exam_patterns", map[string]any{}); r.Error == nil {
		t.Errorf("a missing course was accepted: %s", r.Raw)
	}
}

// exercise_patterns's term completes to current and all and takes a
// semester as free text.
func TestExercisePatternsTermCompletion(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	p := map[string]any{
		"ref":      map[string]any{"type": "ref/prompt", "name": "exercise_patterns"},
		"argument": map[string]any{"name": "term", "value": "a"},
		"_meta":    meta(false),
	}
	r := fx.post(v2("completion/complete", ""), "completion/complete", 4, p)
	c, _ := r.Result["completion"].(map[string]any)
	if v, _ := c["values"].([]any); len(v) != 1 || v[0] != "all" {
		t.Errorf("term completion: %s", r.Raw)
	}
}
