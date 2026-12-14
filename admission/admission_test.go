// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

func f(v float64) *float64 { return &v }
func n(v int) *int         { return &v }

// validGroups returns n groups that are valid on their own.
func validGroups(n int) []Group {
	gs := make([]Group, n)
	for i := range gs {
		gs[i] = Group{Name: "Group " + string(rune('A'+i)), Match: []string{"kw" + string(rune('a'+i))}, Min: Min{Value: 1, Unit: Points}}
	}
	return gs
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	one := func(g Group) []Group { return []Group{g} }
	pts := Min{Value: 1, Unit: Points}
	bad := []struct {
		name string
		rule Rule
		want string
	}{
		{"empty", Rule{}, "a rule needs at least one minimum"},
		{"unit", Rule{Combined: &Min{Value: 40, Unit: "half"}}, "combined: unit must be percent or points"},
		{"zero", Rule{Combined: &Min{Value: 0, Unit: Percent}}, "combined: the minimum must be above 0"},
		{"over 100", Rule{PerSheet: &Min{Value: 101, Unit: Percent}}, "per sheet: a percentage must be at most 100"},
		{"many points", Rule{Combined: &Min{Value: 10000, Unit: Points}}, "combined: at most 9999 points"},
		{"fails", Rule{AllowedFails: n(-1)}, "allowed fails: 0 to 60"},
		{"sheets", Rule{Combined: &pts, ExpectedSheets: n(0)}, "expected sheets: 1 to 60"},
		{"no group name", Rule{Groups: one(Group{Name: " ", Match: []string{"a"}, Min: pts})}, "group 1: a name of 1 to 60 characters"},
		{"no keywords", Rule{Groups: one(Group{Name: "A", Min: pts})}, `group "A": 1 to 8 keywords`},
		{"bad keyword", Rule{Groups: one(Group{Name: "A", Match: []string{"a\x00"}, Min: pts})}, `group "A": keywords of 1 to 40 characters`},
		{"group min", Rule{Groups: one(Group{Name: "A", Match: []string{"a"}})}, "group A: unit must be percent or points"},
		{"same groups", Rule{Groups: []Group{{Name: "A", Match: []string{"a"}, Min: pts}, {Name: "a", Match: []string{"b"}, Min: pts}}},
			`group "a": names must differ`},
		// Seven groups that are each valid: only the count is wrong.
		{"seven groups", Rule{Groups: validGroups(7)}, "at most 6 groups"},
	}
	for _, c := range bad {
		if _, err := c.rule.Normalize(); err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	if r, err := (Rule{Groups: validGroups(6)}).Normalize(); err != nil || len(r.Groups) != 6 {
		t.Errorf("six groups: %+v %v", r, err)
	}
	r, err := Parse([]byte(`{"combined":{"value":50,"unit":"percent"},"groups":[{"name":" Theory ","match":[" theo "],"min":{"value":5,"unit":"points"}}]}`))
	if err != nil || r.Groups[0].Name != "Theory" || r.Groups[0].Match[0] != "theo" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := Parse([]byte(`{`)); err == nil {
		t.Error("broken JSON parsed")
	}
}

func TestComputeNoRule(t *testing.T) {
	t.Parallel()
	st := Compute(nil, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(7)}, {ID: 2, Title: "Sheet 2", Max: f(10)},
		{Title: "Zulassung erreicht"}})
	if st.State != NoRule || st.Combined.Achieved != 7 || st.Combined.Total != 20 || st.Combined.Open != 10 || st.Combined.Lost != 3 {
		t.Fatalf("%+v", st)
	}
	if len(st.Excluded) != 1 || st.Sheets[0].Result != ResultPass || st.Sheets[1].Result != ResultOpen {
		t.Fatalf("%+v", st)
	}
}

func TestComputeCombined(t *testing.T) {
	t.Parallel()
	rule := &Rule{Combined: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(4)}
	sheets := []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(8)}, {ID: 2, Title: "Sheet 2", Max: f(10), Achieved: f(2)},
		{ID: 3, Title: "Bonus sheet", Max: f(5), Achieved: f(5)}}
	st := Compute(rule, sheets)
	// 4 expected sheets of 10 (two estimated): total 40, required 20, achieved 15 with bonus.
	if st.State != Reachable || st.Combined.Total != 40 || *st.Combined.Required != 20 || *st.Combined.Needed != 5 || !st.Estimated {
		t.Fatalf("%+v", st.Combined)
	}
	if st.Combined.Bonus != 5 || len(st.Sheets) != 5 || !st.Sheets[4].Expected {
		t.Fatalf("%+v", st.Sheets)
	}
	st = Compute(&Rule{Combined: &Min{Value: 15, Unit: Points}}, sheets)
	if st.State != Reached {
		t.Fatalf("%v", st.State)
	}
	// Falling short is missed only when no more sheets can come.
	st = Compute(&Rule{Combined: &Min{Value: 90, Unit: Percent}, ExpectedSheets: n(2)}, sheets[:2])
	if st.State != Missed {
		t.Fatalf("%v", st.State)
	}
	st = Compute(&Rule{Combined: &Min{Value: 90, Unit: Percent}}, sheets[:2])
	if st.State != Unknown {
		t.Fatalf("term open: %v", st.State)
	}
	// An open sheet without any known maximum: missed is not claimed.
	st = Compute(&Rule{Combined: &Min{Value: 19, Unit: Points}}, []Sheet{{Title: "S1", Achieved: f(1)}, {Title: "S2"}})
	if st.State != Unknown || !st.Incomplete || st.Combined.State != Unknown {
		t.Fatalf("%v %v", st.State, st.Incomplete)
	}
	st = Compute(&Rule{Combined: &Min{Value: 50, Unit: Percent}}, []Sheet{{Title: "S1"}})
	if st.Combined.State != Unknown || st.State != Unknown {
		t.Fatalf("%+v", st)
	}
}

func TestComputePerSheetAndGroups(t *testing.T) {
	t.Parallel()
	rule := &Rule{PerSheet: &Min{Value: 50, Unit: Percent}, AllowedFails: n(1),
		Groups: []Group{{Name: "Programming", Match: []string{"prog"}, Min: Min{Value: 5, Unit: Points}}}}
	sheets := []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(4)}, {ID: 2, Title: "Prog sheet", Max: f(10), Achieved: f(6)},
		{ID: 3, Title: "Sheet 3", Max: f(10)}}
	st := Compute(rule, sheets)
	if st.PerSheet == nil || st.PerSheet.Failed != 1 || st.PerSheet.Passed != 1 || st.PerSheet.Open != 1 || st.PerSheet.State != Reachable {
		t.Fatalf("%+v", st.PerSheet)
	}
	if len(st.Groups) != 1 || st.Groups[0].State != Reached || st.Sheets[1].Group != "Programming" {
		t.Fatalf("%+v", st.Groups)
	}
	if st.State != Reachable {
		t.Fatalf("%v", st.State)
	}
	sheets[2].Achieved = f(1)
	if st := Compute(rule, sheets); st.PerSheet.State != Missed || st.State != Missed {
		t.Fatalf("%+v", st.PerSheet)
	}
	// Per-sheet minimum in points without a maximum, and fails counted as zero points.
	st = Compute(&Rule{PerSheet: &Min{Value: 3, Unit: Points}}, []Sheet{{Title: "A", Achieved: f(3)}, {Title: "B", Achieved: f(2)}})
	if st.Sheets[0].Result != ResultPass || st.Sheets[1].Result != ResultFail {
		t.Fatalf("%+v", st.Sheets)
	}
	st = Compute(&Rule{AllowedFails: n(0)}, []Sheet{{Title: "A", Max: f(5), Achieved: f(0)}})
	if st.Sheets[0].Result != ResultFail || st.State != Missed {
		t.Fatalf("%+v", st)
	}
	st = Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(1)}, []Sheet{{Title: "A", Max: f(2), Achieved: f(1)}})
	if st.Sheets[0].Result != ResultPass || st.State != Reached {
		t.Fatalf("%+v", st)
	}
	// While more sheets can come, the per-sheet rule is not reached yet.
	st = Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}}, []Sheet{{Title: "A", Max: f(2), Achieved: f(1)}})
	if st.State != Reachable {
		t.Fatalf("term open: %v", st.State)
	}
	if !IsTracker("Übungsschein erreicht") || IsTracker("Sheet 1") || !IsBonus("Bonus: extra") || IsBonus("Sheet") {
		t.Error("tracker or bonus")
	}
	if st := Compute(&Rule{Combined: &Min{Value: 1, Unit: Points}}, nil); st.State != Unknown {
		t.Errorf("no sheets, more can come: %v", st.State)
	}
	if overall(nil) != Unknown {
		t.Error("overall of nothing")
	}
}

// Ported from the host app c64b397: numbered sheets are sheets with points,
// a sheet with a bonus task is no bonus sheet.
func TestIsTrackerAndBonus(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]bool{
		"Übungsschein erreicht":               true,
		"Zulassung":                           true,
		"Vorrechnen":                          true,
		"Anmeldung zur Übung":                 true,
		"Übungsblatt 4 (zulassungsrelevant)":  false,
		"Sheet 7: Image Registration":         false,
		"Blatt 3: Admission control":          false,
		"Blatt 3":                             false,
		"Exercise 2":                          false,
		"Übungsblatt Nr. 5 – Zulassungsblatt": false,
	} {
		if got := IsTracker(title); got != want {
			t.Errorf("IsTracker(%q) = %v", title, got)
		}
	}
	for title, want := range map[string]bool{
		"Bonusblatt":                         true,
		"Blatt 13 (Bonus)":                   true,
		"Bonus exercise sheet":               true,
		"Zusatzblatt - Bonus":                true,
		"Blatt 3 mit Bonusaufgabe":           false,
		"Sheet 4 (incl. bonus exercise)":     false,
		"Übungsblatt 2 und eine Bonusfrage":  false,
		"Blatt 1":                            false,
		"Abonnement":                         false,
		"Sheet 5 with a bonus task included": false,
	} {
		if got := IsBonus(title); got != want {
			t.Errorf("IsBonus(%q) = %v", title, got)
		}
	}
}

// Honest states while sheets can still come (the host app c64b397).
func TestComputeWhileSheetsCanCome(t *testing.T) {
	t.Parallel()
	graded := []Sheet{{ID: 1, Title: "Blatt 1", Max: f(20), Achieved: f(15)}, {ID: 2, Title: "Blatt 2", Max: f(20), Achieved: f(5)},
		{ID: 3, Title: "Blatt 3", Max: f(20), Achieved: f(10)}}
	pct := func(v float64) *Min { return &Min{Value: v, Unit: Percent} }
	pts := func(v float64) *Min { return &Min{Value: v, Unit: Points} }
	for _, c := range []struct {
		name string
		rule Rule
		want State
	}{
		{"percent reached, term open", Rule{Combined: pct(50)}, Reachable},
		{"percent reached, term known", Rule{Combined: pct(50), ExpectedSheets: n(3)}, Reached},
		{"points short, term open", Rule{Combined: pts(50)}, Unknown},
		{"points short, term known", Rule{Combined: pts(50), ExpectedSheets: n(3)}, Missed},
		{"points reached, term open", Rule{Combined: pts(30)}, Reached},
		{"points with a sheet still to come", Rule{Combined: pts(50), ExpectedSheets: n(4)}, Reachable},
		{"fails allowed, term open", Rule{PerSheet: pct(50), AllowedFails: n(3)}, Reachable},
		{"fails allowed, term known", Rule{PerSheet: pct(50), AllowedFails: n(3), ExpectedSheets: n(3)}, Reached},
		{"group with sheets still to come", Rule{Groups: []Group{{Name: "P", Match: []string{"blatt"}, Min: *pts(60)}}, ExpectedSheets: n(6)}, Unknown},
		{"group, term known", Rule{Groups: []Group{{Name: "P", Match: []string{"blatt"}, Min: *pct(50)}}, ExpectedSheets: n(3)}, Reached},
	} {
		if st := Compute(&c.rule, graded); st.State != c.want {
			t.Errorf("%s: %s, want %s (%+v)", c.name, st.State, c.want, st.Combined)
		}
	}
	// The state compares against the required points as shown.
	st := Compute(&Rule{Combined: pct(33.333), ExpectedSheets: n(1)}, []Sheet{{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(3.33)}})
	if st.State != Reached || *st.Combined.Required != 3.33 || *st.Combined.Needed != 0 {
		t.Errorf("rounded threshold: %s %+v", st.State, st.Combined)
	}
}

// The grade-item name rules of the host app's web/src/lib/moodle/module.ts.
func TestGradeItemRole(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"Übungsbonus":         RoleBonus,
		"Klausurbonus":        RoleBonus,
		"Bonuspunkte":         RoleBonus,
		"Klausur":             RoleExam,
		"Modulprüfung":        RoleExam,
		"Pruefung Analysis":   RoleExam,
		"Final exam":          RoleExam,
		"Exams":               RoleExam,
		"Examen":              RoleExam,
		"Example sheet":       "",
		"Examination rules":   "",
		"Probeklausur":        "",
		"Altklausur 2024":     "",
		"Mock exam":           "",
		"Practice exam":       "",
		"Sample exam":         "",
		"Exam prep":           "",
		"Klausurzulassung":    "",
		"Prüfungsvorleistung": "",
		"Klausuranmeldung":    "",
		"Klausureinsicht":     "",
		"Klausurvorbereitung": "",
		"Übungsklausur":       "",
		"Prüfungsblatt 3":     "",
		"Exam quiz":           "",
		"Exam admission":      "",
		"Exam registration":   "",
		"Übungsblatt 1":       "",
		"Sheet 4":             "",
	} {
		if got := GradeItemRole(name); got != want {
			t.Errorf("GradeItemRole(%q) = %q, want %q", name, got, want)
		}
	}
}

// The exam is no exercise sheet: it is left out like a tracker.
func TestComputeLeavesOutTheExam(t *testing.T) {
	t.Parallel()
	st := Compute(&Rule{Combined: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(2)}, []Sheet{
		{ID: 1, Title: "Blatt 1", Max: f(10), Achieved: f(6)}, {ID: 2, Title: "Blatt 2", Max: f(10), Achieved: f(5)},
		{ID: 3, Title: "Klausur", Max: f(60), Achieved: f(20)}, {ID: 4, Title: "Probeklausur", Max: f(10), Achieved: f(2)},
	})
	if len(st.Excluded) != 1 || st.Excluded[0] != "Klausur" || st.Combined.Total != 30 || st.Combined.Achieved != 13 {
		t.Errorf("excluded %v, combined %+v", st.Excluded, st.Combined)
	}
}

// A hidden grade is neither open nor lost: the sheet shows hidden and the
// admission cannot be called missed while it is unknown.
func TestHiddenSheetIsNotOpen(t *testing.T) {
	t.Parallel()
	rule := &Rule{Combined: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(2)}
	st := Compute(rule, []Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(2)}, {ID: 2, Title: "Sheet 2", Max: f(10), Hidden: true}})
	if st.Sheets[1].Result != ResultHidden || st.Combined.Open != 0 || st.Combined.State != Unknown || st.State != Unknown {
		t.Fatalf("hidden sheet: %+v %+v", st.Sheets[1], st.Combined)
	}
	per := Compute(&Rule{PerSheet: &Min{Value: 5, Unit: Points}, AllowedFails: n(0), ExpectedSheets: n(2)},
		[]Sheet{{ID: 1, Title: "Sheet 1", Max: f(10), Achieved: f(6)}, {ID: 2, Title: "Sheet 2", Max: f(10), Hidden: true}})
	if ps := per.PerSheet; ps.Unknown != 1 || ps.Open != 0 || ps.State != Unknown {
		t.Fatalf("per sheet with a hidden grade: %+v", ps)
	}
}

// A graded sheet without a known maximum cannot pass a percent minimum.
func TestNoMaximumDoesNotPassAPercentMinimum(t *testing.T) {
	t.Parallel()
	st := Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}, ExpectedSheets: n(1)},
		[]Sheet{{ID: 1, Title: "Sheet 1", Achieved: f(1)}})
	if st.Sheets[0].Result != ResultUnknown || st.PerSheet.Passed != 0 || st.PerSheet.State != Unknown || st.State != Unknown {
		t.Fatalf("no maximum: %+v %+v", st.Sheets[0], st.PerSheet)
	}
	// In points it still can.
	st = Compute(&Rule{PerSheet: &Min{Value: 1, Unit: Points}, ExpectedSheets: n(1)}, []Sheet{{ID: 1, Title: "Sheet 1", Achieved: f(1)}})
	if st.Sheets[0].Result != ResultPass || st.State != Reached {
		t.Fatalf("points: %+v %v", st.Sheets[0], st.State)
	}
}
