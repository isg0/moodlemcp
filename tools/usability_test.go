// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The minute stamps of the answers are valid since values: seconds are
// optional.
func TestSinceTakesAMinuteStamp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolWhatsNew, `{"courseId":12,"since":"2026-12-10T08:00+01:00"}`)
	want := strconv.FormatInt(time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC).Unix(), 10)
	if p := e.f.Params[moodle.FnUpdatesSince]; p.Get("since") != want {
		t.Errorf("since sent: %v, want %s", p.Get("since"), want)
	}
}

// A course is named by its short name, without case; a name of several
// courses is refused listing their short names; a host's course limit
// applies before matching.
func TestCourseByShortName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDue, `{"course":"algo","days":30}`)
	if v["term"].(map[string]any)["name"] != "course" || len(items(v, "items")) == 0 {
		t.Fatalf("due of ALGO: %v", v)
	}
	for _, it := range items(v, "items") {
		if it["courseId"] != float64(testmoodle.CourseAlgo) {
			t.Errorf("item of another course: %v", it)
		}
	}
	if v := e.ok(tools.ToolCourseContents, `{"course":"DB"}`); v["courseId"] != float64(testmoodle.CourseDB) {
		t.Errorf("contents of DB: %v", v["courseId"])
	}
	e.fails(tools.ToolCourseContents, `{}`, "give courseId or course")
	e.fails(tools.ToolDue, `{"course":"ALGO","courseId":12}`, "not both")
	e.fails(tools.ToolQuizzes, `{"course":"Physics"}`, "no course of the user has this short name")
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses, map[string]any{"id": 40, "shortname": "Algo", "fullname": "Algorithms (repeat)",
			"startdate": testmoodle.Now - 10*86400, "enddate": testmoodle.Now + 60*86400})
	})
	e.fails(tools.ToolGroups, `{"course":"ALGO"}`, "several courses of the user have this short name: ALGO (id 12), Algo (id 40); give courseId")
	e.pol.Courses = []int64{40}
	if v := e.ok(tools.ToolAssignments, `{"course":"ALGO"}`); v["term"].(map[string]any)["name"] != "course" {
		t.Errorf("limited to the allowed course: %v", v)
	}
	e.pol.Courses = []int64{testmoodle.CourseDB}
	e.fails(tools.ToolAssignments, `{"course":"ALGO"}`, "no course of the user has this short name")
}

// Items of the detail tools name their course by short name next to its
// id.
func TestItemsNameTheirCourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	short := map[float64]string{float64(testmoodle.CourseAlgo): "ALGO", float64(testmoodle.CourseDB): "DB"}
	for name, key := range map[string]string{tools.ToolCalendar: "events", tools.ToolQuizzes: "quizzes",
		tools.ToolAssignments: "assignments", tools.ToolGroups: "groups", tools.ToolRecordings: "rooms"} {
		its := items(e.ok(name, `{}`), key)
		if len(its) == 0 {
			t.Errorf("%s: no %s to check", name, key)
		}
		for _, it := range its {
			if want, ok := short[it["courseId"].(float64)]; ok && it["course"] != want {
				t.Errorf("%s: %v", name, it)
			}
		}
	}
}

// moodle_my_groups takes a term: its cap note says to give a course or narrower dates.
func TestGroupsCapNoteNamesTheWayOut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 60 {
			e.f.Courses = append(e.f.Courses, map[string]any{"id": 1000 + i, "shortname": "C" + strconv.Itoa(i), "fullname": "Course",
				"startdate": testmoodle.Now - 10*86400, "enddate": testmoodle.Now + 60*86400})
		}
	})
	note, _ := e.ok(tools.ToolGroups, `{}`)["note"].(string)
	if !strings.Contains(note, "give a courseId") || !strings.Contains(note, "termFrom") {
		t.Errorf("note %q", note)
	}
}

// With a roles filter a large course is read in pages (up to 5000) and
// filtered; without one the note says what was read and how to filter.
func TestParticipantsPagesWithRoles(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		var many []map[string]any
		for i := range 2499 {
			many = append(many, member("Student "+strconv.Itoa(i), "student"))
		}
		e.f.Participants[testmoodle.CourseAlgo] = append(many, member("Late Tutor", "teacher"))
	})
	v := e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`)
	if ps := items(v, "participants"); len(ps) != 1 || ps[0]["fullName"] != "Late Tutor" || v["truncated"] != nil {
		t.Errorf("filtered: %v", v)
	}
	v = e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if note, _ := v["note"].(string); v["truncated"] != true || !strings.Contains(note, "Give roles") {
		t.Errorf("unfiltered: %v %v", v["truncated"], v["note"])
	}
	e.f.Lock(func() {
		for i := range 2600 {
			e.f.Participants[testmoodle.CourseAlgo] = append(e.f.Participants[testmoodle.CourseAlgo], member("More "+strconv.Itoa(i), "student"))
		}
	})
	v = e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`)
	if note, _ := v["note"].(string); v["truncated"] != true || !strings.Contains(note, "5000") || len(items(v, "participants")) != 1 {
		t.Errorf("over 5000: %v %v", v["truncated"], v["note"])
	}
}

// moodle_assignment_submissions says which of the two assignment
// arguments is wrong: none given, or both.
func TestSubmissionsAssignmentArgs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	e.fails(tools.ToolSubmissions, `{"courseId":14}`, "give assignmentId or assignment (a part of its name)")
	a := e.call(tools.ToolSubmissions, `{"courseId":14}`, tools.Confirm{})
	if strings.Contains(a.Err, "not both") {
		t.Errorf("none given: %q", a.Err)
	}
	e.fails(tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"assignment":"x"}`, "give assignmentId or assignment, not both")
}
