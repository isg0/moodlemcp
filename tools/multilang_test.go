// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A name in several languages reaches the answer in the user's language
// (the site info says en), not glued, in a batch and on its own.
func TestNamesInTheUsersLanguage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		for _, c := range e.f.Courses {
			if c["id"] == testmoodle.CourseAlgo {
				c["fullname"] = `<span lang="de" class="multilang">Algorithmen</span><span lang="en" class="multilang">Algorithms</span>`
			}
		}
		e.f.Contents[testmoodle.CourseAlgo][1]["name"] = `{mlang de}Woche 2{mlang}{mlang en}Week 2{mlang}`
	})
	s := string(e.call(tools.ToolMyCourses, `{}`, tools.Confirm{}).Value)
	if !strings.Contains(s, `"Algorithms"`) || strings.Contains(s, "Algorithmen") || strings.Contains(s, "multilang") {
		t.Errorf("courses: %s", s)
	}
	s = string(e.call(tools.ToolCourseContents, `{"courseId":12}`, tools.Confirm{}).Value)
	if !strings.Contains(s, `"Week 2"`) || strings.Contains(s, "Woche") || strings.Contains(s, "mlang") {
		t.Errorf("contents: %s", s)
	}
}
