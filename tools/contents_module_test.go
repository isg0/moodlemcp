// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// course_contents with moduleId keeps only the section that holds the
// activity: Moodle answers every section (core_course_get_contents with
// the cmid option, 4.5 and 5.3) with only that module in its own.
func TestContentsModuleOnlyItsSection(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCourseContents, `{"courseId":12,"moduleId":504}`)
	secs := items(v, "sections")
	if len(secs) != 1 || secs[0]["name"] != "Week 2" {
		t.Fatalf("sections %v", secs)
	}
	if as := list(secs[0]["activities"]); len(as) != 1 || obj(as[0])["cmid"] != 504.0 {
		t.Errorf("activities %v", as)
	}
	if v := e.ok(tools.ToolCourseContents, `{"courseId":12,"moduleId":9999}`); len(items(v, "sections")) != 0 {
		t.Errorf("unknown module: %v", v["sections"])
	}
}
