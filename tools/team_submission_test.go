// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// With group submission on, Moodle answers both records: an empty
// individual one (created when grading, status draft or new) and the
// group's, which holds the files. The group's record decides, in every
// tool alike.
func TestTeamSubmissionWins(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Status[61] = map[string]any{"lastattempt": map[string]any{
			"submission":     map[string]any{"status": "new", "timemodified": testmoodle.Now - 3600},
			"teamsubmission": map[string]any{"status": "submitted", "timemodified": testmoodle.LastWeek},
			"gradingstatus":  "notgraded", "locked": false, "canedit": false, "cansubmit": false}, "warnings": []any{}}
		e.f.Status[62] = map[string]any{"lastattempt": map[string]any{
			"submission":     map[string]any{"status": "draft", "timemodified": testmoodle.Now - 3600},
			"teamsubmission": map[string]any{"status": "submitted", "timemodified": testmoodle.LastWeek},
			"gradingstatus":  "graded", "locked": false, "canedit": false},
			"feedback": map[string]any{"gradefordisplay": "8,00&nbsp;/&nbsp;10,00", "gradeddate": testmoodle.Now - 86400}, "warnings": []any{}}
	})
	v := e.ok(tools.ToolAssignments, `{"courseId":12,"detail":"full"}`)
	for _, a := range items(v, "assignments") {
		st := obj(a["status"])
		if st["submission"] != "submitted" {
			t.Errorf("%v: submission %v, want the group's submitted", a["name"], st["submission"])
		}
		if st["modified"] != "2026-12-04T14:40Z" {
			t.Errorf("%v: modified %v, want the group's time", a["name"], st["modified"])
		}
	}
	d := e.ok(tools.ToolDue, `{"days":30,"detail":"full"}`)
	got := map[string]map[string]any{}
	for _, it := range items(d, "items") {
		got[it["name"].(string)] = it
	}
	if s := got["Sheet 1"]; s == nil || s["status"] != "submitted" || s["needsAction"] == true {
		t.Errorf("due Sheet 1: %v", s)
	}
	if s := got["Sheet 2"]; s == nil || s["status"] != "graded" || s["needsAction"] == true {
		t.Errorf("due Sheet 2: %v", s)
	}
}
