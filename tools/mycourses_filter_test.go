// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_my_courses takes the semester and teacher filters too, and with
// detail full names each course's teachers.
func TestMyCoursesFilters(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	semesterCourses(e)
	v := e.ok(tools.ToolMyCourses, `{"semester":"WS26"}`)
	if got, want := shortNames(v, "courses"), []string{"ALGO", "DB", "LOGIC"}; !slices.Equal(got, want) {
		t.Errorf("semester: %v, want %v", got, want)
	}
	if v["semester"] != "WiSe 2026/27" || v["semesterMatch"] != "name and dates" || v["note"] == nil {
		t.Errorf("semester view: %v %v %v", v["semester"], v["semesterMatch"], v["note"])
	}
	e.fails(tools.ToolMyCourses, `{"semester":"next one"}`, "semester: a label such as")

	e = newEnv(t)
	v = e.ok(tools.ToolMyCourses, `{"teacher":"Codd","detail":"full"}`)
	cs := items(v, "courses")
	if len(cs) != 1 || cs[0]["shortName"] != "DB" {
		t.Fatalf("teacher: %v", cs)
	}
	if got := list(cs[0]["teachers"]); len(got) != 2 || got[0] != "Edgar Codd" {
		t.Errorf("teachers %v", got)
	}
	// Full detail without a filter names the teachers of every course;
	// concise names none and reads no course details.
	v = e.ok(tools.ToolMyCourses, `{"detail":"full"}`)
	for _, c := range items(v, "courses") {
		if c["shortName"] == "ALGO" && list(c["teachers"])[0] != "Prof. Dr. Ada Müller" {
			t.Errorf("ALGO teachers %v", c["teachers"])
		}
	}
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v = e.ok(tools.ToolMyCourses, `{}`)
	if items(v, "courses")[0]["teachers"] != nil || e.f.Count(moodle.FnCoursesByField) != 0 {
		t.Error("concise read or named the teachers")
	}
}
