// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// quizDue is moodle_due's item of Quiz 1 (cmid 505) on a line whose
// attempts of the quiz are the given states.
func quizDue(t *testing.T, line testmoodle.Line, states ...string) map[string]any {
	t.Helper()
	e := newEnvLine(t, line)
	e.f.Lock(func() {
		e.f.QuizAttempts[71] = nil
		for _, s := range states {
			e.f.QuizAttempts[71] = append(e.f.QuizAttempts[71], map[string]any{"state": s, "timestart": testmoodle.LastWeek})
		}
	})
	for _, it := range items(e.ok(tools.ToolDue, `{"days":14,"detail":"full"}`), "items") {
		if it["name"] == "Quiz 1" {
			return it
		}
	}
	t.Fatalf("Quiz 1 is not due")
	return nil
}

// Moodle 5.0 added two attempt states that mod_quiz_get_user_quiz_attempts
// reports: submitted (handed in, waiting for grading) and notstarted (an
// attempt Moodle created in advance). A submitted attempt is an attempt
// made; a pre-created one is no attempt yet.
func TestQuizAttemptStatesOf5x(t *testing.T) {
	t.Parallel()
	if q := quizDue(t, testmoodle.Line53, "submitted"); q["status"] != "attempted" || q["needsAction"] != false || q["attempts"] != float64(1) {
		t.Errorf("a submitted attempt: %v", q)
	}
	if q := quizDue(t, testmoodle.Line53, "notstarted"); q["status"] != "not_attempted" || q["needsAction"] != true || q["attempts"] != float64(0) {
		t.Errorf("a pre-created attempt: %v", q)
	}
	if q := quizDue(t, testmoodle.Line53, "notstarted", "inprogress"); q["status"] != "in_progress" || q["attempts"] != float64(1) {
		t.Errorf("a pre-created and a started attempt: %v", q)
	}
	// 4.5 reads them through the older function, as finished and in
	// progress (its fake answers so on any line that lacks the newer one).
	if q := quizDue(t, testmoodle.Line45, "finished"); q["status"] != "attempted" || q["attempts"] != float64(1) {
		t.Errorf("4.5 finished attempt: %v", q)
	}
}

// moodle_list_functions says whether moodlemcp supports the site's
// release, on each line the fake models.
func TestListFunctionsSaysWhetherTheReleaseIsSupported(t *testing.T) {
	t.Parallel()
	for line, want := range map[testmoodle.Line]string{
		testmoodle.Line45: "Moodle 4.5.17: supported (LTS 4.5)",
		testmoodle.Line53: "Moodle 5.3.2: supported (newest 5.x)",
		{Name: "6.0", Release: "6.0dev (Build: 20261210)"}: "Moodle 6.0dev: not supported (development version)",
	} {
		v := newEnvLine(t, line).ok(tools.ToolListFunctions, `{"filter":"site_info"}`)
		if v["support"] != want || v["release"] != line.Release {
			t.Errorf("%s: support %v, release %v", line.Release, v["support"], v["release"])
		}
	}
}
