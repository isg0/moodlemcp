// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/moodle"
)

// task is a row of sheet 3 with a maximum of 10 points.
func task(id, due int64, achieved *float64) sheetRow {
	return sheetRow{admission.Sheet{ID: id, Title: "Blatt 3, Aufgabe " + strconv.FormatInt(id, 10), CourseID: 12, Max: f64(10), Achieved: achieved}, due}
}

// Three tasks make one sheet: due when the first task with a date is due.
func TestGroupTasksEarliestDueDate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		dues [3]int64
		want int64
	}{
		"the last":        {[3]int64{300, 200, 100}, 100},
		"the middle":      {[3]int64{300, 100, 200}, 100},
		"one without":     {[3]int64{100, 0, 200}, 100},
		"first without":   {[3]int64{0, 200, 100}, 100},
		"none with a due": {[3]int64{0, 0, 0}, 0},
	} {
		dues := map[int64]*stamp{}
		var rows []sheetRow
		for i, due := range c.dues {
			id := int64(i + 1)
			rows = append(rows, task(id, due, f64(5)))
			dues[id] = minuteAt(due, time.UTC)
		}
		got := groupTasks(rows, dues)
		if len(got) != 1 || got[0].s.Title != "Sheet 3" || len(got[0].s.Tasks) != 3 {
			t.Errorf("%s: %+v, want one sheet of three tasks", name, got)
			continue
		}
		if got[0].due != c.want || (c.want > 0) != (dues[got[0].s.ID] != nil) || c.want > 0 && dues[got[0].s.ID].Unix() != c.want {
			t.Errorf("%s: due %d (%v), want %d", name, got[0].due, dues[got[0].s.ID], c.want)
		}
	}
}

// A sheet of tasks has points only from graded ones: all graded, their
// sum; some, the sum so far as partial; none, or only hidden grades, no
// points at all, not 0.
func TestGroupTasksPoints(t *testing.T) {
	t.Parallel()
	hidden := func(id int64) sheetRow {
		r := task(id, 0, nil)
		r.s.Hidden = true
		return r
	}
	for name, c := range map[string]struct {
		rows    []sheetRow
		want    *float64
		partial bool
	}{
		"all graded":  {[]sheetRow{task(1, 0, f64(4)), task(2, 0, f64(5))}, f64(9), false},
		"some graded": {[]sheetRow{task(1, 0, f64(4)), task(2, 0, nil), task(3, 0, nil)}, f64(4), true},
		"none graded": {[]sheetRow{task(1, 0, nil), task(2, 0, nil)}, nil, false},
		"all hidden":  {[]sheetRow{hidden(1), hidden(2)}, nil, false},
	} {
		got := groupTasks(c.rows, map[int64]*stamp{})
		if len(got) != 1 {
			t.Errorf("%s: %d sheets", name, len(got))
			continue
		}
		s := got[0].s
		if (s.Achieved == nil) != (c.want == nil) || c.want != nil && *s.Achieved != *c.want || s.Partial != c.partial {
			t.Errorf("%s: achieved %v, partial %v", name, s.Achieved, s.Partial)
		}
	}
}

// An assignment without points (grade 0) gives its sheet no maximum.
func TestSheetOfAnAssignmentWithoutPoints(t *testing.T) {
	t.Parallel()
	items := []moodle.GradeItem{{ID: 1, ItemName: "Ungraded", ItemType: "mod", ItemModule: "assign", ItemInstance: 65}}
	got := sheetsByTitle(items, map[int64]moodle.Assignment{65: {ID: 65, Course: 12, Name: "Ungraded"}}, false)
	if s, ok := got["Ungraded"]; !ok || s.Max != nil {
		t.Errorf("sheet %+v (there: %v), want no maximum", s, ok)
	}
}

// Without a rule the summary says so, and speaks of lost points only
// when there are any.
func TestAdmissionSummaryWithoutARule(t *testing.T) {
	t.Parallel()
	for closed, want := range map[bool]bool{true: true, false: false} {
		s := admissionSummary(admission.Status{Sheets: []admission.SheetStatus{{Closed: closed}}}, false)
		if !strings.Contains(s, "no admission rule known.") || strings.Contains(s, "ignore the lost points") != want {
			t.Errorf("closed %v: %q", closed, s)
		}
	}
}
