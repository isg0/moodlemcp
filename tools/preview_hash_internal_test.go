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

// A preview's details hash by their Unix times wherever they are nested
// (lists, maps, stamps by value or pointer), and a nil stamp counts as
// none.
func TestZoneFreeNestedTimes(t *testing.T) {
	t.Parallel()
	berlin := time.FixedZone("CET", 3600)
	at := stamp(time.Unix(1_800_000_000, 0).In(berlin))
	var none *stamp
	got := zoneFree(map[string]any{
		"zone": zoneName("Europe/Berlin"),
		"list": []any{at, &at, none, "x"},
		"deep": map[string]any{"at": at, "n": 3},
	})
	want := map[string]any{
		"list": []any{int64(1_800_000_000), int64(1_800_000_000), nil, "x"},
		"deep": map[string]any{"at": int64(1_800_000_000), "n": 3},
	}
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Errorf("zoneFree %s, want %s", a, b)
	}
}

// Points round half away from zero to two decimals, negatives too.
func TestRound2Signs(t *testing.T) {
	t.Parallel()
	for in, want := range map[float64]float64{0.125: 0.13, -0.125: -0.13, 2.344: 2.34, -2.344: -2.34, 0: 0} {
		if got := round2(in); got != want {
			t.Errorf("round2(%v) = %v, want %v", in, got, want)
		}
	}
}

// An extension granted to the user shows in the status of an assignment
// and of a write preview, as a time in the user's zone.
func TestStatusShowsTheExtension(t *testing.T) {
	t.Parallel()
	var st moodle.SubmissionStatus
	if err := json.Unmarshal([]byte(`{"lastattempt":{"gradingstatus":"notgraded","extensionduedate":1800000000,`+
		`"submission":{"status":"draft","timemodified":1700000000}}}`), &st); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(&st, time.UTC)["extension"]; got == nil || got.(*stamp).Unix() != 1_800_000_000 {
		t.Errorf("preview extension %v", got)
	}
	if got := submissionStatus(&st, false, time.UTC); got.Extension == nil || got.Extension.Unix() != 1_800_000_000 {
		t.Errorf("status extension %v", got.Extension)
	}
}
