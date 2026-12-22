// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A user enrolled nowhere gets an empty list without the note that every
// course has ended: no course was left out.
func TestMyCoursesEnrolledNowhereHasNoTermNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Courses = nil })
	v := e.ok(tools.ToolMyCourses, `{}`)
	if note, _ := v["note"].(string); len(list(v["courses"])) != 0 || strings.Contains(note, "No course of the user is current") {
		t.Errorf("courses %v, note %q", v["courses"], note)
	}
}

// Course 1 is the site's front page, a course Moodle answers the
// contents of: its id is taken, not refused as missing.
func TestCourseContentsTakesCourseOne(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolCourseContents, `{"courseId":1}`); v["courseId"] != 1.0 {
		t.Errorf("course 1: %v", v)
	}
}

// An assignment of grade 0 is not graded: it has no maximum, and no
// scale.
func TestAssignmentsGradeZeroIsNoScale(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Assignments[testmoodle.CourseAlgo][1]["grade"] = 0 })
	for _, a := range items(e.ok(tools.ToolAssignments, `{"courseId":12}`), "assignments") {
		if a["id"] == 62.0 {
			if _, ok := a["maxGrade"]; ok || a["scale"] != nil {
				t.Errorf("grade 0: %v", a)
			}
			return
		}
	}
	t.Error("assignment 62 missing")
}
