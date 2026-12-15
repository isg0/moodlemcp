// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The overview counts per course what needs action, and its concise
// answer lists at most five next items.
func TestOverviewCountsAndNextItems(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for i := range 7 {
			id := int64(6000 + i)
			e.f.Assignments[testmoodle.CourseDB] = append(e.f.Assignments[testmoodle.CourseDB], map[string]any{"id": id, "cmid": id,
				"course": testmoodle.CourseDB, "name": "DB " + strconv.Itoa(i), "duedate": testmoodle.Now + int64(i+1)*3600, "grade": 1})
			e.f.Status[id] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"}}, "warnings": []any{}}
		}
	})
	v := e.ok(tools.ToolOverview, `{}`)
	if n := len(list(v["next"])); n != 5 {
		t.Errorf("%d next items, want 5", n)
	}
	db := 0
	for _, c := range items(v, "courses") {
		if c["id"] == float64(testmoodle.CourseDB) {
			db++
		}
		if c["id"] == float64(testmoodle.CourseDB) && c["needsAction"] != float64(7) {
			t.Errorf("DB needsAction %v, want 7", c["needsAction"])
		}
	}
	if db != 1 {
		t.Errorf("DB listed %d times", db)
	}
}

// A course without a graded item that adds points has no percent.
func TestGradeSummaryWithoutPointsHasNoPercent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 1, "itemname": "Pass/fail", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 62, "graderaw": 1.0},
		}
	})
	v := e.ok(tools.ToolGradeSum, `{"courseId":12}`)
	cs := items(v, "courses")
	if len(cs) != 1 || cs[0]["percent"] != nil {
		t.Errorf("courses %v", cs)
	}
}

// Admission progress over a term without courses answers empty.
func TestAdmissionWithoutCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolAdmission, `{"term":"future"}`)
	if len(list(v["courses"])) != 0 || v["errors"] != nil {
		t.Errorf("no courses: %v", v)
	}
}

// A semester filter whose courses all name their semester needs no
// course details, so a site without them gives no note.
func TestSemesterFilterWithoutCourseDetails(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = e.f.Courses[:2]
		e.f.Courses[0]["fullname"] = "Algorithms WiSe 2026/27"
		e.f.Courses[1]["fullname"] = "Databases WS26"
	})
	e.f.Offer(moodle.FnCoursesByField, false)
	v := e.ok(tools.ToolMyCourses, `{"semester":"WiSe 2026/27"}`)
	if v["note"] != nil || len(list(v["courses"])) != 2 {
		t.Errorf("note %v, %d courses", v["note"], len(list(v["courses"])))
	}
}

// A user without any course gets no hint about other terms.
func TestNoCoursesNoTermNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Courses = nil })
	if v := e.ok(tools.ToolOverview, `{}`); v["note"] != nil || obj(v["term"])["note"] != nil {
		t.Errorf("note %v %v", v["note"], obj(v["term"])["note"])
	}
}
