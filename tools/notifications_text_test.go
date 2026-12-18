// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A notification's text that only repeats the subject is left out, and
// the footer Moodle glues to a mail (the link to the notification
// preferences, or the line of dashes before it) is cut off.
func TestNotificationTextWithoutRepeatsAndFooter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Filter.Notifications = []map[string]any{
			{"id": 711, "useridfrom": 7, "subject": "Sheet 3 is due soon", "smallmessage": "Sheet 3 is due soon",
				"fullmessageformat": 0, "timecreated": testmoodle.Now - 60, "timeread": nil, "component": "mod_assign", "eventtype": "assign_due_soon"},
			{"id": 712, "useridfrom": 7, "subject": "Content changed", "smallmessage": `Sheet 3 in ALGO was changed.` +
				`<a href="https://moodle.invalid/message/notificationpreferences.php">Change your notification preferences</a>`,
				"fullmessageformat": 0, "timecreated": testmoodle.Now - 120, "timeread": nil, "component": "core", "eventtype": "coursecontentupdated"},
			{"id": 713, "useridfrom": 7, "subject": "Forum digest", "smallmessage": "Two new posts in Announcements.\n" +
				"---------------------------------------------------------------------\nChange your forum preferences: https://moodle.invalid/mod/forum/index.php",
				"fullmessageformat": 0, "timecreated": testmoodle.Now - 180, "timeread": nil, "component": "mod_forum", "eventtype": "digests"},
		}
	})
	for _, detail := range []string{"concise", "full"} {
		ns := items(e.ok(tools.ToolNotifications, `{"detail":"`+detail+`"}`), "notifications")
		if len(ns) != 3 {
			t.Fatalf("%s: %v", detail, ns)
		}
		if ns[0]["text"] != nil {
			t.Errorf("%s: text repeats the subject: %v", detail, ns[0])
		}
		if ns[1]["text"] != "Sheet 3 in ALGO was changed." {
			t.Errorf("%s: footer link kept: %q", detail, ns[1]["text"])
		}
		if ns[2]["text"] != "Two new posts in Announcements." {
			t.Errorf("%s: footer line kept: %q", detail, ns[2]["text"])
		}
	}
}
