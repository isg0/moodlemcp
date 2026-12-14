// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// A sheet that can no longer be handed in and was not adds nothing open:
// it is lost and fails the per-sheet minimum.
func TestClosedSheetIsLostNotOpen(t *testing.T) {
	t.Parallel()
	sheets := []Sheet{
		{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(8)},
		{ID: 2, Title: "Sheet 2", Max: f(10), Closed: true},
		{ID: 3, Title: "Sheet 3", Max: f(10)},
	}
	rule := &Rule{Combined: &Min{Value: 50, Unit: Percent}, PerSheet: &Min{Value: 50, Unit: Percent}, AllowedFails: n(1),
		ExpectedSheets: n(3)}
	st := Compute(rule, sheets)
	s := st.Sheets[1]
	if !s.Closed || s.Open != 0 || s.Lost != 10 || s.Result != ResultFail || s.Graded {
		t.Errorf("closed sheet: %+v", s)
	}
	if st.Combined.Open != 10 || st.Combined.Lost != 12 || st.Combined.Achieved != 8 {
		t.Errorf("combined: %+v", st.Combined)
	}
	if st.PerSheet.Failed != 1 || st.PerSheet.Open != 1 {
		t.Errorf("per sheet: %+v", st.PerSheet)
	}
	// Two closed sheets with one allowed fail: missed.
	sheets[2].Closed = true
	if st := Compute(rule, sheets); st.State != Missed {
		t.Errorf("two closed: %s", st.State)
	}
	// A closed sheet without a known maximum leaves nothing incomplete.
	st = Compute(nil, []Sheet{{ID: 4, Title: "Sheet 4", Closed: true}})
	if st.Incomplete || st.Sheets[0].Open != 0 {
		t.Errorf("closed without maximum: %+v", st)
	}
}
