// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_my_courses and moodle_my_groups take the term like the other
// tools, current by default, so a student with many finished courses
// gets this semester's; concise my_courses leaves out the summaries.
func TestMyCoursesAndGroupsTakeTheTerm(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses, map[string]any{"id": 30, "shortname": "PAST", "fullname": "Finished course",
			"summary": "<p>A long summary</p>", "startdate": testmoodle.Now - 400*86400, "enddate": testmoodle.Now - 200*86400})
		e.f.Groups[30] = []map[string]any{{"id": 9, "name": "Old tutorial", "description": "", "idnumber": ""}}
	})
	v := e.ok(tools.ToolMyCourses, `{}`)
	if got := shortNames(v, "courses"); !slices.Equal(got, []string{"ALGO", "DB"}) {
		t.Errorf("current: %v", got)
	}
	for _, c := range items(v, "courses") {
		if c["summary"] != nil {
			t.Errorf("concise summary: %v", c)
		}
	}
	if term := obj(v["term"]); term["name"] != "current" || term["excluded"] == nil {
		t.Errorf("term %v", v["term"])
	}
	if got := shortNames(e.ok(tools.ToolMyCourses, `{"term":"past"}`), "courses"); !slices.Contains(got, "PAST") || slices.Contains(got, "ALGO") {
		t.Errorf("past: %v", got)
	}
	full := e.ok(tools.ToolMyCourses, `{"term":"all","detail":"full"}`)
	if got := shortNames(full, "courses"); !slices.Contains(got, "PAST") {
		t.Errorf("all: %v", got)
	}
	if items(full, "courses")[0]["summary"] == nil {
		t.Errorf("full drops the summary: %v", items(full, "courses")[0])
	}
	var groups []string
	for _, g := range items(e.ok(tools.ToolGroups, `{}`), "groups") {
		groups = append(groups, g["name"].(string))
	}
	if slices.Contains(groups, "Old tutorial") || !slices.Contains(groups, "Tutorial B") {
		t.Errorf("current groups: %v", groups)
	}
	groups = nil
	for _, g := range items(e.ok(tools.ToolGroups, `{"term":"all"}`), "groups") {
		groups = append(groups, g["name"].(string))
	}
	if !slices.Contains(groups, "Old tutorial") {
		t.Errorf("all groups: %v", groups)
	}
	e.conforms(tools.ToolMyCourses, `{}`)
	e.conforms(tools.ToolGroups, `{}`)
}
