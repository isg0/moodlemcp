// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// Quizzes in the rule make a reached admission unknown (they are not
// read), but a missed one stays missed: no quiz can make up points that
// are gone, and the user must hear it.
func TestQuizzesKeepAMissedAdmission(t *testing.T) {
	t.Parallel()
	rule := &Rule{Combined: &Min{Value: 15, Unit: Points}, ExpectedSheets: n(1), SheetQuizzes: &SheetQuizzes{AllowedMisses: 1}}
	st := Compute(rule, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(2)}})
	if st.Combined.State != Missed || st.State != Missed {
		t.Errorf("combined %s, overall %s; want both missed", st.Combined.State, st.State)
	}
}

// A group where each sheet must pass counts only its own sheets in its
// totals: the points of another group's sheets must not show up in it.
func TestEachGroupTotalsOnlyItsSheets(t *testing.T) {
	t.Parallel()
	pts := Min{Value: 1, Unit: Points}
	rule := &Rule{Groups: []Group{
		{Name: "Theory", Match: []string{"theory"}, Min: pts, Each: true},
		{Name: "Lab", Match: []string{"lab"}, Min: pts},
	}}
	st := Compute(rule, []Sheet{
		{ID: 1, Title: "Theory 1", Max: f(10), Achieved: f(7)},
		{ID: 2, Title: "Lab 1", Max: f(10), Achieved: f(3)},
	})
	if len(st.Groups) != 2 || st.Groups[0].Achieved != 7 || st.Groups[0].Lost != 3 {
		t.Errorf("each group: %+v", st.Groups)
	}
}

// A group by exercise type takes no sheet of another type by its title
// keywords: a lab sheet called "Blatt 1" is not a theory sheet. A sheet
// without a type is still matched by the keywords.
func TestTypedSheetSkipsAnotherTypesKeywords(t *testing.T) {
	t.Parallel()
	rule := &Rule{Groups: []Group{{Name: "Theory", ExerciseType: TypeTheory, Match: []string{"Blatt"}, Min: Min{Value: 1, Unit: Points}}}}
	lab := Compute(rule, []Sheet{{ID: 1, Title: "Blatt 1", Type: TypeLab, Max: f(10), Achieved: f(5)}})
	if g := lab.Sheets[0].Group; g != "" {
		t.Errorf("a lab sheet joined group %q", g)
	}
	plain := Compute(rule, []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(5)}})
	if g := plain.Sheets[0].Group; g != "Theory" {
		t.Errorf("a sheet without a type: group %q, want Theory", g)
	}
}

// A closed sheet that was never graded is "not handed in" when the rule
// has no per-sheet minimum and counts no fails; only with a per-sheet
// minimum is it a failed sheet.
func TestClosedSheetResultByRule(t *testing.T) {
	t.Parallel()
	sheets := []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Closed: true}}
	combined := Compute(&Rule{Combined: &Min{Value: 50, Unit: Percent}}, sheets)
	if got := combined.Sheets[0].Result; got != ResultNotHandedIn {
		t.Errorf("without a per-sheet minimum: %s, want %s", got, ResultNotHandedIn)
	}
	per := Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}}, sheets)
	if got := per.Sheets[0].Result; got != ResultFail {
		t.Errorf("with a per-sheet minimum: %s, want %s", got, ResultFail)
	}
}
