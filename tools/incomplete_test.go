// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A room whose recordings could not be read: the room keeps its error and
// the answer says it is incomplete.
func TestRecordingsReadFailureMarksTheAnswer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Outage = &testmoodle.Outage{Status: 200, Body: "<!DOCTYPE html><html><body>Login</body></html>",
			Functions: []string{moodle.FnBBBRecordings}}
	})
	v := e.ok(tools.ToolRecordings, `{}`)
	incomplete(t, tools.ToolRecordings, v, "Lecture room")
	rooms, _ := v["rooms"].([]any)
	if len(rooms) != 1 || rooms[0].(map[string]any)["error"] == nil {
		t.Errorf("the room lost its error: %v", rooms)
	}
}

// An assignment whose grading summary Moodle refused: the queue keeps the
// item's error and says it is incomplete.
func TestGradingQueueReadFailureMarksTheAnswer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.Status[82] = refusal()
	})
	v := e.ok(tools.ToolGradingQ, `{"courseId":14}`)
	incomplete(t, tools.ToolGradingQ, v, "Exercise 6")
}

// A role Moodle refuses (as it does for a hidden course) is unknown, not a
// failed read: the course list stays complete.
func TestMyCoursesRefusedRoleIsNoFailure(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Missing[moodle.FnCourseProfiles] = true })
	v := e.ok(tools.ToolMyCourses, `{}`)
	if v["incomplete"] != nil || v["errors"] != nil {
		t.Errorf("a refused role read marks the answer: %v", v)
	}
}
