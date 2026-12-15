// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// semesterCourses are courses of two winter and one summer semester: two
// name theirs (one in its category only), one names none and starts in
// the winter semester, one names none and started a year earlier.
func semesterCourses(e *env) {
	unix := func(y int, m time.Month, d int) int64 { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() - 3600 }
	course := func(id int64, short, full string, cat int64, start int64) map[string]any {
		return map[string]any{"id": id, "shortname": short, "fullname": full, "category": cat, "startdate": start,
			"enddate": start + 180*86400, "hidden": false}
	}
	e.f.Lock(func() {
		e.f.Courses = []map[string]any{
			course(201, "ALGO", "Algorithmen (WiSe 2026/27)", 5, unix(2026, time.October, 12)),
			course(202, "DB", "Datenbanken", 7, unix(2026, time.April, 13)), // its category names the winter
			course(203, "LOGIC", "Logik", 5, unix(2026, time.October, 15)),
			course(204, "STATS", "Statistik SS26", 5, unix(2026, time.April, 13)),
			course(205, "OLDIE", "Programmieren", 5, unix(2025, time.October, 10)),
		}
		e.f.Filter.CategoryNames[7] = "Informatik WS 2026/27"
	})
}

func shortNames(v map[string]any, key string) []string {
	var out []string
	for _, c := range items(v, key) {
		out = append(out, c["shortName"].(string))
	}
	slices.Sort(out)
	return out
}

// A semester keeps the courses whose names (or category) name it, and of
// the courses that name none those that start in it; the answer says how
// it matched. The categories are read only for the courses without a
// semester in their names.
func TestSemesterFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	semesterCourses(e)
	v := e.ok(tools.ToolOverview, `{"semester":"Wintersemester 2026/27"}`)
	if got, want := shortNames(v, "courses"), []string{"ALGO", "DB", "LOGIC"}; !slices.Equal(got, want) {
		t.Errorf("courses %v, want %v", got, want)
	}
	term := obj(v["term"])
	if term["name"] != "semester" || term["semester"] != "WiSe 2026/27" || term["semesterMatch"] != "name and dates" {
		t.Errorf("term %v", term)
	}
	if !strings.Contains(term["note"].(string), "approximation") || term["excluded"] != 2.0 {
		t.Errorf("term %v", term)
	}
	var asked string
	e.f.Lock(func() { asked = e.f.Params[moodle.FnCoursesByField].Get("value") })
	if asked != "202,203,205" {
		t.Errorf("categories read for %q, want the courses without a semester in their names", asked)
	}
	// Only names: no date approximation, no note.
	v = e.ok(tools.ToolDue, `{"semester":"SS26","days":60}`)
	term = obj(v["term"])
	if term["semesterMatch"] != "name" || term["note"] != nil {
		t.Errorf("summer term %v", term)
	}
	// The label is checked; it never comes with a term.
	e.fails(tools.ToolOverview, `{"semester":"Herbst 2026"}`, "semester: a label such as")
	e.fails(tools.ToolOverview, `{"semester":"WS26","term":"all"}`, "not several")
	// A courseId bypasses the semester as it bypasses the term.
	if v := e.ok(tools.ToolWhatsNew, `{"courseId":205,"semester":"WS26"}`); obj(v["term"])["name"] != "course" {
		t.Errorf("courseId: %v", v["term"])
	}
}

// Without the course details function the semester falls back to the
// dates for the courses that name none, and says why.
func TestSemesterWithoutCategories(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	semesterCourses(e)
	e.f.Offer(moodle.FnCoursesByField, false)
	v := e.ok(tools.ToolOverview, `{"semester":"WS26"}`)
	// DB names its semester only in its category: unread, its start
	// (April) is outside the winter.
	if got, want := shortNames(v, "courses"), []string{"ALGO", "LOGIC"}; !slices.Equal(got, want) {
		t.Errorf("courses %v, want %v", got, want)
	}
	if note := obj(v["term"])["note"].(string); !strings.Contains(note, "categories could not be read") {
		t.Errorf("note %q", note)
	}
	e.fails(tools.ToolOverview, `{"teacher":"Müller"}`, "does not offer")
}

// The teacher filter keeps the courses one of whose contacts the name
// matches (umlauts written out or not); the answer names their teachers.
func TestTeacherFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolOverview, `{"teacher":"mueller"}`)
	if got := shortNames(v, "courses"); !slices.Equal(got, []string{"ALGO"}) {
		t.Errorf("courses %v", got)
	}
	teachers := items(obj(v["term"]), "teachers")
	if len(teachers) != 1 || teachers[0]["course"] != "ALGO" || list(teachers[0]["names"])[0] != "Prof. Dr. Ada Müller" {
		t.Errorf("teachers %v", teachers)
	}
	v = e.ok(tools.ToolDue, `{"teacher":"Hopper","days":60}`)
	if len(items(v, "items")) == 0 {
		t.Error("no items of the teacher's course")
	}
	for _, it := range items(v, "items") {
		if it["courseId"] != float64(testmoodle.CourseDB) {
			t.Errorf("item of another teacher's course: %v", it)
		}
	}
	// No match: an empty answer that says the filter left the courses
	// out, not that no course is current.
	v = e.ok(tools.ToolOverview, `{"teacher":"Turing"}`)
	if term := obj(v["term"]); len(items(v, "courses")) != 0 || term["excluded"] == nil ||
		!strings.HasPrefix(str(term["note"]), "No course has a teacher") {
		t.Errorf("no match: %v", term)
	}
}
