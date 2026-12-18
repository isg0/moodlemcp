// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A quiz open now that closes after the window is counted in openLater
// only, in moodle_due as in moodle_overview: both say the same about
// what needs action in the window.
func TestDueAndOverviewCountOpenQuizzesAlike(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseAlgo] = nil
		e.f.Assignments[testmoodle.CourseDB] = nil
		e.f.ActionEvents = nil
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = []map[string]any{
			{"id": 73, "coursemodule": 573, "course": testmoodle.CourseAlgo, "name": "Long quiz",
				"timeopen": testmoodle.LastWeek, "timeclose": testmoodle.Now + 40*86400, "grade": 5}}
	})
	d := obj(e.ok(tools.ToolDue, `{}`)["counts"])
	o := obj(e.ok(tools.ToolOverview, `{}`)["counts"])
	if d["total"] != float64(0) || d["needsAction"] != float64(0) || d["openLater"] != float64(1) {
		t.Errorf("due counts %v", d)
	}
	if o["due"] != d["total"] || o["needsAction"] != d["needsAction"] || o["openLater"] != d["openLater"] {
		t.Errorf("overview %v, due %v", o, d)
	}
}
