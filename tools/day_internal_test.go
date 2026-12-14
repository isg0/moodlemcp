// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// Where summer time starts at midnight (Santiago, Havana) the day starts
// at 01:00; a window on or across that day is never inverted and ends a
// second before the next day starts.
func TestDayWindowAcrossAMidnightGap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		zone       string
		now        string // local, on the switch day
		from, to   string
		back, days int
	}{
		{"America/Santiago", "2026-09-06T10:00:00-03:00", "2026-09-06T01:00:00-03:00", "2026-09-06T23:59:59-03:00", 0, 0},
		{"America/Havana", "2026-03-08T10:00:00-04:00", "2026-03-08T01:00:00-04:00", "2026-03-08T23:59:59-04:00", 0, 0},
		// The day before ends where the switch day starts.
		{"America/Santiago", "2026-09-05T10:00:00-04:00", "2026-09-05T00:00:00-04:00", "2026-09-05T23:59:59-04:00", 0, 0},
		// A window starting on the switch day.
		{"America/Havana", "2026-03-09T10:00:00-04:00", "2026-03-08T01:00:00-04:00", "2026-03-10T23:59:59-04:00", 1, 1},
	} {
		loc, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, _ := time.Parse(time.RFC3339, c.now)
		from, to := dayWindow(now, loc, c.back, c.days)
		if got := from.Format(time.RFC3339); got != c.from {
			t.Errorf("%s %s: from %s, want %s", c.zone, c.now, got, c.from)
		}
		if got := to.Format(time.RFC3339); got != c.to {
			t.Errorf("%s %s: to %s, want %s", c.zone, c.now, got, c.to)
		}
	}
}

// Old numeric offsets of a profile map to zones as Moodle maps them; one
// Moodle maps to nothing is named in the note.
func TestLegacyZones(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"2": "Etc/GMT-2", "-5.0": "Etc/GMT+5", "UTC+3": "Etc/GMT-3", "GMT-1": "Etc/GMT+1", "5.5": "Asia/Kolkata",
		"0": "Etc/GMT", "3.75": "Etc/GMT-3", "-3.5": "Etc/GMT+3", "UTC": "UTC",
	} {
		z := resolveZone(moodleZones("99", "Europe/Berlin"), true, name, true)
		if z.name != want || z.note != "" {
			t.Errorf("%q: %q %q, want %q", name, z.name, z.note, want)
		}
	}
	z := resolveZone(moodleZones("99", "Europe/Berlin"), true, "15", true)
	if z.name != "Europe/Berlin" || z.note != "The user's Moodle time zone is the old offset UTC+15, which Moodle maps to no zone; times are in the site's time zone." {
		t.Errorf("15: %q %q", z.name, z.note)
	}
	// The site keeps the server's zone: UTC, saying why.
	if z := resolveZone(moodleZones("99", "99"), true, "99", true); z.name != "UTC" || z.note != zoneNoteServer {
		t.Errorf("server zone: %q %q", z.name, z.note)
	}
}

func moodleZones(force, site string) moodle.SiteZones {
	return moodle.SiteZones{Timezone: site, Force: force}
}
