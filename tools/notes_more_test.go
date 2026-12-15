// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Moodle counts forum posts older than forum_oldpostdays as read: an
// answer filtered by unread says so, in the forum list and in a forum's
// discussions.
func TestForumUnreadNamesOldPostCutoff(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	trackForums(e)
	for _, args := range []string{`{"courseId":12,"unread":true}`, `{"courseId":12,"forum":"announcements","unread":true}`} {
		v := e.ok(tools.ToolForums, args)
		if note, _ := v["note"].(string); !strings.Contains(note, "forum_oldpostdays, 14 days by default") {
			t.Errorf("%s: note %q", args, note)
		}
	}
	if v := e.ok(tools.ToolForums, `{"courseId":12,"forum":"announcements"}`); v["note"] != nil {
		t.Errorf("note without unread: %v", v["note"])
	}
}

// A full page of the newest notifications that reaches back before since
// (or holds every unread one) is complete: no "only the 50 newest" note.
func TestNotificationsFullPageCompleteNoNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		var ns []map[string]any
		for i := range 50 {
			n := map[string]any{"id": 800 + i, "useridfrom": 7, "subject": "N" + strconv.Itoa(i), "smallmessage": "x",
				"fullmessage": "x", "fullmessagehtml": "", "fullmessageformat": 0, "contexturl": "", "contexturlname": "",
				"timecreated": int64(testmoodle.Now - (i+1)*86400), "timeread": int64(testmoodle.Now), "component": "mod_forum",
				"eventtype": "posts"}
			if i < 2 {
				n["timeread"] = nil
			}
			ns = append(ns, n)
		}
		e.f.Filter.Notifications = ns
	})
	for _, args := range []string{`{"since":"2026-12-01","limit":50}`, `{"unread":true,"limit":50}`} {
		if v := e.ok(tools.ToolNotifications, args); v["note"] != nil {
			t.Errorf("%s: note %v on a complete answer", args, v["note"])
		}
	}
	// Older than the page reaches: the note stays.
	if v := e.ok(tools.ToolNotifications, `{"since":"2026-10-01","limit":50}`); v["note"] == nil {
		t.Error("no note where older notifications may be missing")
	}
}
