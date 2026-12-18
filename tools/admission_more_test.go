// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// sheetByTitle finds a sheet of the first course of an admission answer.
func sheetByTitle(t *testing.T, v map[string]any, title string) map[string]any {
	t.Helper()
	for _, s := range items(items(v, "courses")[0], "sheets") {
		if s["title"] == title {
			return s
		}
	}
	t.Fatalf("no sheet %q in %v", title, v)
	return nil
}

// A sheet graded on a scale (Fail, Pass) has an unknown result and adds
// no points; the grade summary leaves it out. A sheet's points count from
// its minimum, so the lowest grade earns nothing.
func TestAdmissionScaleAndGradeMin(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo],
			map[string]any{"id": 170, "itemname": "Sheet P", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 170,
				"graderaw": 1.0, "gradeformatted": "Fail", "grademin": 1, "grademax": 2, "rangeformatted": "Fail&ndash;Pass"},
			map[string]any{"id": 171, "itemname": "Sheet M", "itemtype": "mod", "itemmodule": "assign", "iteminstance": 171,
				"graderaw": 1.0, "gradeformatted": "1,00", "grademin": 1, "grademax": 11, "rangeformatted": "1,00&ndash;11,00"})
	})
	v := e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full","rule":{"perSheet":{"value":1,"unit":"points"},"allowedFails":5}}`)
	if s := sheetByTitle(t, v, "Sheet P"); s["result"] != "unknown" || s["scale"] != true || s["max"] != nil {
		t.Errorf("scale sheet: %v", s)
	}
	if s := sheetByTitle(t, v, "Sheet M"); s["result"] != "fail" || s["achieved"] != float64(0) || s["max"] != float64(10) {
		t.Errorf("sheet graded at its minimum: %v", s)
	}
	g := e.ok(tools.ToolGradeSum, `{"courseId":12}`)
	var left []string
	for _, l := range list(items(g, "courses")[0]["leftOut"]) {
		left = append(left, obj(l)["name"].(string))
	}
	if !slices.Contains(left, "Sheet P") || slices.Contains(left, "Sheet M") {
		t.Errorf("leftOut %v", left)
	}
}

// A sheet past its cut-off is not lost while Moodle still lets the user
// submit or edit, when the group handed it in, or when the assignment
// takes no submissions.
func TestAdmissionClosedNeedsMoodlesOwnCheck(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedClosedSheets(e.f)
	e.f.Lock(func() {
		e.f.Status[64] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
			"cansubmit": true, "canedit": true, "submissionsenabled": true}, "warnings": []any{}}
		e.f.Status[65] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"},
			"teamsubmission": map[string]any{"status": "submitted"}, "submissionsenabled": true}, "warnings": []any{}}
	})
	v := e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`)
	for _, title := range []string{"Sheet 0", "Sheet 00"} {
		if s := sheetByTitle(t, v, title); s["closed"] != nil || s["result"] != "open" {
			t.Errorf("%s: %v", title, s)
		}
	}
	e = newEnv(t)
	seedClosedSheets(e.f)
	e.f.Lock(func() {
		e.f.Status[64] = map[string]any{"lastattempt": map[string]any{"submissionsenabled": false}, "warnings": []any{}}
	})
	v = e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`)
	if s := sheetByTitle(t, v, "Sheet 0"); s["closed"] != nil {
		t.Errorf("offline assignment: %v", s)
	}
}

// A status read that fails leaves the sheets open and says so; the
// admission is still answered.
func TestAdmissionClosedStatusFailureIsNoted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedClosedSheets(e.f)
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseAlgo] = slices.DeleteFunc(e.f.Assignments[testmoodle.CourseAlgo],
			func(a map[string]any) bool { return a["id"] == int64(65) })
		e.f.Outage = &testmoodle.Outage{Status: http.StatusBadGateway, Body: "<html>bad gateway</html>",
			Functions: []string{moodle.FnSubmissionStatus}}
	})
	v := e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`)
	if v["incomplete"] != true || !strings.Contains(strings.Join(strs(v["errors"]), "|"), "status of Sheet 0") {
		t.Errorf("errors %v", v["errors"])
	}
	if s := sheetByTitle(t, v, "Sheet 0"); s["closed"] != nil {
		t.Errorf("sheet: %v", s)
	}
}

// Without the status function the closed check cannot run, and the
// answer says so.
func TestAdmissionClosedCheckSkippedIsNoted(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedClosedSheets(e.f)
	e.f.Offer(moodle.FnSubmissionStatus, false)
	v := e.ok(tools.ToolAdmission, `{"courseId":12}`)
	if !strings.Contains(strings.Join(strs(v["errors"]), "|"), "were not checked for a submission") {
		t.Errorf("errors %v", v["errors"])
	}
}

// A saved rule the app could not read is named in errors, not only in the
// course's note.
func TestAdmissionHostRuleReadErrorIsIncomplete(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pol := &rulePolicy{err: errors.New("database down")}
	e.pol = &pol.recPolicy
	a, err := e.reg.Call(t.Context(), e.sess, pol, tools.ToolAdmission, []byte(`{"courseId":12}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	s := string(a.Value)
	if !strings.Contains(s, "ALGO: the app could not read its saved admission rule") || !strings.Contains(s, `"incomplete":true`) ||
		strings.Contains(s, "database down") {
		t.Errorf("answer: %s", s)
	}
}

func strs(v any) []string {
	var out []string
	for _, x := range list(v) {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
