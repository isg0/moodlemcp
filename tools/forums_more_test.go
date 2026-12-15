// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A full page of discussions says there may be a next page, with or
// without a filter; a page that is not full does not.
func TestForumNextPageWhenFull(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolForums, `{"forumId":31,"perPage":1}`); v["nextPage"] != 1.0 {
		t.Errorf("full page: nextPage %v", v["nextPage"])
	}
	if v := e.ok(tools.ToolForums, `{"forumId":31,"perPage":1,"page":1}`); v["nextPage"] != 2.0 {
		t.Errorf("full second page: nextPage %v", v["nextPage"])
	}
	if v := e.ok(tools.ToolForums, `{"forumId":31}`); v["nextPage"] != nil {
		t.Errorf("page not full: nextPage %v", v["nextPage"])
	}
}

// The active list stays in the answer when it is empty; the forum list
// has no page or perPage, which only page the discussions.
func TestForumEmptyListsKept(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolForums, `{"courseId":`+strconv.Itoa(testmoodle.CourseDB)+`,"unread":true}`)
	if fs, ok := v["forums"].([]any); !ok || len(fs) != 0 {
		t.Errorf("empty forum list: %v", v["forums"])
	}
	if _, ok := v["page"]; ok {
		t.Errorf("forum list echoes page: %v", v)
	}
	if _, ok := v["perPage"]; ok {
		t.Errorf("forum list echoes perPage: %v", v)
	}
	v = e.ok(tools.ToolForums, `{"forumId":33}`)
	if ds, ok := v["discussions"].([]any); !ok || len(ds) != 0 {
		t.Errorf("empty discussions: %v", v["discussions"])
	}
	if v["page"] != 0.0 || v["perPage"] != 20.0 {
		t.Errorf("discussions page: %v", v)
	}
	e.conforms(tools.ToolForums, `{"courseId":13,"unread":true}`)
	e.conforms(tools.ToolForums, `{"forumId":33}`)
}
