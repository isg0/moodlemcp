// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// Sheets left out by their title are counted and named in a note in the
// concise answer too, so a real sheet the title rule drops is not lost
// without a word.
func TestAdmissionConciseCountsExcludedSheets(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo],
			map[string]any{"id": 40, "itemname": "Zulassung erreicht", "itemtype": "mod", "itemmodule": "assign", "graderaw": 1.0, "grademax": 1},
			map[string]any{"id": 41, "itemname": "Klausur", "itemtype": "mod", "itemmodule": "assign", "grademax": 100})
	})
	c := items(e.ok(tools.ToolAdmission, `{"courseId":12}`), "courses")[0]
	if c["excludedCount"] != float64(2) || c["excluded"] != nil {
		t.Errorf("concise: excludedCount %v, excluded %v", c["excludedCount"], c["excluded"])
	}
	if note, _ := c["note"].(string); !strings.Contains(note, "2 sheets were left out by their title") {
		t.Errorf("note: %q", note)
	}
	c = items(e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`), "courses")[0]
	if c["excludedCount"] != float64(2) || len(list(c["excluded"])) != 2 {
		t.Errorf("full: %v %v", c["excludedCount"], c["excluded"])
	}
	// Nothing left out: no count, no note about it.
	e = newEnv(t)
	c = items(e.ok(tools.ToolAdmission, `{"courseId":12,"rule":{"combined":{"value":50,"unit":"percent"}}}`), "courses")[0]
	if note, _ := c["note"].(string); c["excludedCount"] != nil || strings.Contains(note, "left out") {
		t.Errorf("none excluded: %v %q", c["excludedCount"], note)
	}
}
