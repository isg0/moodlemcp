// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Notifications addressed to another user never reach the answer: a
// site that hands back someone else's popup notifications must not show
// them to this user. A valid answer still decodes, and a broken one is
// an error, not an empty inbox.
func TestDecodeNotificationsKeepsOnlyTheUsersOwn(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"notifications":[` +
		`{"id":1,"useridto":7,"subject":"Mine"},` +
		`{"id":2,"useridto":8,"subject":"Someone else's"},` +
		`{"id":3,"useridto":7,"subject":"Mine too"}],"unreadcount":3}`)
	got, err := moodle.DecodeNotifications(moodle.Res{Function: moodle.FnNotifications, Raw: raw}, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Notifications) != 2 || got.Notifications[0].ID != 1 || got.Notifications[1].ID != 3 || got.UnreadCount != 3 {
		t.Errorf("own notifications %+v", got)
	}
	for _, n := range got.Notifications {
		if n.UserIDTo != 7 {
			t.Errorf("a notification for user %d: %+v", n.UserIDTo, n)
		}
	}
	if _, err := moodle.DecodeNotifications(moodle.Res{Function: moodle.FnNotifications, Raw: json.RawMessage(`{"notifications":`)}, 7); err == nil {
		t.Error("a broken answer decoded without an error")
	}
}
