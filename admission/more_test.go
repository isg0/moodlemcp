// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"slices"
	"testing"
)

// Sheets the rule expects but that are not published yet count with an
// estimated maximum: the combined minimum is not missed on an estimate.
func TestCombinedWithPlaceholdersIsNotMissed(t *testing.T) {
	t.Parallel()
	graded := []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(2)}, {ID: 2, Title: "Blatt 2", Max: f(10), Achieved: f(2)}}
	// 4 points so far, 20 estimated still open: 30 points look out of reach.
	st := Compute(&Rule{Combined: &Min{Value: 30, Unit: Points}, ExpectedSheets: n(4)}, graded)
	if st.Combined.State != Unknown || st.State != Unknown {
		t.Errorf("combined %s, state %s, want unknown", st.Combined.State, st.State)
	}
	// Once every expected sheet is published, the same shortfall is missed.
	all := append(slices.Clone(graded), Sheet{ID: 3, Title: "Blatt 3", Max: f(10)}, Sheet{ID: 4, Title: "Blatt 4", Max: f(10)})
	if st := Compute(&Rule{Combined: &Min{Value: 30, Unit: Points}, ExpectedSheets: n(4)}, all); st.State != Missed {
		t.Errorf("all published: %s, want missed", st.State)
	}
}

// A numbered sheet is a sheet even when its title names the exam, and
// "set" counts only as a word of its own.
func TestNumberedSheetIsNoExam(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]bool{
		"Homework 3: Exam questions": false,
		"Blatt 5: Klausuraufgaben":   false,
		"Exam exercise":              false,
		"Assignment: exam topics":    false,
		"Klausur":                    true,
		"Final exam":                 true,
	} {
		if got := IsExam(title); got != want {
			t.Errorf("IsExam(%q) = %v", title, got)
		}
	}
	for title, want := range map[string]bool{
		"Dataset 3 admission":              true, // a tracker word, and "Dataset 3" is no numbered sheet
		"Problem set 3: admission control": false,
		"Set 2 Zulassung":                  false,
	} {
		if got := IsTracker(title); got != want {
			t.Errorf("IsTracker(%q) = %v", title, got)
		}
	}
}

// A compound ending in bonus is a bonus sheet and a bonus grade item
// alike; a sheet with a bonus task is neither.
func TestBonusAlignsWithItemRole(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]bool{
		"Übungsbonus":              true,
		"Klausurbonus":             true,
		"Bonuspunkte":              true,
		"Blatt 3 mit Bonusaufgabe": false,
		"Abonnement":               false,
	} {
		if got := IsBonus(title); got != want {
			t.Errorf("IsBonus(%q) = %v", title, got)
		}
		if got := GradeItemRole(title) == RoleBonus; got != want {
			t.Errorf("GradeItemRole(%q) bonus = %v", title, got)
		}
	}
}

// A group whose keywords match no sheet is unknown, with a note, not
// missed.
func TestGroupWithoutSheetsIsUnknown(t *testing.T) {
	t.Parallel()
	sheets := []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(8)}}
	rule := &Rule{ExpectedSheets: n(1), Groups: []Group{{Name: "Programming", Match: []string{"programm"}, Min: Min{Value: 5, Unit: Points}}}}
	st := Compute(rule, sheets)
	if len(st.Groups) != 1 || st.Groups[0].State != Unknown || st.Groups[0].Note == "" || st.State != Unknown {
		t.Errorf("groups %+v, state %s", st.Groups, st.State)
	}
}

// A graded sheet whose maximum is only an estimate has no definite
// result against a percent minimum; against points it has.
func TestEstimatedMaxGivesUnknownResult(t *testing.T) {
	t.Parallel()
	sheets := []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(8)}, {ID: 2, Title: "Blatt 2", Achieved: f(4)}}
	st := Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(2)}, sheets)
	if r := st.Sheets[1].Result; r != ResultUnknown || !st.Sheets[1].Estimated {
		t.Errorf("percent: %s %+v", r, st.Sheets[1])
	}
	st = Compute(&Rule{PerSheet: &Min{Value: 5, Unit: Points}, ExpectedSheets: n(2)}, sheets)
	if r := st.Sheets[1].Result; r != ResultFail {
		t.Errorf("points: %s", r)
	}
}

// A sheet graded on a scale adds no points; its result is unknown.
func TestScaleSheetIsUnknown(t *testing.T) {
	t.Parallel()
	sheets := []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(8)}, {ID: 2, Title: "Blatt 2", Max: f(2), Achieved: f(1), Scale: true}}
	st := Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}, AllowedFails: n(0), ExpectedSheets: n(2)}, sheets)
	s := st.Sheets[1]
	if s.Result != ResultUnknown || !s.Scale || s.Max != nil || s.Achieved != nil || s.Open != 0 || s.Lost != 0 {
		t.Errorf("scale sheet: %+v", s)
	}
	if st.Combined.Total != 10 || st.Combined.Achieved != 8 || !st.Incomplete || st.PerSheet.Unknown != 1 || st.State != Unknown {
		t.Errorf("combined %+v, per sheet %+v, state %s", st.Combined, st.PerSheet, st.State)
	}
}
