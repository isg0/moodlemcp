// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package admission

import "testing"

// The limits on quizzes that may be missed and on the courses of a group
// include their maximum: a rule that names exactly 60 missable quizzes or
// exactly 20 courses is accepted, one more is refused. An off-by-one
// would refuse a valid rule the user wrote down from the course page.
func TestNormalizeAcceptsQuizAndCourseLimits(t *testing.T) {
	t.Parallel()
	courses := func(k int) []int64 {
		out := make([]int64, k)
		for i := range out {
			out[i] = int64(i + 1)
		}
		return out
	}
	pts := Min{Value: 1, Unit: Points}
	for _, c := range []struct {
		name     string
		rule     Rule
		accepted bool
	}{
		{"60 quizzes may be missed", Rule{SheetQuizzes: &SheetQuizzes{AllowedMisses: MaxSheets}}, true},
		{"61 quizzes may be missed", Rule{SheetQuizzes: &SheetQuizzes{AllowedMisses: MaxSheets + 1}}, false},
		{"20 courses", Rule{Groups: []Group{{Name: "A", Courses: courses(20), Min: pts}}}, true},
		{"21 courses", Rule{Groups: []Group{{Name: "A", Courses: courses(21), Min: pts}}}, false},
	} {
		if _, err := c.rule.Normalize(); (err == nil) != c.accepted {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
