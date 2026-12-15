// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Names come as Moodle formats them ("&amp;" for "&"): the search matches
// and answers the names as the user reads them.
func TestSearchNamesWithEntities(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedEntities()
	v := e.ok(tools.ToolSearch, `{"query":"Fragen & Antworten"}`)
	found := false
	for _, h := range hitsOf(v) {
		if h["kind"] == "section" && h["name"] == "Fragen & Antworten" {
			found = true
		}
	}
	if !found {
		t.Errorf("section hit: %v", v["hits"])
	}
	v = e.ok(tools.ToolSearch, `{"query":"Tipps & Tricks"}`)
	found = false
	for _, h := range hitsOf(v) {
		if h["kind"] == "discussion" && h["name"] == "Tipps & Tricks zur Klausur" {
			found = true
		}
	}
	if !found {
		t.Errorf("discussion hit: %v", v["hits"])
	}
	if strings.Contains(string(e.call(tools.ToolSearch, `{"query":"amp"}`, tools.Confirm{}).Value), "&amp;") {
		t.Error("an entity is left in the search answer")
	}
}

// The other tools answer the names without entities too.
func TestToolNamesWithoutEntities(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedEntities()
	algo := strconv.Itoa(testmoodle.CourseAlgo)
	for _, args := range []struct{ tool, args string }{
		{tools.ToolCourseContents, `{"courseId":` + algo + `}`},
		{tools.ToolForums, `{"courseId":` + algo + `}`},
		{tools.ToolForums, `{"forumId":31}`},
		{tools.ToolMyCourses, `{}`},
		{tools.ToolOverview, `{"term":"all"}`},
	} {
		raw := string(e.call(args.tool, args.args, tools.Confirm{}).Value)
		if strings.Contains(raw, "&amp;") || strings.Contains(raw, `&amp;`) {
			t.Errorf("%s %s keeps an entity", args.tool, args.args)
		}
	}
}
