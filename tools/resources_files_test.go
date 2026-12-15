// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// moodle_course_resources lists the file activities, not their files: its
// description says where their file links are, and an answer holds none.
func TestResourcesNameWhereFileLinksAre(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, tl := range e.reg.Tools() {
		if tl.Name == tools.ToolResources && !strings.Contains(tl.Description, "File links: moodle_course_contents") {
			t.Errorf("description %q", tl.Description)
		}
	}
	v := e.ok(tools.ToolResources, `{"courseId":12,"kinds":["resource"]}`)
	if rs := items(v, "resources"); len(rs) == 0 || rs[0]["cmid"] == nil || rs[0]["files"] != nil {
		t.Errorf("resources %v", rs)
	}
}
