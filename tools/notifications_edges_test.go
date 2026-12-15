// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// notifications gives the fake n notifications, the newest first, each a
// step older; read marks them read.
func notifications(e *env, n int, newest, step int64, read bool) {
	e.f.Lock(func() {
		ns := make([]map[string]any, n)
		for i := range ns {
			ns[i] = map[string]any{"id": 900 + i, "useridfrom": 7, "subject": "N" + strconv.Itoa(i), "smallmessage": "x",
				"fullmessage": "x", "fullmessagehtml": "", "fullmessageformat": 0, "contexturl": "", "contexturlname": "",
				"timecreated": newest - int64(i)*step, "component": "mod_forum", "eventtype": "posts"}
			if read {
				ns[i]["timeread"] = testmoodle.Now
			}
		}
		e.f.Filter.Notifications = ns
	})
}

// A limit of exactly the notifications there are lists them all.
func TestNotificationsLimitExact(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	notifications(e, 2, testmoodle.Now, 60, true)
	v := e.ok(tools.ToolNotifications, `{"limit":2}`)
	if len(list(v["notifications"])) != 2 || v["truncated"] != nil {
		t.Errorf("limit 2 of 2: %d, truncated %v", len(list(v["notifications"])), v["truncated"])
	}
	var asked string
	e.f.Lock(func() { asked = e.f.Params["message_popup_get_popup_notifications"].Get("limit") })
	if asked != "3" {
		t.Errorf("asked Moodle for %s, want 3", asked)
	}
}

// since starts at the first second of its day; a full page whose oldest
// is exactly then may miss older ones of that second and says so.
func TestNotificationsSinceEdge(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	day := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC).Unix()
	notifications(e, 1, day, 60, true)
	if ns := list(e.ok(tools.ToolNotifications, `{"since":"2026-12-01"}`)["notifications"]); len(ns) != 1 {
		t.Errorf("one at the first second of the day: %d listed", len(ns))
	}
	notifications(e, 50, day+49*60, 60, true)
	if v := e.ok(tools.ToolNotifications, `{"since":"2026-12-01","limit":50}`); v["note"] == nil {
		t.Error("a full page reaching exactly back to since has no note")
	}
}

// Notes only where they are true: no notifications and no unread count,
// or a full page of unread ones that holds all Moodle counts.
func TestNotificationsNotes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	notifications(e, 0, testmoodle.Now, 60, false)
	if v := e.ok(tools.ToolNotifications, `{}`); v["note"] != nil {
		t.Errorf("no notifications: note %v", v["note"])
	}
	notifications(e, 50, testmoodle.Now, 60, false)
	if v := e.ok(tools.ToolNotifications, `{"unread":true,"limit":50}`); v["note"] != nil || len(list(v["notifications"])) != 50 {
		t.Errorf("50 unread of 50: note %v", v["note"])
	}
}
