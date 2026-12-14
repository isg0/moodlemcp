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

// moodle_my_groups takes no term: its cap note says to give a course.
func TestGroupsCapNoteNamesACourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 60 {
			e.f.Courses = append(e.f.Courses, map[string]any{"id": 1000 + i, "shortname": "C" + strconv.Itoa(i), "fullname": "Course",
				"startdate": testmoodle.Now - 10*86400, "enddate": testmoodle.Now + 60*86400})
		}
	})
	note, _ := e.ok(tools.ToolGroups, `{}`)["note"].(string)
	if !strings.Contains(note, "give a courseId or course") || strings.Contains(note, "term") {
		t.Errorf("note %q", note)
	}
}
