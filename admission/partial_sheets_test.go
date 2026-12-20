// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// A partly graded sheet with a known maximum can still add its ungraded
// tasks, at most what the maximum leaves, and has lost the rest. These
// numbers are the sheet's open and lost points in the answer; a wrong
// sign would promise points the sheet no longer has.
func TestPartialOpenLostWithAKnownMaximum(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name               string
		max, got, pending  float64
		wantOpen, wantLost float64
	}{
		// 10 - 6 leaves 4: the pending 6 are capped to it, nothing lost.
		{"pending over what is left", 10, 6, 6, 4, 0},
		// 10 - 3 leaves 7, 4 still pending: the other 3 are lost.
		{"pending under what is left", 10, 3, 4, 4, 3},
	} {
		o, l := partialOpenLost(SheetStatus{Max: f(c.max), Achieved: f(c.got)}, c.pending)
		if o != c.wantOpen || l != c.wantLost {
			t.Errorf("%s: open %v lost %v, want %v %v", c.name, o, l, c.wantOpen, c.wantLost)
		}
	}
}

// A partly graded sheet stays open while it can neither be called passed
// nor failed: a percent minimum against an estimated maximum cannot be
// checked, a sheet with no points yet may still get some, and a sheet
// whose open tasks reach the minimum exactly can still pass.
func TestPartialSheetStaysOpenUntilDecided(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		s      SheetStatus
		per    *Min
		counts bool
	}{
		{"percent of an estimated maximum", SheetStatus{Achieved: f(6), Required: f(5), Estimated: true}, &Min{Value: 50, Unit: Percent}, false},
		{"no points yet, no minimum", SheetStatus{Achieved: f(0)}, nil, true},
		{"open tasks reach the minimum exactly", SheetStatus{Achieved: f(2), Open: 3}, &Min{Value: 5, Unit: Points}, false},
	} {
		if got := partialResult(&c.s, c.per, c.counts); got != ResultOpen {
			t.Errorf("%s: %s, want %s", c.name, got, ResultOpen)
		}
	}
}

// Sheet 0 is no sheet: a title like "Blatt 0, Aufgabe 1" or "Aufgabe
// 0.1" is not read as a task of a sheet, so it never joins a numbered
// sheet's points.
func TestSheetTaskRefusesSheetZero(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"Blatt 0, Aufgabe 1", "Aufgabe 0.1"} {
		if _, _, ok := SheetTask(title); ok {
			t.Errorf("%q read as a task of a sheet", title)
		}
	}
	if sheet, label, ok := SheetTask("Aufgabe 1.2"); !ok || sheet != 1 || label != "2" {
		t.Errorf("Aufgabe 1.2: %d %q %v", sheet, label, ok)
	}
}
