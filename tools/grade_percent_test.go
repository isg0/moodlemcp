// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"slices"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The percentage counts each grade from its minimum: (raw-min)/(max-min).
// An exam graded on a scale that does not start at 0 (a German 1.0 to 5.0)
// has no points to add: it is left out.
func TestGradeSummaryPercentFromTheMinimum(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 1, "itemname": "Sheet 1", "itemtype": "mod", "itemmodule": "assign", "graderaw": 8.0, "grademin": 0, "grademax": 10},
			{"id": 2, "itemname": "Quiz B", "itemtype": "mod", "itemmodule": "quiz", "graderaw": 3.0, "grademin": 1, "grademax": 5},
			{"id": 3, "itemname": "Klausur", "itemtype": "manual", "graderaw": 1.3, "grademin": 1, "grademax": 5},
			{"id": 4, "itemname": "Broken", "itemtype": "manual", "graderaw": 2.0, "grademin": 5, "grademax": 5},
			{"id": 9, "itemname": "", "itemtype": "course", "gradeformatted": "-"},
		}
	})
	v := e.ok(tools.ToolGradeSum, `{"courseId":12}`)
	c := items(v, "courses")[0]
	// (8-0 + 3-1) / (10-0 + 5-1) = 10/14
	if c["percent"] != 71.43 || c["graded"] != float64(4) {
		t.Errorf("percent %v, graded %v", c["percent"], c["graded"])
	}
	var left []string
	for _, n := range list(c["leftOut"]) {
		left = append(left, obj(n)["name"].(string))
	}
	if !slices.Equal(left, []string{"Klausur", "Broken"}) {
		t.Errorf("leftOut %v", left)
	}
	if c["points"] != float64(11) || c["maxGraded"] != float64(15) {
		t.Errorf("points %v of %v", c["points"], c["maxGraded"])
	}
}
