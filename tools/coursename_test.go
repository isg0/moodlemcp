// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// Every tool that takes a course by its short name refuses it beside a
// courseId, before it reads anything, so a model never gets the answer
// of a course it did not mean.
func TestCourseNameBesideCourseIDIsRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	n := 0
	for _, tl := range e.reg.Allowed(&tools.StaticPolicy{Write: true}) {
		props, _ := tl.InputSchema["properties"].(map[string]any)
		if _, ok := props["course"]; !ok {
			continue
		}
		if _, ok := props["courseId"]; !ok {
			continue
		}
		n++
		args := `{"course":"ALGO","courseId":12}`
		if tl.Name == tools.ToolSubmissions {
			args = `{"course":"ALGO","courseId":12,"assignmentId":81}`
		}
		e.fails(tl.Name, args, "not both")
	}
	if n < 12 {
		t.Errorf("only %d tools take a course name", n)
	}
}
