// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// seedOrdinaryGroups gives the ordinary (no team submission) assignment
// 82 participants in two groups and the activity its groups: Moodle
// sends no group name for them, only the groupid filter tells them apart.
func seedOrdinaryGroups(f *testmoodle.Fake) {
	f.SeedTeacher()
	f.Lock(func() {
		f.ActivityGroups[802] = []map[string]any{{"id": 1, "name": "Tutorial A"}, {"id": 2, "name": "Tutorial B"}, {"id": 3, "name": "Lab"}}
		f.AssignParticipants[82] = []map[string]any{
			{"id": 301, "fullname": "Eve East", "submitted": true, "requiregrading": true, "submissionstatus": "submitted", "groupid": 1},
			{"id": 302, "fullname": "Fay Fox", "submitted": false, "submissionstatus": "new", "groupid": 2},
			{"id": 303, "fullname": "Gil Gray", "submitted": true, "requiregrading": true, "submissionstatus": "submitted", "groupid": 2},
		}
	})
}

// A group by name is resolved to its id in the activity and Moodle
// filters by it, also for an ordinary assignment without group names.
func TestGroupNameResolvesToID(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedOrdinaryGroups(e.f)
	v := e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":82,"group":"tutorial b"}`)
	if ps := items(v, "people"); len(ps) != 2 || obj(v["counts"])["needsGrading"] != float64(1) {
		t.Errorf("ordinary assignment by group name: %v", v)
	}
	if p := e.f.Params[moodle.FnListParticipants]; p.Get("groupid") != "2" {
		t.Errorf("groupid not sent: %v", p)
	}
	if p := e.f.Params[moodle.FnActivityGroups]; p.Get("cmid") != "802" || p.Has("userid") {
		t.Errorf("activity groups asked with %v", p)
	}
	v = e.ok(tools.ToolGradingQ, `{"courseId":14,"group":"Tutorial B","detail":"full"}`)
	var a82 map[string]any
	for _, a := range items(items(v, "courses")[0], "assignments") {
		if a["id"] == float64(82) {
			a82 = a
		}
	}
	if a82 == nil || a82["participants"] != float64(2) || a82["needsGrading"] != float64(1) {
		t.Errorf("queue of an ordinary assignment by group name: %v", v)
	}
}

// An assignment whose participants Moodle refuses carries the refusal
// once, in the item, not again in errors.
func TestQueueRefusalListedOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedOrdinaryGroups(e.f)
	e.f.Lock(func() { e.f.ActivityGroups[803] = []map[string]any{{"id": 2, "name": "Tutorial B"}} })
	v := e.ok(tools.ToolGradingQ, `{"courseId":14,"group":"Tutorial B","detail":"full"}`)
	refused := 0
	for _, a := range items(items(v, "courses")[0], "assignments") {
		if strings.Contains(fmtAny(a["error"]), "Moodle refused") {
			refused++
		}
	}
	if refused != 1 || strings.Contains(strings.Join(strs(v["errors"]), "|"), "Moodle refused") {
		t.Errorf("refusal: %v", v)
	}
}

// A name that matches no group or several is refused with a fixed text
// that lists no group.
func TestGroupNameNoneOrSeveral(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedOrdinaryGroups(e.f)
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":82,"group":"Tutorial"}`, "several groups of this activity match")
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":82,"group":"Seminar"}`, "no group of this activity has this name")
	e.fails(tools.ToolGradingQ, `{"courseId":14,"group":"Seminar"}`, "no group of this activity has this name")
	// A whole word wins over a part: "Lab" is one group, not "Lab" in others.
	if v := e.ok(tools.ToolSubmissions, `{"courseId":14,"assignmentId":82,"group":"lab","only":"all"}`); len(items(v, "people")) != 0 {
		t.Errorf("lab: %v", v)
	}
	a := e.call(tools.ToolSubmissions, `{"courseId":14,"assignmentId":82,"group":"Tutorial"}`, tools.Confirm{})
	if strings.Contains(a.Err, "Tutorial A") || strings.Contains(a.Err, "Tutorial B") {
		t.Errorf("the refusal lists groups: %q", a.Err)
	}
}

// Moodle's capability filter decides the grading queue: an assignment
// Moodle lists as gradable is counted even where the role reads student
// (a role above the course is not seen).
func TestGradingQueueFollowsMoodlesFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.f.Lock(func() {
		e.f.Gradable[testmoodle.CourseDB] = true
		e.f.Status[63] = map[string]any{"lastattempt": map[string]any{"gradingstatus": "notgraded"}, "warnings": []any{},
			"gradingsummary": map[string]any{"participantcount": 3, "submissiondraftscount": 0, "submissionssubmittedcount": 1,
				"submissionsneedgradingcount": 1, "submissionsenabled": true, "warnofungroupedusers": false}}
	})
	v := e.ok(tools.ToolGradingQ, `{}`)
	found := false
	for _, c := range items(v, "courses") {
		found = found || c["courseId"] == float64(testmoodle.CourseDB)
	}
	if !found || v["skipped"] != float64(1) {
		t.Errorf("queue: %v", v)
	}
}

func fmtAny(v any) string { s, _ := v.(string); return s }
