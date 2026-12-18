// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Moodle's negative assignment grade is a scale's id, never a maximum:
// the answer says scale. A quiz's attempts 0 means unlimited, which the
// answer says instead of "0 attempts allowed".
func TestScalesAndUnlimitedAttemptsReadPlainly(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseAlgo][1]["grade"] = -245
		q := e.f.ByCourses["mod_quiz_get_quizzes_by_courses"]
		q[0]["attempts"] = 0
		q[0]["timeopen"] = testmoodle.LastWeek
	})
	for _, a := range items(e.ok(tools.ToolAssignments, `{"courseId":12}`), "assignments") {
		switch a["name"] {
		case "Sheet 2":
			if a["maxGrade"] != nil || a["scale"] != true {
				t.Errorf("scale assignment: %v", a)
			}
		case "Sheet 1":
			if a["maxGrade"] != float64(10) || a["scale"] != nil {
				t.Errorf("points assignment: %v", a)
			}
		}
	}
	for _, q := range items(e.ok(tools.ToolQuizzes, `{"courseId":12}`), "quizzes") {
		if q["name"] == "Quiz 1" && (q["attemptsAllowed"] != nil || q["unlimitedAttempts"] != true) {
			t.Errorf("quiz with unlimited attempts: %v", q)
		}
		if q["name"] == "Practice quiz" && q["unlimitedAttempts"] != true {
			t.Errorf("practice quiz: %v", q)
		}
	}
	for _, it := range items(e.ok(tools.ToolDue, `{"days":30,"detail":"full"}`), "items") {
		if it["name"] == "Quiz 1" && (it["attemptsAllowed"] != nil || it["unlimitedAttempts"] != true) {
			t.Errorf("due quiz with unlimited attempts: %v", it)
		}
	}
	e.conforms(tools.ToolAssignments, `{"courseId":12}`)
	e.conforms(tools.ToolQuizzes, `{"courseId":12}`)
	e.conforms(tools.ToolDue, `{"days":30,"detail":"full"}`)
}
