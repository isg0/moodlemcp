// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// The sheet and task a title names when each task is its own assignment.
func TestSheetTask(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]struct {
		n     int
		label string
	}{
		"Blatt 3, Aufgabe 2":                    {3, "2"},
		"Abgabe Blatt 4, Aufgabe 4 (a) und (b)": {4, "4ab"},
		"Übungsblatt 5 Aufgabe 1":               {5, "1"},
		"Sheet 2 task 3":                        {2, "3"},
		"Aufgabe 3.2":                           {3, "2"},
		"Abgabe Aufgabe 4.1 (b)":                {4, "1b"},
		"Blatt 3":                               {0, ""},
		"Übungsblatt 5: Objektorientierung":     {0, ""},
		"Aufgabe 2":                             {0, ""},
	} {
		n, label, ok := SheetTask(title)
		if n != want.n || label != want.label || ok != (want.n > 0) {
			t.Errorf("%q: %d %q %v, want %d %q", title, n, label, ok, want.n, want.label)
		}
	}
}

// A partly graded sheet passes once its points so far reach the per-sheet
// minimum, fails only when its open tasks can no longer reach it, and is
// open until then; its open tasks count as open points.
func TestPartlyGradedSheet(t *testing.T) {
	t.Parallel()
	rule := &Rule{PerSheet: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(1)}
	part := func(got, pending float64) []Sheet {
		return []Sheet{{ID: 1, Title: "Sheet 3", Max: f(20), Achieved: f(got), Partial: true, Pending: pending}}
	}
	for _, c := range []struct {
		got, pending float64
		want         string
		open         float64
	}{
		{10, 10, ResultPass, 10},
		{4, 10, ResultOpen, 10},
		{2, 5, ResultFail, 5},
	} {
		st := Compute(rule, part(c.got, c.pending))
		s := st.Sheets[0]
		if s.Result != c.want || !s.Partial || s.Graded || s.Open != c.open {
			t.Errorf("%v of %v open: %+v", c.got, c.pending, s)
		}
	}
	st := Compute(&Rule{Combined: &Min{Value: 15, Unit: Points}, ExpectedSheets: n(1)}, part(10, 10))
	if st.Combined.Open != 10 || st.Combined.Achieved != 10 || st.Combined.State != Reachable || st.Incomplete {
		t.Errorf("combined: %+v", st.Combined)
	}
}

// The internal edges of a partly graded sheet: a bonus sheet adds and
// loses nothing, an estimated maximum loses nothing, a minimum in points
// is the requirement, and without a minimum a sheet with points passes.
func TestPartialEdges(t *testing.T) {
	t.Parallel()
	f := func(v float64) *float64 { return &v }
	if o, l := partialOpenLost(SheetStatus{Bonus: true}, 5); o != 0 || l != 0 {
		t.Errorf("bonus: %v %v", o, l)
	}
	if o, l := partialOpenLost(SheetStatus{Max: f(10), Achieved: f(2), Estimated: true}, 4); o != 4 || l != 0 {
		t.Errorf("estimated: %v %v", o, l)
	}
	if got := partialResult(&SheetStatus{Achieved: f(6)}, &Min{Value: 5, Unit: Points}, false); got != ResultPass {
		t.Errorf("points minimum: %s", got)
	}
	if got := partialResult(&SheetStatus{Achieved: f(1)}, nil, true); got != ResultPass {
		t.Errorf("no minimum: %s", got)
	}
	if got := labelOf("(a)"); got != "" {
		t.Errorf("label without a number: %q", got)
	}
	if groupNamed([]Group{{Name: "A"}}, "B") != nil || groupNamed(nil, "") != nil {
		t.Error("groupNamed found a group that is not there")
	}
	sheets := []SheetStatus{{Group: "B", Result: ResultFail}, {Group: "A", Bonus: true, Result: ResultFail}, {Group: "A", Result: ResultPass}}
	if got := eachState(sheets, "A", false); got != Reached {
		t.Errorf("each: %s", got)
	}
}
