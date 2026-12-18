// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// What Moodle reports as changed is not always news: a new grade comes
// as two areas (gradeitems and grades) and counts once; an empty
// submission record Moodle created on grading an old sheet is no
// submission of the user; an area without a label of its own
// (introattachmentfiles) reads as files; a label named only by dashes
// reads as text on the course page.
func TestWhatsNewCountsWhatTheUserSees(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := testmoodle.Now - 3600
	e.f.Lock(func() {
		e.f.Updates[testmoodle.CourseAlgo] = []map[string]any{
			{"contextlevel": "module", "id": 504, "updates": []map[string]any{
				{"name": "gradeitems", "timeupdated": at, "itemids": []int64{1}}, {"name": "grades", "timeupdated": at, "itemids": []int64{7}}}},
			{"contextlevel": "module", "id": 520, "updates": []map[string]any{{"name": "submissions", "timeupdated": at, "itemids": []int64{3}}}},
			{"contextlevel": "module", "id": 521, "updates": []map[string]any{{"name": "submissions", "timeupdated": at, "itemids": []int64{4}}}},
			{"contextlevel": "module", "id": 522, "updates": []map[string]any{{"name": "configuration", "timeupdated": at}}},
			{"contextlevel": "module", "id": 523, "updates": []map[string]any{{"name": "introattachmentfiles", "timeupdated": at, "itemids": []int64{5}}}},
		}
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo], map[string]any{
			"id": 9, "name": "Older", "section": 9, "modules": []map[string]any{
				{"id": 520, "name": "Old sheet", "instance": 66, "modname": "assign"},
				{"id": 521, "name": "Handed-in sheet", "instance": 67, "modname": "assign"},
				{"id": 522, "name": "        ---", "instance": 81, "modname": "label"},
				{"id": 523, "name": "Project", "instance": 68, "modname": "assign"},
			}})
		e.f.Status[66] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new", "timemodified": at},
			"gradingstatus": "graded"}, "warnings": []any{}}
		e.f.Status[67] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted", "timemodified": at},
			"gradingstatus": "notgraded"}, "warnings": []any{}}
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
	counts := obj(v["counts"])
	if counts["grades"] != float64(1) {
		t.Errorf("one new grade counted %v times", counts["grades"])
	}
	got := map[string][]any{}
	for _, a := range items(v, "activities") {
		got[a["name"].(string)] = list(a["changes"])
	}
	if ch, ok := got["Old sheet"]; ok {
		t.Errorf("an empty submission record is listed: %v", ch)
	}
	if ch := got["Handed-in sheet"]; !slices.Equal(ch, []any{"your submission"}) {
		t.Errorf("handed-in sheet: %v", ch)
	}
	if ch := got["Project"]; !slices.Equal(ch, []any{"files"}) {
		t.Errorf("introattachmentfiles: %v", ch)
	}
	if _, ok := got["text on the course page"]; !ok {
		t.Errorf("label: %v", got)
	}
	if counts["activities"] != float64(4) || counts["submissions"] != float64(1) || counts["files"] != float64(1) || counts["other"] != nil {
		t.Errorf("counts %v", counts)
	}
	e.conforms(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
}

// A submission status Moodle does not give leaves the change as a
// submission record: it may or may not be the user's.
func TestWhatsNewUnreadStatusIsARecord(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	at := testmoodle.Now - 3600
	e.f.Lock(func() {
		e.f.Updates[testmoodle.CourseAlgo] = []map[string]any{
			{"contextlevel": "module", "id": 521, "updates": []map[string]any{{"name": "submissions", "timeupdated": at, "itemids": []int64{4}}}},
		}
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo], map[string]any{
			"id": 9, "name": "Older", "section": 9, "modules": []map[string]any{
				{"id": 521, "name": "Locked sheet", "instance": 67, "modname": "assign"},
			}})
		e.f.Status[67] = map[string]any{"exception": "required_capability_exception", "errorcode": "nopermissions"}
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
	for _, a := range items(v, "activities") {
		if a["name"] == "Locked sheet" {
			if ch := list(a["changes"]); !slices.Equal(ch, []any{"submission record"}) {
				t.Errorf("changes %v", ch)
			}
			return
		}
	}
	t.Errorf("sheet missing: %v", v["activities"])
}
