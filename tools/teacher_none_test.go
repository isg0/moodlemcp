// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A teacher filter that matches no course of the term says how to reach
// the others; with term all it gives no such advice. moodle_my_courses,
// which takes no term, says that nobody matched.
func TestTeacherFilterNoMatchNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolOverview, `{"teacher":"Zzyzx"}`)
	if len(items(v, "courses")) != 0 {
		t.Fatalf("courses %v", v["courses"])
	}
	note := str(obj(v["term"])["note"])
	if !strings.Contains(note, `term "all" searches every course`) || strings.Contains(note, "Zzyzx") {
		t.Errorf("note %q", note)
	}
	v = e.ok(tools.ToolOverview, `{"teacher":"Zzyzx","term":"all"}`)
	if note := str(obj(v["term"])["note"]); !strings.Contains(note, "No course has a teacher") || strings.Contains(note, `term "all" searches`) {
		t.Errorf("term all: note %q", note)
	}
	v = e.ok(tools.ToolOverview, `{"teacher":"Zzyzx","semester":"WS26"}`)
	if note := str(obj(v["term"])["note"]); !strings.Contains(note, "without semester") {
		t.Errorf("semester: note %q", note)
	}
	v = e.ok(tools.ToolMyCourses, `{"teacher":"Zzyzx"}`)
	if note := str(v["note"]); len(items(v, "courses")) != 0 || !strings.Contains(note, "No course has a teacher") ||
		strings.Contains(note, "Zzyzx") || strings.Contains(note, `term "all"`) {
		t.Errorf("my courses: %v", v)
	}
	if v := e.ok(tools.ToolOverview, `{"teacher":"Codd","term":"all"}`); strings.Contains(str(obj(v["term"])["note"]), "No course has a teacher") {
		t.Errorf("a match is noted as none: %v", v["term"])
	}
}
