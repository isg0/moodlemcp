// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The user's own notifications, newest first, as text with a link and
// the read state, and Moodle's unread count; the sender is never named by
// id, and only the user's own are asked for.
func TestNotifications(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolNotifications, `{}`)
	ns := items(v, "notifications")
	if len(ns) != 2 || v["unreadCount"] != 1.0 {
		t.Fatalf("notifications %v, unread %v", ns, v["unreadCount"])
	}
	first := ns[0]
	if first["subject"] != "New grade: Sheet 1" || first["read"] != false || first["text"] != "Your grade for Sheet 1 is 8/10." ||
		first["link"] != "https://moodle.invalid/mod/assign/view.php?id=301" || first["at"] == nil {
		t.Errorf("first %v", first)
	}
	if ns[1]["read"] != true {
		t.Errorf("second %v", ns[1])
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "useridfrom") || strings.Contains(string(raw), "iconurl") {
		t.Errorf("answer names more than the notification: %s", raw)
	}
	var params map[string]string
	e.f.Lock(func() {
		p := e.f.Params[moodle.FnNotifications]
		params = map[string]string{"useridto": p.Get("useridto"), "newestfirst": p.Get("newestfirst")}
	})
	if params["useridto"] != "42" || params["newestfirst"] != "1" {
		t.Errorf("asked for %v", params)
	}
	// Filters: unread only, since a date, a limit.
	if ns := items(e.ok(tools.ToolNotifications, `{"unread":true}`), "notifications"); len(ns) != 1 || ns[0]["read"] != false {
		t.Errorf("unread %v", ns)
	}
	if ns := items(e.ok(tools.ToolNotifications, `{"since":"2026-12-11"}`), "notifications"); len(ns) != 1 {
		t.Errorf("since %v", ns)
	}
	v = e.ok(tools.ToolNotifications, `{"limit":1,"detail":"full"}`)
	if ns := items(v, "notifications"); len(ns) != 1 || ns[0]["component"] != "mod_assign" || v["truncated"] != true {
		t.Errorf("limit %v", v)
	}
	e.fails(tools.ToolNotifications, `{"limit":51}`, "limit")
}

// Reading changes nothing: no write function is called, and the unread
// notification is still unread afterwards.
func TestNotificationsMarkNothingRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolNotifications, `{}`)
	v := e.ok(tools.ToolNotifications, `{}`)
	if v["unreadCount"] != 1.0 {
		t.Errorf("unread count after reading: %v", v["unreadCount"])
	}
	e.f.Lock(func() {
		if len(e.f.Writes) != 0 {
			t.Errorf("writes: %v", e.f.Writes)
		}
	})
}

// The notifications span every course: with a course limit they are
// hidden. A user who turned them off gets none, while Moodle still
// counts the unread ones: the note says so.
func TestNotificationsScopeAndOff(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolNotifications, json.RawMessage(`{}`), tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("course limit: %v", err)
	}
	e = newEnv(t)
	e.f.Lock(func() { e.f.Filter.NotificationsOff = true })
	v := e.ok(tools.ToolNotifications, `{}`)
	if len(items(v, "notifications")) != 0 || v["unreadCount"] != 1.0 || !strings.Contains(v["note"].(string), "lists none") {
		t.Errorf("off: %v", v)
	}
}
