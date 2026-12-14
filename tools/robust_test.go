// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// refusal is a Moodle error answer for one request of a batch.
func refusal() map[string]any {
	return map[string]any{"exception": "moodle_exception", "errorcode": "nopermission", "message": "No permission"}
}

// incomplete checks that an answer says it is incomplete and names want
// in its errors.
func incomplete(t *testing.T, what string, v map[string]any, want ...string) {
	t.Helper()
	if v["incomplete"] != true {
		t.Errorf("%s: not marked incomplete: %v", what, v)
	}
	errs := ""
	for _, e := range list(v["errors"]) {
		errs += e.(string) + "\n"
	}
	for _, w := range want {
		if !strings.Contains(errs, w) {
			t.Errorf("%s: errors %q lack %q", what, errs, w)
		}
	}
}

// A failed read is never "nothing there": the answer says what it could
// not read and that it is incomplete.
func TestDueReportsFailedReads(t *testing.T) {
	e := newEnv(t)
	v := e.ok(tools.ToolDue, `{"days":30}`)
	if v["incomplete"] != nil || v["errors"] != nil {
		t.Fatalf("a full read is marked incomplete: %v", v)
	}
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "assignments", e.ok(tools.ToolDue, `{"days":30}`), "assignments")
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = false; e.f.Missing[moodle.FnQuizzes] = true })
	incomplete(t, "quizzes", e.ok(tools.ToolDue, `{"days":30}`), "quizzes")
	e.f.Lock(func() { e.f.Missing[moodle.FnQuizzes] = false })
	e.f.Offer(moodle.FnActionEvents, false)
	incomplete(t, "timeline", e.ok(tools.ToolDue, `{"days":30}`), "timeline")
	e.f.Offer(moodle.FnActionEvents, true)

	// One status read fails: the sheet stays, unknown, and counts as open.
	e.f.Lock(func() { e.f.Status[61] = refusal() })
	v = e.ok(tools.ToolDue, `{"days":30,"only":"open"}`)
	incomplete(t, "status", v, "Sheet 1")
	var sheet map[string]any
	for _, it := range items(v, "items") {
		if it["name"] == "Sheet 1" {
			sheet = it
		}
	}
	if sheet == nil || sheet["status"] != "unknown" || sheet["needsAction"] != true {
		t.Errorf("an unknown status is hidden from only open: %v", v["items"])
	}
	// Without a quiz attempts function the quizzes are unknown and open.
	e.f.Lock(func() { delete(e.f.Status, 61) })
	e.f.Offer(moodle.FnQuizAttempts, false)
	e.f.Offer(moodle.FnQuizAttemptsOld, false)
	v = e.ok(tools.ToolDue, `{"days":30,"only":"open"}`)
	incomplete(t, "attempts", v, "quiz attempts")
	n := 0
	for _, it := range items(v, "items") {
		if it["kind"] == "quiz" && it["status"] == "unknown" && it["needsAction"] == true {
			n++
		}
	}
	if n != 1 {
		t.Errorf("unknown quizzes: %v", v["items"])
	}
}

func TestOverviewAndGradesReportFailedReads(t *testing.T) {
	e := newEnv(t)
	e.f.Lock(func() { e.f.Missing[moodle.FnCourseGrades] = true })
	incomplete(t, "overview grades", e.ok(tools.ToolOverview, `{}`), "course grades")
	e.f.Lock(func() { e.f.Missing[moodle.FnCourseGrades] = false; e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "overview assignments", e.ok(tools.ToolOverview, `{}`), "assignments")
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = false })

	// The DB course refuses its grades.
	incomplete(t, "grade summary", e.ok(tools.ToolGradeSum, `{}`), "DB")
	incomplete(t, "admission", e.ok(tools.ToolAdmission, `{}`), "DB")
	// The assignments read of the admission fails.
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = true })
	incomplete(t, "admission assignments", e.ok(tools.ToolAdmission, `{"courseId":12}`), "assignments")
}

func TestWhatsNewReportsFailedReads(t *testing.T) {
	e := newEnv(t)
	// The contents read fails: the changes stay, named by their cmid.
	e.f.Lock(func() { e.f.Missing[moodle.FnContents] = true })
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12}`)
	incomplete(t, "contents", v, "ALGO")
	acts := items(v, "activities")
	names := map[string]bool{}
	for _, a := range acts {
		names[a["name"].(string)] = true
	}
	if len(acts) != 4 || !names["activity 504 changed"] {
		t.Errorf("changed activities without names: %v", acts)
	}
	// The discussions read fails.
	e.f.Lock(func() { e.f.Missing[moodle.FnContents] = false; e.f.Missing[moodle.FnDiscussions] = true })
	incomplete(t, "discussions", e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`), "Announcements")
}
