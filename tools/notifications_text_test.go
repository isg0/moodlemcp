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

// Moodle's popup text is the stripped mail (smallmessage =
// strip_tags(fullmessagehtml)): the preferences link is gone, so the
// footer is found through fullmessagehtml, or by its known German or
// English wording at the end of the plain text.
func TestNotificationFooterInStrippedText(t *testing.T) {
	t.Parallel()
	prefs := `<p><a href="https://moodle.invalid/message/notificationpreferences.php?userid=2">`
	for _, tc := range []struct{ name, small, html, want string }{
		{"html footer", "Sheet 3 in ALGO was changed.Change your notification preferences",
			"<p>Sheet 3 in ALGO was changed.</p>" + prefs + "Change your notification preferences</a></p>", "Sheet 3 in ALGO was changed."},
		{"german plain", "Blatt 3 im Kurs ALGO wurde geändert.Ändern Sie Ihre Benachrichtigungseinstellungen", "",
			"Blatt 3 im Kurs ALGO wurde geändert."},
		{"english plain", "Sheet 3 was added.\nChange your notification preferences ", "", "Sheet 3 was added."},
		{"other footer wording", "Neu: Blatt 4.Hier abbestellen", "<p>Neu: Blatt 4.</p>" + prefs + "Hier abbestellen</a></p>",
			"Neu: Blatt 4."},
		{"sentence in the middle kept", "Change your notification preferences to get fewer mails. Sheet 5 is out.", "",
			"Change your notification preferences to get fewer mails. Sheet 5 is out."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.f.Lock(func() {
				e.f.Filter.Notifications = []map[string]any{{"id": 721, "useridfrom": 7, "subject": "Content changed",
					"smallmessage": tc.small, "fullmessagehtml": tc.html, "fullmessageformat": 1, "timecreated": testmoodle.Now - 60,
					"timeread": nil, "component": "core", "eventtype": "coursecontentupdated"}}
			})
			ns := items(e.ok(tools.ToolNotifications, `{}`), "notifications")
			if len(ns) != 1 || ns[0]["text"] != tc.want {
				t.Errorf("got %v, want text %q", ns, tc.want)
			}
		})
	}
}
