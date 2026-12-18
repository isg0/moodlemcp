// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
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
