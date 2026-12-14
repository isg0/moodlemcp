// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// An abandoned attempt is made; an attempt in its grace period (state
// overdue) still needs handing in after the quiz closed.
func TestQuizAttemptStates(t *testing.T) {
	t.Parallel()
	const day = 86400
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = []map[string]any{
			{"id": 76, "coursemodule": 706, "course": testmoodle.CourseAlgo, "name": "Grace quiz", "timeopen": testmoodle.Now - 9*day,
				"timeclose": testmoodle.Now - 3600, "attempts": 1, "grade": 10},
			{"id": 77, "coursemodule": 707, "course": testmoodle.CourseAlgo, "name": "Abandoned quiz", "timeopen": testmoodle.Now - day,
				"timeclose": testmoodle.Now + 2*day, "attempts": 2, "grade": 10},
		}
		e.f.QuizAttempts[76] = []map[string]any{{"state": "overdue", "timestart": testmoodle.Now - 2*3600}}
		e.f.QuizAttempts[77] = []map[string]any{{"state": "abandoned", "timestart": testmoodle.Now - 3600}}
	})
	v := e.ok(tools.ToolDue, `{}`)
	got := map[string]map[string]any{}
	for _, it := range items(v, "items") {
		got[it["name"].(string)] = it
	}
	if g := got["Grace quiz"]; g == nil || g["status"] != "in_progress" || g["needsAction"] != true || g["overdue"] != true {
		t.Errorf("grace quiz: %v", g)
	}
	if a := got["Abandoned quiz"]; a == nil || a["status"] != "attempted" || a["needsAction"] != false {
		t.Errorf("abandoned quiz: %v", a)
	}
}
