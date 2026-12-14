// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A host with CourseFilter is asked once per course list, never per course
// or per item: the tools that re-check the courses of Moodle's answer ask
// the filter too.
func TestToolsAskTheCourseFilterNotEachCourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedTeacher()
	for _, c := range []struct{ tool, args string }{
		{tools.ToolAssignments, `{}`}, {tools.ToolCalendar, `{}`}, {tools.ToolQuizzes, `{}`},
		{tools.ToolRecordings, `{}`}, {tools.ToolResources, `{}`}, {tools.ToolForums, `{"courseId":12}`},
	} {
		h := &filterHost{hostPolicy: hostPolicy{courses: []int64{testmoodle.CourseAlgo, testmoodle.CourseDB, testmoodle.CourseTeach}}}
		a, err := e.reg.Call(t.Context(), e.sess, h, c.tool, []byte(c.args), tools.Confirm{})
		if err != nil || a.Err != "" {
			t.Fatalf("%s: %v %q", c.tool, err, a.Err)
		}
		if h.single.Load() != 0 {
			t.Errorf("%s: %d CourseAllowed calls (filter calls %d)", c.tool, h.single.Load(), h.filters.Load())
		}
	}
}
