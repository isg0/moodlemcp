// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"maps"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Assignment ids start at 1: the first assignment of a site can be saved
// and submitted (previews here; nothing is sent).
func TestWriteFirstAssignment(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.f.Lock(func() {
		a := maps.Clone(e.f.Assignments[testmoodle.CourseAlgo][0])
		a["id"], a["cmid"], a["name"] = 1, 601, "First sheet"
		e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], a)
		m := maps.Clone(e.f.Modules[504])
		m["id"], m["instance"], m["name"] = 601, 1, "First sheet"
		e.f.Modules[601] = m
		e.f.Status[1] = e.f.Status[61]
	})
	for _, tc := range []struct{ tool, args string }{
		{tools.ToolSaveSubmission, `{"assignmentId":1,"text":"My answer: 42"}`},
		{tools.ToolSubmit, `{"assignmentId":1}`},
	} {
		if p := e.preview(tc.tool, tc.args, tools.Confirm{}); !strings.Contains(p.Preview.Summary, "First sheet") {
			t.Errorf("%s: preview %+v", tc.tool, p.Preview)
		}
	}
}
