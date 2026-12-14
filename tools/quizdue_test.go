// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// On Moodle 5.x a quiz may have a due date before it closes: moodle_due
// lists it by the due date (in the window even when it closes later),
// and 4.5, which has none, keeps the close time.
func TestDueReadsTheQuizDueDate(t *testing.T) {
	t.Parallel()
	const day = 86400
	at := func(sec int64) string { return time.Unix(sec, 0).UTC().Format("2006-01-02T15:04Z") }
	quizzes := []map[string]any{
		{"id": 73, "coursemodule": 701, "course": testmoodle.CourseAlgo, "name": "Open quiz", "timeopen": testmoodle.Now - day,
			"timeclose": testmoodle.Now + 30*day, "duedate": testmoodle.Now + 2*day, "attempts": 1, "grade": 10},
		{"id": 74, "coursemodule": 702, "course": testmoodle.CourseAlgo, "name": "Later quiz", "timeopen": testmoodle.Now + day,
			"timeclose": testmoodle.Now + 40*day, "duedate": testmoodle.Now + 3*day, "attempts": 1, "grade": 10},
		{"id": 75, "coursemodule": 703, "course": testmoodle.CourseAlgo, "name": "Late quiz", "timeopen": testmoodle.Now - 9*day,
			"timeclose": testmoodle.Now + 10*day, "duedate": testmoodle.Now - day, "attempts": 1, "grade": 10},
	}
	for _, c := range []struct {
		line testmoodle.Line
		want map[string]string // quiz name -> due ("" absent)
	}{
		{testmoodle.Line53, map[string]string{"Open quiz": at(testmoodle.Now + 2*day), "Later quiz": at(testmoodle.Now + 3*day),
			"Late quiz": at(testmoodle.Now - day)}},
		{testmoodle.Line45, map[string]string{"Open quiz": at(testmoodle.Now + 30*day), "Later quiz": ""}},
	} {
		t.Run(c.line.Name, func(t *testing.T) {
			t.Parallel()
			e := newEnvLine(t, c.line)
			e.f.Lock(func() { e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = quizzes })
			v := e.ok(tools.ToolDue, `{"detail":"full"}`)
			got := map[string]string{}
			for _, it := range list(v["items"]) {
				m := obj(it)
				if m["kind"] == "quiz" {
					due, _ := m["due"].(string)
					got[m["name"].(string)] = due
				}
				// Past its due date, still open: late, and still to do.
				if m["name"] == "Late quiz" && c.line.Name == testmoodle.Line53.Name && (m["overdue"] != true || m["needsAction"] != true) {
					t.Errorf("late quiz: %v", m)
				}
			}
			for name, due := range c.want {
				if d, ok := got[name]; due == "" && ok || due != "" && d != due {
					t.Errorf("%s: due %q (listed %v), want %q", name, d, ok, due)
				}
			}
		})
	}
}
