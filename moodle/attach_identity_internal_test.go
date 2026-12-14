// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"testing"
)

// The notifications answer is checked by its signature key
// (get_popup_notifications_returns in message/output/popup/externallib.php,
// 4.5 and 5.3, requires notifications): another function's answer in its
// place is left out.
func TestNotificationsAnswerIsChecked(t *testing.T) {
	t.Parallel()
	r := NotificationsReq(42, 20, 0)
	for raw, want := range map[string]verdict{
		`{"notifications":[],"unreadcount":0}`: unchecked,
		`{"events":[]}`:                        mismatched,
		`[]`:                                   mismatched,
	} {
		if got := checkAnswer(r, json.RawMessage(raw), 42); got != want {
			t.Errorf("%s: verdict %v, want %v", raw, got, want)
		}
	}
}
