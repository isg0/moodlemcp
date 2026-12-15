// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// A semester window starts at the earliest instant of its first day
// anywhere (UTC+14) and ends, not included, at the next semester's
// start: a course that starts at midnight of October 1 in any zone
// belongs to the winter semester, whatever the user's zone.
func TestSemesterWindowEarliestInstant(t *testing.T) {
	t.Parallel()
	s, _ := parseSemester("WS26")
	from, to := s.window()
	if want := time.Date(2026, time.September, 30, 10, 0, 0, 0, time.UTC); !from.Equal(want) {
		t.Errorf("winter from %s, want %s", from.UTC(), want)
	}
	if want := time.Date(2027, time.March, 31, 10, 0, 0, 0, time.UTC); !to.Equal(want) {
		t.Errorf("winter end %s, want %s", to.UTC(), want)
	}
	next, _ := parseSemester("SS27")
	if nf, _ := next.window(); !nf.Equal(to) {
		t.Errorf("summer starts %s, winter ends %s: the windows must meet", nf.UTC(), to.UTC())
	}
	for zone, want := range map[string]bool{"Pacific/Kiritimati": true, "Europe/Berlin": true, "America/New_York": true, "Pacific/Pago_Pago": true} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		co := moodle.Course{StartDate: time.Date(2026, time.October, 1, 0, 0, 0, 0, loc).Unix()}
		if got := startsIn(co, s); got != want {
			t.Errorf("October 1 in %s: %v, want %v", zone, got, want)
		}
		co.StartDate = time.Date(2026, time.September, 29, 0, 0, 0, 0, loc).Unix()
		if startsIn(co, s) {
			t.Errorf("September 29 in %s is in the winter semester", zone)
		}
	}
}

// A season word and its year may be joined by hyphens or underscores.
func TestSemesterSeparators(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"WS-2025": "WiSe 2025/26", "SS_26": "SoSe 2026", "WiSe-25/26": "WiSe 2025/26", "SoSe - 2026": "SoSe 2026",
		"Wintersemester_2026": "WiSe 2026/27",
	} {
		s, ok := parseSemester(in)
		if !ok || s.String() != want {
			t.Errorf("%q: %v %v, want %s", in, s, ok, want)
		}
	}
	if got := semestersIn("INF_SS_26_01"); len(got) != 1 || got[0].String() != "SoSe 2026" {
		t.Errorf("INF_SS_26_01: %v", got)
	}
}

// Names match with any accents, precomposed or decomposed (NFD), and
// with umlauts written out.
func TestTeacherFoldAccents(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, query string
		want        bool
	}{
		{"Ada Müller", "Müller", true},
		{"Ada Müller", "Mueller", true},
		{"Ada Müller", "Muller", true},
		{"Ada Müller", "Müller", true},
		{"José Nuñez", "Jose Nunez", true},
		{"José Nuñez", "josé nuñez", true},
		{"Łukasz Dvořák", "Lukasz Dvorak", true},
		{"Søren Kierkegård", "soren kierkegard", true},
		{"François Lefèvre", "Francois Lefevre", true},
		{"Zoë Brontë", "Zoe Bronte", true},
		{"Ada Müller", "Muler", false},
	} {
		if got := teacherMatches([]string{c.name}, c.query); got != c.want {
			t.Errorf("%q finds %q: %v, want %v", c.query, c.name, got, c.want)
		}
	}
	if got := teacherFold("Müller", true); got != "mueller" {
		t.Errorf("NFD with umlauts written out: %q", got)
	}
}

// An English month word in lower case and without a period or a year is
// a word, not a month ("3 may be"), and a possessive is a name ("Jan's").
func TestMonthWordsNeedCapital(t *testing.T) {
	t.Parallel()
	ref := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)
	for name, want := range map[string]string{
		"Week 3 may be canceled":  "",
		"Talk 12 march on":        "",
		"Room 12 Jan's talk":      "",
		"jan 5 kickoff":           "",
		"Lecture 3 May":           "2027-05-03 2027-05-03",
		"Lecture 3 may 2027":      "2027-05-03 2027-05-03",
		"Lecture 3 dec.":          "2026-12-03 2026-12-03",
		"Lecture on March 4":      "2027-03-04 2027-03-04",
		"Vorlesung 3. mai":        "2027-05-03 2027-05-03",
		"Vorlesung 28. Dezember":  "2026-12-28 2026-12-28",
		"Vorlesung am 4. oktober": "2026-10-04 2026-10-04",
	} {
		d, ok := nameRange(name, ref, time.UTC)
		got := ""
		if ok {
			got = d.from.Format(time.DateOnly) + " " + d.to.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// With unread and since, a full page holds every kept notification when
// it reaches back before since or when it holds every unread one; with
// neither, it may not.
func TestReadAllUnreadAndSince(t *testing.T) {
	t.Parallel()
	read := int64(1)
	page := func(unreadCount int64, created ...int64) moodle.Notifications {
		ns := moodle.Notifications{UnreadCount: unreadCount}
		for i, at := range created {
			n := moodle.Notification{TimeCreated: at}
			if i%2 == 1 {
				n.TimeRead = &read
			}
			ns.Notifications = append(ns.Notifications, n)
		}
		return ns
	}
	for _, c := range []struct {
		name string
		ns   moodle.Notifications
		want bool
	}{
		{"reaches before since, unread missing", page(9, 300, 200, 50), true},
		{"all unread seen, not before since", page(2, 300, 200, 150), true},
		{"neither", page(9, 300, 200, 150), false},
	} {
		if got := readAll(c.ns, true, 100); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
