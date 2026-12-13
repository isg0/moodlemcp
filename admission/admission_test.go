// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

func f(v float64) *float64 { return &v }
func n(v int) *int         { return &v }

func TestNormalize(t *testing.T) {
	bad := map[string]Rule{
		"empty":         {},
		"unit":          {Combined: &Min{Value: 40, Unit: "half"}},
		"zero":          {Combined: &Min{Value: 0, Unit: Percent}},
		"over 100":      {PerSheet: &Min{Value: 101, Unit: Percent}},
		"many points":   {Combined: &Min{Value: 10000, Unit: Points}},
		"fails":         {AllowedFails: n(-1)},
		"sheets":        {Combined: &Min{Value: 1, Unit: Points}, ExpectedSheets: n(0)},
		"no group name": {Groups: []Group{{Name: " ", Match: []string{"a"}, Min: Min{Value: 1, Unit: Points}}}},
		"no keywords":   {Groups: []Group{{Name: "A", Min: Min{Value: 1, Unit: Points}}}},
		"bad keyword":   {Groups: []Group{{Name: "A", Match: []string{"a\x00"}, Min: Min{Value: 1, Unit: Points}}}},
		"group min":     {Groups: []Group{{Name: "A", Match: []string{"a"}}}},
		"same groups": {Groups: []Group{{Name: "A", Match: []string{"a"}, Min: Min{Value: 1, Unit: Points}},
			{Name: "a", Match: []string{"b"}, Min: Min{Value: 1, Unit: Points}}}},
		"seven groups": {Groups: make([]Group, 7)},
	}
	for name, r := range bad {
		if _, err := r.Normalize(); err == nil {
			t.Errorf("%s: no error", name)
		}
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
	st = Compute(&Rule{Combined: &Min{Value: 90, Unit: Percent}}, sheets[:2])
	if st.State != Missed {
		t.Fatalf("%v", st.State)
	}
	// An open sheet without any known maximum: missed is not claimed.
	st = Compute(&Rule{Combined: &Min{Value: 19, Unit: Points}}, []Sheet{{Title: "S1", Achieved: f(1)}, {Title: "S2"}})
	if st.State != Unknown || !st.Incomplete || st.Combined.State != Missed {
		t.Fatalf("%v %v", st.State, st.Incomplete)
	}
	st = Compute(&Rule{Combined: &Min{Value: 50, Unit: Percent}}, []Sheet{{Title: "S1"}})
	if st.Combined.State != Unknown || st.State != Unknown {
		t.Fatalf("%+v", st)
	}
}

func TestComputePerSheetAndGroups(t *testing.T) {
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
	st = Compute(&Rule{PerSheet: &Min{Value: 50, Unit: Percent}}, []Sheet{{Title: "A", Achieved: f(1)}})
	if st.Sheets[0].Result != ResultPass || st.State != Reached {
		t.Fatalf("%+v", st)
	}
	if !IsTracker("Übungsschein erreicht") || IsTracker("Sheet 1") || !IsBonus("Bonus: extra") || IsBonus("Sheet") {
		t.Error("tracker or bonus")
	}
	if st := Compute(&Rule{Combined: &Min{Value: 1, Unit: Points}}, nil); st.State != Missed {
		t.Errorf("no sheets: %v", st.State)
	}
	if overall(nil) != Unknown {
		t.Error("overall of nothing")
	}
}
