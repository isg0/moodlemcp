// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// core_group_get_activity_allowed_groups lists the groups the user may
// see in an activity (by course module id), with ids, for a group filter
// that passes a group id to Moodle.
func TestActivityGroups(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedTeacher()
	ws := open(t, f)
	if !moodle.IsReadOnly(moodle.FnActivityGroups) {
		t.Error("the activity groups are not on the read-only allowlist")
	}
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.ActivityGroupsReq(801), moodle.ActivityGroupsReq(999999)})
	if err != nil {
		t.Fatal(err)
	}
	gs, err := moodle.ActivityGroups(res[0])
	if err != nil || len(gs) != 2 || gs[0].ID != 1 || gs[0].Name != "Tutorial A" || gs[1].ID != 2 || gs[1].Name != "Tutorial B" {
		t.Errorf("groups: %+v %v", gs, err)
	}
	if _, err := moodle.ActivityGroups(res[1]); !moodle.Refused(err) {
		t.Errorf("unknown module: %v", err)
	}
	if p := f.Params[moodle.FnActivityGroups]; p.Get("cmid") == "" || p.Has("userid") {
		t.Errorf("parameters sent: %v", p)
	}
}

// The participants of an assignment: Moodle names the group only for a
// team submission assignment; a group id filters in any assignment, and
// skip and limit page the list.
func TestFakeAssignParticipants(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedTeacher()
	f.Lock(func() {
		f.Assignments[testmoodle.CourseTeach] = append(f.Assignments[testmoodle.CourseTeach],
			map[string]any{"id": 84, "cmid": 804, "course": testmoodle.CourseTeach, "name": "Exercise 7", "teamsubmission": 0})
		f.AssignParticipants[84] = []map[string]any{
			{"id": 301, "fullname": "Ed Ell", "submitted": true, "submissionstatus": "submitted", "groupid": 1},
			{"id": 302, "fullname": "Flo Fox", "submitted": false, "submissionstatus": "new", "groupid": 2},
			{"id": 303, "fullname": "Gus Gray", "submitted": false, "submissionstatus": "new", "groupid": 2},
		}
	})
	ws := open(t, f)
	page := moodle.ListParticipantsReq(84, 2)
	page.Params.Set("skip", "1")
	page.Params.Set("limit", "1")
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.ListParticipantsReq(84, 0), moodle.ListParticipantsReq(84, 2), page,
		moodle.ListParticipantsReq(81, 1)})
	if err != nil {
		t.Fatal(err)
	}
	all, err := moodle.AssignParticipants(res[0])
	if err != nil || len(all) != 3 || all[0].GroupName != "" {
		t.Errorf("ordinary assignment: %+v %v", all, err)
	}
	inB, err := moodle.AssignParticipants(res[1])
	if err != nil || len(inB) != 2 || inB[0].FullName != "Flo Fox" {
		t.Errorf("group 2: %+v %v", inB, err)
	}
	second, err := moodle.AssignParticipants(res[2])
	if err != nil || len(second) != 1 || second[0].FullName != "Gus Gray" {
		t.Errorf("page: %+v %v", second, err)
	}
	team, err := moodle.AssignParticipants(res[3])
	if err != nil || len(team) != 2 || team[0].GroupName != "Tutorial A" {
		t.Errorf("team assignment: %+v %v", team, err)
	}
}

// The course participants page with limitfrom and limitnumber.
func TestParticipantsPage(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() {
		f.Participants[testmoodle.CourseAlgo] = []map[string]any{{"fullname": "A"}, {"fullname": "B"}, {"fullname": "C"}}
	})
	ws := open(t, f)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.ParticipantsPageReq(testmoodle.CourseAlgo, 1, 1),
		moodle.ParticipantsPageReq(testmoodle.CourseAlgo, 2, 5)})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"B", "C"} {
		ps, err := moodle.Participants(res[i])
		if err != nil || len(ps) != 1 || ps[0].FullName != want {
			t.Errorf("page %d: %+v %v", i, ps, err)
		}
	}
}
