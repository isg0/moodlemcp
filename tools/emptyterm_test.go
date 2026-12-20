// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A term without courses answers empty lists (and the grading queue
// says why) without reading the activities.
func TestEmptyTermAnswersEmpty(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const old = `{"termFrom":"2015-01-01","termTo":"2015-03-01"}`
	if v := e.ok(tools.ToolAssignments, old); len(list(v["assignments"])) != 0 {
		t.Errorf("assignments %v", v["assignments"])
	}
	if v := e.ok(tools.ToolGradingQ, old); v["note"] != "no courses in this term" || len(list(v["courses"])) != 0 {
		t.Errorf("grading queue %v", v)
	}
}

// A course grade Moodle shows as "-" (nothing graded yet) is no grade
// in the overview.
func TestOverviewDashGradeIsNone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.CourseGrades = []map[string]any{{"courseid": testmoodle.CourseAlgo, "grade": "-", "rawgrade": nil}}
	})
	v := e.ok(tools.ToolOverview, `{}`)
	for _, c := range items(v, "courses") {
		if c["id"] == float64(testmoodle.CourseAlgo) {
			if g, ok := c["grade"]; ok {
				t.Errorf("grade %v", g)
			}
			return
		}
	}
	t.Errorf("course missing: %v", v["courses"])
}

// When every course of the user has ended, the course list says that no
// course is current and how to see older ones, instead of an empty list
// that reads like a user enrolled nowhere.
func TestMyCoursesNoCurrentCourseSaysWhy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for _, c := range e.f.Courses {
			c["startdate"], c["enddate"] = testmoodle.Now-400*86400, testmoodle.Now-200*86400
		}
	})
	v := e.ok(tools.ToolMyCourses, `{}`)
	note, _ := v["note"].(string)
	if len(list(v["courses"])) != 0 || !strings.HasPrefix(note, "No course of the user is current") {
		t.Errorf("courses %v, note %q", v["courses"], note)
	}
	// A filter of the user's own narrows on purpose: not this note.
	v = e.ok(tools.ToolMyCourses, `{"teacher":"Nobody Known"}`)
	if note, _ := v["note"].(string); strings.Contains(note, "No course of the user is current") {
		t.Errorf("the term note under a filter: %q", note)
	}
}
