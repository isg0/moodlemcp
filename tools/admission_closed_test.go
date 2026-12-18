// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// seedClosedSheets adds two ungraded sheets whose cut-off has passed: one
// never handed in, one handed in and waiting for its grade.
func seedClosedSheets(f *testmoodle.Fake) {
	const day = 86400
	f.Lock(func() {
		for _, a := range []struct {
			id   int64
			name string
		}{{64, "Sheet 0"}, {65, "Sheet 00"}} {
			f.Assignments[testmoodle.CourseAlgo] = append(f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": a.id, "cmid": 500 + a.id, "course": testmoodle.CourseAlgo, "name": a.name,
				"duedate": testmoodle.LastWeek - 2*day, "cutoffdate": testmoodle.LastWeek, "grade": 10})
			f.GradeItems[testmoodle.CourseAlgo] = append(f.GradeItems[testmoodle.CourseAlgo], map[string]any{
				"id": 100 + a.id, "itemname": a.name, "itemtype": "mod", "itemmodule": "assign", "iteminstance": a.id,
				"grademin": 0, "grademax": 10})
		}
		f.Status[65] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "submitted"},
			"gradingstatus": "notgraded"}, "warnings": []any{}}
	})
}

// An ungraded sheet never handed in before its cut-off is lost, not open;
// one handed in and waiting for its grade stays open.
func TestAdmissionClosedSheetIsNotOpen(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedClosedSheets(e.f)
	v := e.use(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`, 4)
	c := items(v, "courses")[0]
	comb := obj(c["combined"])
	// Sheet 1 (10) and Sheet 00 (10) open; Sheet 0 lost.
	if comb["open"] != float64(20) || comb["lost"] != float64(12) {
		t.Errorf("combined: %v", comb)
	}
	var closed, waiting map[string]any
	for _, s := range items(c, "sheets") {
		switch s["title"] {
		case "Sheet 0":
			closed = s
		case "Sheet 00":
			waiting = s
		}
	}
	// Without a rule there is no minimum to fail: the sheet is not handed in.
	if closed == nil || closed["result"] != "not_handed_in" || closed["closed"] != true {
		t.Errorf("closed sheet: %v", closed)
	}
	if waiting == nil || waiting["result"] != "open" || waiting["closed"] != nil {
		t.Errorf("submitted sheet: %v", waiting)
	}
	if s, _ := c["summary"].(string); !strings.Contains(s, "1 sheet closed without a submission") {
		t.Errorf("summary: %q", s)
	}
	// Under a per-sheet minimum the same sheet misses the rule: fail.
	v = e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full","rule":{"perSheet":{"value":5,"unit":"points"}}}`)
	for _, s := range items(items(v, "courses")[0], "sheets") {
		if s["title"] == "Sheet 0" && s["result"] != "fail" {
			t.Errorf("closed sheet under a per-sheet rule: %v", s)
		}
	}
	e.conforms(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`)
}

// A saved rule of the app that is not valid is named, not dropped silently.
func TestAdmissionInvalidHostRule(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	bad := &admission.Rule{Combined: &admission.Min{Value: 0, Unit: admission.Percent}}
	pol := &rulePolicy{rule: bad}
	e.pol = &pol.recPolicy
	a, err := e.reg.Call(t.Context(), e.sess, pol, tools.ToolAdmission, []byte(`{"courseId":12}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	s := string(a.Value)
	if !strings.Contains(s, `"note":"the app's saved rule is invalid"`) || !strings.Contains(s, `"ruleSource":"none"`) ||
		!strings.Contains(s, "ALGO: the app's saved admission rule is invalid") || !strings.Contains(s, `"incomplete":true`) {
		t.Errorf("answer: %s", s)
	}
}
