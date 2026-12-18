// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A course whose user report hides the range column: Moodle sends no
// grademin, grademax or rangeformatted. The maximum of an assignment or a
// quiz then comes from the activity itself; an item with no maximum
// anywhere is left out with its reason. A course total that is no number
// (a Yes/No display) is not a total.
func TestGradeSummaryWithoutRangeColumn(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 1, "itemname": "Sheet 1", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 61, "cmid": 504,
				"graderaw": 7.5, "gradeformatted": "7,50"},
			{"id": 2, "itemname": "Sheet 2", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 62, "cmid": 506,
				"graderaw": 4.0, "gradeformatted": "4,00"},
			{"id": 3, "itemname": "Quiz 1", "itemtype": "mod", "itemmodule": "quiz", "iteminstance": 71, "cmid": 505,
				"graderaw": 6.0, "gradeformatted": "6,00"},
			{"id": 4, "itemname": "Bonus", "itemtype": "manual", "graderaw": 1.0, "gradeformatted": "1,00"},
			{"id": 9, "itemname": "", "itemtype": "course", "gradeformatted": "No"},
		}
	})
	v := e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`)
	c := items(v, "courses")[0]
	if c["points"] != 17.5 || c["maxGraded"] != float64(30) || c["maxAll"] != float64(30) || c["percent"] != 58.33 {
		t.Errorf("points %v of %v (all %v), percent %v", c["points"], c["maxGraded"], c["maxAll"], c["percent"])
	}
	left := list(c["leftOut"])
	if len(left) != 1 || obj(left[0])["name"] != "Bonus" || obj(left[0])["reason"] != "no maximum shown by the course" {
		t.Errorf("leftOut %v", left)
	}
	if c["total"] != nil || c["totalText"] != "No" {
		t.Errorf("total %v, totalText %v", c["total"], c["totalText"])
	}
	for _, l := range items(c, "lines") {
		if l["name"] == "Quiz 1" && l["max"] != float64(10) {
			t.Errorf("quiz line max %v", l["max"])
		}
	}
	e.conforms(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`)
}
