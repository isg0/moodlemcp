// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_quizzes shows a quiz's due date where Moodle 5.x has one, in the
// user's zone; 4.5 has none, and a quiz without one shows none.
func TestQuizzesShowTheDueDate(t *testing.T) {
	t.Parallel()
	const day = 86400
	due := int64(testmoodle.Now + 2*day)
	quizzes := []map[string]any{
		{"id": 73, "coursemodule": 701, "course": testmoodle.CourseAlgo, "name": "Due quiz", "timeopen": testmoodle.Now - day,
			"timeclose": testmoodle.Now + 30*day, "duedate": due, "attempts": 1, "grade": 10},
		{"id": 74, "coursemodule": 702, "course": testmoodle.CourseAlgo, "name": "Plain quiz", "timeclose": testmoodle.Now + 30*day,
			"duedate": 0, "attempts": 1, "grade": 10},
	}
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	for _, c := range []struct {
		line testmoodle.Line
		want string
	}{
		{testmoodle.Line53, time.Unix(due, 0).In(tokyo).Format("2006-01-02T15:04Z07:00")},
		{testmoodle.Line45, ""},
	} {
		t.Run(c.line.Name, func(t *testing.T) {
			t.Parallel()
			e := newEnvLine(t, c.line)
			withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
			e.f.Lock(func() { e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = quizzes })
			for _, q := range items(e.ok(tools.ToolQuizzes, `{"courseId":12}`), "quizzes") {
				got, _ := q["due"].(string)
				if want := map[string]string{"Due quiz": c.want}[q["name"].(string)]; got != want {
					t.Errorf("%v: due %q, want %q", q["name"], got, want)
				}
			}
		})
	}
}
