// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A quiz open now that closes after the window is not due in it: the
// overview counts it as openLater, not as due, and says how to list what
// is due until it closes.
func TestOverviewOpenLaterCounted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const day = 86400
	base := e.ok(tools.ToolOverview, `{}`)
	baseDue := obj(base["counts"])["due"].(float64)
	e.f.Lock(func() {
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = append(e.f.ByCourses["mod_quiz_get_quizzes_by_courses"],
			map[string]any{"id": 73, "coursemodule": 573, "course": testmoodle.CourseAlgo, "name": "Long quiz",
				"timeopen": testmoodle.LastWeek, "timeclose": testmoodle.Now + 20*day, "grade": 5})
	})
	v := e.ok(tools.ToolOverview, `{}`)
	c := obj(v["counts"])
	if c["due"] != baseDue || c["openLater"] != 1.0 {
		t.Errorf("counts %v (due before %v)", c, baseDue)
	}
	before := map[any]any{}
	for _, b := range items(base, "courses") {
		before[b["id"]] = b["due"]
	}
	for _, co := range items(v, "courses") {
		if co["due"] != before[co["id"]] {
			t.Errorf("course %v: due %v, before %v", co["id"], co["due"], before[co["id"]])
		}
	}
	if note := str(v["note"]); !strings.Contains(note, "moodle_due with days 20") {
		t.Errorf("note %q", note)
	}
	d := e.ok(tools.ToolDue, `{}`)
	if obj(d["counts"])["openLater"] != 1.0 {
		t.Errorf("due counts %v", d["counts"])
	}
	e.conforms(tools.ToolOverview, `{}`)
	e.conforms(tools.ToolDue, `{}`)
}
