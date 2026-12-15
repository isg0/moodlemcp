// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import (
	"strings"
	"testing"
)

// Every limit of a rule takes its own maximum (and allowedFails its
// minimum 0, expectedSheets 1); one past it is refused.
func TestNormalizeAcceptsEachLimit(t *testing.T) {
	t.Parallel()
	pts := Min{Value: 1, Unit: Points}
	keywords := func(k int) []string {
		out := make([]string, k)
		for i := range out {
			out[i] = "kw" + string(rune('a'+i))
		}
		return out
	}
	for _, c := range []struct {
		name     string
		rule     Rule
		accepted bool
	}{
		{"100 percent", Rule{Combined: &Min{Value: 100, Unit: Percent}}, true},
		{"100.5 percent", Rule{Combined: &Min{Value: 100.5, Unit: Percent}}, false},
		{"9999 points", Rule{PerSheet: &Min{Value: 9999, Unit: Points}}, true},
		{"10000 points", Rule{PerSheet: &Min{Value: 10000, Unit: Points}}, false},
		{"no sheet may fail", Rule{AllowedFails: n(0)}, true},
		{"60 may fail", Rule{AllowedFails: n(MaxSheets)}, true},
		{"61 may fail", Rule{AllowedFails: n(MaxSheets + 1)}, false},
		{"one sheet", Rule{Combined: &pts, ExpectedSheets: n(1)}, true},
		{"60 sheets", Rule{Combined: &pts, ExpectedSheets: n(MaxSheets)}, true},
		{"61 sheets", Rule{Combined: &pts, ExpectedSheets: n(MaxSheets + 1)}, false},
		{"name of 60", Rule{Groups: []Group{{Name: strings.Repeat("N", 60), Match: []string{"a"}, Min: pts}}}, true},
		{"name of 61", Rule{Groups: []Group{{Name: strings.Repeat("N", 61), Match: []string{"a"}, Min: pts}}}, false},
		{"8 keywords", Rule{Groups: []Group{{Name: "A", Match: keywords(8), Min: pts}}}, true},
		{"9 keywords", Rule{Groups: []Group{{Name: "A", Match: keywords(9), Min: pts}}}, false},
		{"keyword of 40", Rule{Groups: []Group{{Name: "A", Match: []string{strings.Repeat("k", 40)}, Min: pts}}}, true},
		{"keyword of 41", Rule{Groups: []Group{{Name: "A", Match: []string{strings.Repeat("k", 41)}, Min: pts}}}, false},
	} {
		r, err := c.rule.Normalize()
		if (err == nil) != c.accepted {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.accepted && (r.AllowedFails == nil) != (c.rule.AllowedFails == nil) {
			t.Errorf("%s: allowedFails lost: %+v", c.name, r)
		}
	}
}

// With one fail allowed, a failed sheet and an open one are not reached
// yet: the open sheet may fail too.
func TestOpenSheetKeepsAllowedFailsReachable(t *testing.T) {
	t.Parallel()
	rule := &Rule{PerSheet: &Min{Value: 50, Unit: Percent}, AllowedFails: n(1), ExpectedSheets: n(2)}
	st := Compute(rule, []Sheet{{Title: "Sheet 1", Max: f(10), Achieved: f(0)}, {Title: "Sheet 2", Max: f(10)}})
	if st.PerSheet == nil || st.PerSheet.Failed != 1 || st.PerSheet.Open != 1 || st.PerSheet.State != Reachable {
		t.Fatalf("%+v", st.PerSheet)
	}
	if st.State != Reachable {
		t.Errorf("state %v", st.State)
	}
}

// A sheet with maximum 0 does not pull down the maximum estimated for a
// sheet without one.
func TestZeroMaximumStaysOutOfTheEstimate(t *testing.T) {
	t.Parallel()
	st := Compute(&Rule{Combined: &Min{Value: 50, Unit: Percent}}, []Sheet{
		{Title: "Sheet 1", Max: f(10), Achieved: f(5)},
		{Title: "Sheet 2", Max: f(0), Achieved: f(0)},
		{Title: "Sheet 3"},
	})
	s := st.Sheets[2]
	if s.Max == nil || *s.Max != 10 || !s.Estimated {
		t.Errorf("estimated maximum %+v", s)
	}
}
