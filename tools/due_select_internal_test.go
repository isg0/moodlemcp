// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// What the due read takes from a course's assignments: those due in the
// window, both ends included, and late ones whose cut-off is still ahead
// (an extension may bring them in). One without a due date, or cut off
// this very second, is neither.
func TestDuePickAssignments(t *testing.T) {
	t.Parallel()
	const now = 1_800_000_000
	d := &dueRead{q: dueQuery{courses: []moodle.Course{{ID: 1}}, now: time.Unix(now, 0), from: time.Unix(now-100, 0), to: time.Unix(now+1000, 0)}}
	d.pick(moodle.Res{Function: moodle.FnAssignments, Raw: json.RawMessage(`{"courses":[{"id":1,"assignments":[
		{"id":10,"duedate":1799999900},{"id":11,"duedate":1800001000},{"id":12,"duedate":1800001001},
		{"id":20,"duedate":1799990000,"cutoffdate":1800000001},{"id":21,"duedate":1799990000},
		{"id":22,"duedate":1799990000,"cutoffdate":1800000000},{"id":23,"duedate":0}]}]}`)},
		moodle.Res{Function: moodle.FnQuizzes, Raw: json.RawMessage(`{"quizzes":[]}`)})
	got := map[int64]bool{}
	for _, a := range d.assigns {
		got[a.ID] = d.late[a.ID]
	}
	want := map[int64]bool{10: false, 11: false, 20: true, 21: true}
	if len(got) != len(want) {
		t.Fatalf("picked %v, want %v (true: late)", got, want)
	}
	for id, late := range want {
		if l, ok := got[id]; !ok || l != late {
			t.Errorf("assignment %d: picked %v, late %v", id, ok, l)
		}
	}
}

// After a full first page of the timeline one more page is asked for.
func TestDueReadsOneMoreTimelinePage(t *testing.T) {
	t.Parallel()
	d := &dueRead{more: true, events: []moodle.ActionEvent{{ID: 5}, {ID: 9}}}
	reqs := d.secondReqs()
	if len(reqs) != 1 || reqs[0].Params.Get("limitnum") != "50" || reqs[0].Params.Get("aftereventid") != "9" {
		t.Errorf("requests %+v, want the 50 events after event 9", reqs)
	}
}

// A quiz is open from its open time on and closed from its close time on.
func TestOpenNowAtItsTimes(t *testing.T) {
	t.Parallel()
	now := time.Unix(1000, 0)
	for _, c := range []struct {
		open, closes int64
		want         bool
	}{{1000, 0, true}, {1001, 0, false}, {0, 1000, false}, {0, 1001, true}, {0, 0, false}} {
		if got := openNow(moodle.Activity{TimeOpen: c.open, TimeClose: c.closes}, now); got != c.want {
			t.Errorf("open %d, close %d: %v", c.open, c.closes, got)
		}
	}
}

// Without a due date nothing is overdue, however open it is.
func TestAssignStateWithoutADueDate(t *testing.T) {
	t.Parallel()
	it := dueItem{}
	assignState(&it, status(t, `{"lastattempt":{"submission":{"status":"new"}}}`), moodle.Assignment{}, time.Unix(1000, 0), time.UTC)
	if !it.NeedsAction || it.Overdue {
		t.Errorf("needs action %v, overdue %v", it.NeedsAction, it.Overdue)
	}
}

// A quiz whose allowed attempts are all made is attempted, also when
// Moodle gives them a state moodlemcp does not know.
func TestQuizStateWithAllAttemptsMade(t *testing.T) {
	t.Parallel()
	for allowed, want := range map[int64]string{0: "not_attempted", 1: "attempted", 2: "not_attempted"} {
		it := dueItem{}
		quizState(&it, []moodle.QuizAttempt{{State: "regrading"}}, moodle.Activity{Attempts: allowed}, time.Unix(1000, 0))
		if it.Status != want {
			t.Errorf("one attempt of %d: %s, want %s", allowed, it.Status, want)
		}
	}
}

// The note on open quizzes outside the window names how many there are,
// and the days that reach the last one while moodle_due takes them.
func TestOpenLaterNote(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	c := &call{zone: zoneState{loc: time.UTC, name: "UTC", done: true}}
	quiz := func(days int) dueItem {
		s := stamp(now.AddDate(0, 0, days))
		return dueItem{AfterWindow: true, Due: &s}
	}
	const one, two = "1 quiz is", "2 quizzes are"
	const open = " open now but due after the window or never (afterWindow): counted in openLater, not in due."
	for _, tc := range []struct {
		name  string
		items []dueItem
		want  string
	}{
		{"none", []dueItem{{}}, ""},
		{"no date", []dueItem{{AfterWindow: true}}, one + open},
		{"today", []dueItem{quiz(0)}, one + open},
		{"tomorrow", []dueItem{quiz(1), {AfterWindow: true}}, two + open + " moodle_due with days 1 lists everything due until then."},
		{"last day", []dueItem{quiz(maxDueDays), quiz(3)}, two + open + " moodle_due with days 60 lists everything due until then."},
		{"too far", []dueItem{quiz(maxDueDays + 1)}, one + open},
	} {
		if got := c.openLaterNote(tc.items, now); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// Past deadlines come first, the latest of them on top; due this very
// second is past.
func TestSortUrgentDueNow(t *testing.T) {
	t.Parallel()
	past, now, next := moodle.Assignment{ID: 1, DueDate: 900}, moodle.Assignment{ID: 2, DueDate: 1000}, moodle.Assignment{ID: 3, DueDate: 1100}
	for _, l := range [][]moodle.Assignment{{past, now, next}, {next, now, past}, {now, past, next}} {
		sortUrgent(l, 1000)
		if l[0].ID != 2 || l[1].ID != 1 || l[2].ID != 3 {
			t.Errorf("order %d %d %d, want 2 1 3", l[0].ID, l[1].ID, l[2].ID)
		}
	}
}
