// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A semester that only a parent category names ("Faculty / SoSe 2026 /
// Informatik") is matched by name, not by the course dates.
func TestSemesterFromTheCategoryPath(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Filter.CategoryNames[50] = "SoSe 2026"
		e.f.Filter.CategoryNames[60] = "Fakultät IV"
		e.f.Filter.CategoryParents = map[int64]int64{5: 50, 50: 60}
	})
	v := e.ok(tools.ToolMyCourses, `{"semester":"SoSe 2026"}`)
	if got, want := shortNames(v, "courses"), []string{"ALGO", "DB"}; !slices.Equal(got, want) {
		t.Errorf("semester: %v, want %v", got, want)
	}
	if v["semesterMatch"] != "name" {
		t.Errorf("match: %v %v", v["semesterMatch"], v["note"])
	}
	// The dates no longer decide for them: the winter finds neither.
	v = e.ok(tools.ToolMyCourses, `{"semester":"WS26"}`)
	if got := shortNames(v, "courses"); len(got) != 0 {
		t.Errorf("winter: %v", got)
	}
}
