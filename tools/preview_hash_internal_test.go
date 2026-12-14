// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// previewAt is a save preview whose current status is shown in loc.
func previewAt(t *testing.T, modified int64, loc *time.Location) Preview {
	t.Helper()
	var st moodle.SubmissionStatus
	raw := `{"lastattempt":{"gradingstatus":"notgraded","submission":{"status":"draft","timemodified":` +
		strconv.FormatInt(modified, 10) + `}}}`
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		t.Fatal(err)
	}
	return Preview{
		Summary: "Save the online text of your submission.",
		Details: map[string]any{"assignmentId": 7, "currentStatus": statusOf(&st, loc)},
		Warning: "Replaces the online text of your current submission.",
	}
}

// The confirmation is bound to what will happen, not to the zone the
// times were shown in: the same preview read in another zone (a changed
// profile zone, another replica) still matches; another time does not.
func TestPreviewHashIgnoresTheDisplayZone(t *testing.T) {
	t.Parallel()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	const modified = 1_800_000_000
	utc := previewHash(previewAt(t, modified, time.UTC))
	if utc == "" {
		t.Fatal("no hash")
	}
	if got := previewHash(previewAt(t, modified, berlin)); got != utc {
		t.Errorf("hash changed with the display zone: %q vs %q", got, utc)
	}
	if got := previewHash(previewAt(t, modified+60, time.UTC)); got == utc {
		t.Error("hash ignores a changed time")
	}
	other := previewAt(t, modified, time.UTC)
	other.Details["assignmentId"] = 8
	if previewHash(other) == utc {
		t.Error("hash ignores a changed detail")
	}
}
