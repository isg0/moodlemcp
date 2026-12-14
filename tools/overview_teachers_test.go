// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_overview with detail full names each course's teachers (as
// moodle_my_courses does); concise names none and reads no course
// details. With the teacher filter the names read for it are used.
func TestOverviewTeachersInFullDetail(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolOverview, `{"detail":"full"}`)
	found := false
	for _, c := range items(v, "courses") {
		if c["shortName"] == "ALGO" {
			found = true
			if ns := list(c["teachers"]); len(ns) == 0 || ns[0] != "Prof. Dr. Ada Müller" {
				t.Errorf("ALGO teachers %v", c["teachers"])
			}
		}
	}
	if !found {
		t.Fatalf("no ALGO course: %v", v["courses"])
	}
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v = e.ok(tools.ToolOverview, `{}`)
	if items(v, "courses")[0]["teachers"] != nil || e.f.Count(moodle.FnCoursesByField) != 0 {
		t.Error("concise read or named the teachers")
	}
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v = e.ok(tools.ToolOverview, `{"teacher":"Müller","detail":"full"}`)
	cs := items(v, "courses")
	if len(cs) == 0 || len(list(cs[0]["teachers"])) == 0 || list(cs[0]["teachers"])[0] != "Prof. Dr. Ada Müller" {
		t.Errorf("teacher filter: %v", cs)
	}
	if n := e.f.Count(moodle.FnCoursesByField); n != 1 {
		t.Errorf("the teachers were read %d times, want once", n)
	}
}
