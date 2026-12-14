// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// trackForums makes the announcements forum tracked for the user with one
// unread post (in "Room change"); the questions forum is not tracked.
func trackForums(e *env) {
	e.f.Lock(func() {
		for _, fo := range e.f.Forums {
			if fo["id"] == 31 {
				fo["istracked"], fo["unreadpostscount"] = true, 1
			} else {
				fo["istracked"] = false
			}
		}
		e.f.Discussions[31][0]["numunread"] = 1
		e.f.Discussions[31][1]["numunread"] = 0
	})
}

func subjects(v map[string]any) []string {
	var out []string
	for _, d := range items(v, "discussions") {
		out = append(out, d["subject"].(string))
	}
	return out
}

// The forum list carries Moodle's own read tracking; unread keeps the
// forums with unread posts.
func TestForumListUnread(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	trackForums(e)
	v := e.ok(tools.ToolForums, `{"courseId":12}`)
	for _, fo := range items(v, "forums") {
		switch fo["id"] {
		case 31.0:
			if fo["tracked"] != true || fo["unread"] != 1.0 {
				t.Errorf("tracked forum %v", fo)
			}
		case 32.0:
			if fo["tracked"] != nil || fo["unread"] != nil {
				t.Errorf("untracked forum %v", fo)
			}
		}
	}
	v = e.ok(tools.ToolForums, `{"courseId":12,"unread":true}`)
	if fs := items(v, "forums"); len(fs) != 1 || fs[0]["id"] != 31.0 {
		t.Errorf("unread forums %v", fs)
	}
	if note, _ := v["note"].(string); !strings.Contains(note, "1 forum does not track") {
		t.Errorf("note %q", note)
	}
}

// forum "announcements" reads the course's news forum; unread keeps the
// discussions with unread posts and names their number; since keeps those
// changed since then.
func TestForumAnnouncementsUnreadSince(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	trackForums(e)
	v := e.ok(tools.ToolForums, `{"course":"ALGO","forum":"announcements"}`)
	if v["forumId"] != 31.0 || len(items(v, "discussions")) != 2 || v["forums"] != nil {
		t.Errorf("announcements: %v", v)
	}
	v = e.ok(tools.ToolForums, `{"courseId":12,"forum":"announcements","unread":true}`)
	if got := subjects(v); len(got) != 1 || got[0] != "Room change" || items(v, "discussions")[0]["unread"] != 1.0 {
		t.Errorf("unread: %v", items(v, "discussions"))
	}
	v = e.ok(tools.ToolForums, `{"forumId":31,"since":"2026-12-11"}`)
	if got := subjects(v); len(got) != 1 || got[0] != "Room change" || v["since"] == nil {
		t.Errorf("since: %v %v", got, v["since"])
	}
	e.fails(tools.ToolForums, `{"forum":"announcements"}`, "give courseId or course")
	e.fails(tools.ToolForums, `{"courseId":12,"forumId":32,"forum":"announcements"}`, "not both")
	e.fails(tools.ToolForums, `{"courseId":13,"forum":"announcements"}`, "no announcements forum")
	e.fails(tools.ToolForums, `{"forumId":31,"since":"2020-01-01"}`, "since:")
}

// In a forum Moodle does not track for the user, unread cannot tell:
// nothing is left out, and the answer says why.
func TestForumUnreadUntracked(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	trackForums(e)
	v := e.ok(tools.ToolForums, `{"forumId":32,"unread":true}`)
	if len(items(v, "discussions")) != 1 || v["tracked"] != false {
		t.Errorf("untracked: %v", v)
	}
	if note, _ := v["note"].(string); !strings.Contains(note, "does not track") {
		t.Errorf("note %q", note)
	}
}

// A filtered page that was full points to the next page.
func TestForumFilterNextPage(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Discussions[31] = append(e.f.Discussions[31], map[string]any{"id": 1113, "discussion": 113, "subject": "Older",
			"created": testmoodle.Now - 9*86400, "timemodified": testmoodle.Now - 9*86400, "numreplies": 0})
	})
	v := e.ok(tools.ToolForums, `{"forumId":31,"since":"2026-12-01","perPage":2}`)
	if v["nextPage"] != 1.0 {
		t.Errorf("nextPage %v", v["nextPage"])
	}
	v = e.ok(tools.ToolForums, `{"forumId":31,"since":"2026-12-11","perPage":2}`)
	if v["nextPage"] != nil {
		t.Errorf("nextPage after the window: %v", v["nextPage"])
	}
}
