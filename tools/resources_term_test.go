// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_course_resources without a course takes the term like the other
// list tools, current by default: a finished course's links stay out
// unless the term or a courseId asks for it.
func TestCourseResourcesTakeTheTerm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses, map[string]any{"id": 30, "shortname": "PAST", "fullname": "Finished course",
			"startdate": testmoodle.Now - 400*86400, "enddate": testmoodle.Now - 200*86400})
		e.f.ByCourses["mod_url_get_urls_by_courses"] = append(e.f.ByCourses["mod_url_get_urls_by_courses"],
			map[string]any{"id": 52, "coursemodule": 520, "course": 30, "name": "Old link", "externalurl": "https://example.org/old"})
	})
	urls := func(args string) []string {
		var names []string
		for _, u := range items(e.ok(tools.ToolResources, args), "urls") {
			names = append(names, u["name"].(string))
		}
		return names
	}
	for _, tc := range []struct {
		args    string
		withOld bool
	}{
		{`{"kinds":["url"]}`, false},
		{`{"kinds":["url"],"term":"past"}`, true},
		{`{"kinds":["url"],"term":"all"}`, true},
		{`{"kinds":["url"],"courseId":30}`, true},
	} {
		got := urls(tc.args)
		if slices.Contains(got, "Old link") != tc.withOld {
			t.Errorf("%s: %v", tc.args, got)
		}
	}
	if term := obj(e.ok(tools.ToolResources, `{"kinds":["url"]}`)["term"]); term["name"] != "current" {
		t.Errorf("term %v", term)
	}
	e.conforms(tools.ToolResources, `{"kinds":["url"]}`)
}
