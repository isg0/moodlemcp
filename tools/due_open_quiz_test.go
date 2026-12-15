// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A quiz open now counts as due even when it closes after the window or
// has no close date, as long as the user still has to take it.
func TestDueListsQuizzesOpenNow(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const day = 86400
	e.f.Lock(func() {
		q := e.f.ByCourses["mod_quiz_get_quizzes_by_courses"]
		q = append(q,
			map[string]any{"id": 73, "coursemodule": 573, "course": testmoodle.CourseAlgo, "name": "Long quiz",
				"timeopen": testmoodle.LastWeek, "timeclose": testmoodle.Now + 40*day, "grade": 5},
			map[string]any{"id": 74, "coursemodule": 574, "course": testmoodle.CourseAlgo, "name": "Open-ended quiz",
				"timeopen": testmoodle.LastWeek - 30*day, "grade": 5},
			map[string]any{"id": 75, "coursemodule": 575, "course": testmoodle.CourseAlgo, "name": "Done quiz",
				"timeopen": testmoodle.LastWeek, "timeclose": testmoodle.Now + 40*day, "grade": 5},
			map[string]any{"id": 76, "coursemodule": 576, "course": testmoodle.CourseAlgo, "name": "Closed quiz",
				"timeopen": testmoodle.LastWeek - 30*day, "timeclose": testmoodle.LastWeek - 20*day, "grade": 5},
		)
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = q
		e.f.QuizAttempts[75] = []map[string]any{{"state": "finished", "timestart": testmoodle.LastWeek, "timefinish": testmoodle.LastWeek + 60}}
	})
	v := e.ok(tools.ToolDue, `{"detail":"full"}`)
	got := map[string]map[string]any{}
	for _, it := range items(v, "items") {
		if it["kind"] == "quiz" {
			got[it["name"].(string)] = it
		}
	}
	if q := got["Long quiz"]; q == nil || q["status"] != "not_attempted" || q["needsAction"] != true || q["due"] == nil {
		t.Errorf("open quiz closing after the window: %v", q)
	}
	if q := got["Open-ended quiz"]; q == nil || q["status"] != "not_attempted" || q["due"] != nil || q["opens"] == nil {
		t.Errorf("open quiz without a close date: %v", q)
	}
	// Only the two open quizzes whose deadline is not in the window say so.
	for n, q := range got {
		if want := n == "Long quiz" || n == "Open-ended quiz"; (q["afterWindow"] == true) != want {
			t.Errorf("%s: afterWindow %v", n, q["afterWindow"])
		}
	}
	ov := e.ok(tools.ToolOverview, `{}`)
	marked := 0
	for _, it := range items(ov, "next") {
		if it["afterWindow"] == true {
			marked++
		}
	}
	if marked != 2 {
		t.Errorf("overview marks %d open quizzes past the window: %v", marked, ov["next"])
	}
	for _, n := range []string{"Done quiz", "Closed quiz", "Practice quiz"} {
		if got[n] != nil {
			t.Errorf("%s listed: %v", n, got[n])
		}
	}
	e.conforms(tools.ToolDue, `{}`)
	e.conforms(tools.ToolOverview, `{}`)
}
