// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// hostAdmission runs moodle_admission_progress for the course with the
// host's rule (or its error) and returns the course's answer.
func hostAdmission(t *testing.T, e *env, rule *admission.Rule, err error) (map[string]any, string) {
	t.Helper()
	pol := &rulePolicy{rule: rule, err: err}
	e.pol = &pol.recPolicy
	a, cerr := e.reg.Call(t.Context(), e.sess, pol, tools.ToolAdmission, []byte(`{"courseId":12,"detail":"full"}`), tools.Confirm{})
	if cerr != nil || a.Err != "" {
		t.Fatalf("%v %q", cerr, a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	return items(v, "courses")[0], string(a.Value)
}

// A host's stored rule with a field this version does not read is not
// counted under a smaller rule: the admission reads unknown and says why.
func TestAdmissionHostRuleUnknownField(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	_, perr := admission.Parse([]byte(`{"combined":{"value":10,"unit":"percent"},"weights":[1]}`))
	c, s := hostAdmission(t, e, nil, fmt.Errorf("stored rule: %w", perr))
	if c["state"] != "unknown" || c["ruleSource"] != "host" ||
		!strings.Contains(s, "the app's saved rule has a field this version does not read") || strings.Contains(s, "weights") {
		t.Errorf("answer: %s", s)
	}
}

// A host's group by course takes the sheets of its course though no title
// holds a keyword.
func TestAdmissionHostRuleGroupByCourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rule := &admission.Rule{Groups: []admission.Group{{Name: "Part 1", Courses: []int64{testmoodle.CourseAlgo},
		Min: admission.Min{Value: 5, Unit: admission.Points}}}}
	c, s := hostAdmission(t, e, rule, nil)
	g := items(c, "groups")
	if len(g) != 1 || g[0]["achieved"] != float64(8) || g[0]["state"] != "reached" {
		t.Errorf("answer: %s", s)
	}
}

// A host's group by exercise type takes the sheets of the section that
// names the type; the sections are read only for such a rule.
func TestAdmissionHostRuleGroupByType(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseAlgo][1]["name"] = "Theoretische Aufgaben"
		// Sheet 2 lies in a lab section.
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo], map[string]any{
			"id": 9, "name": "Praktikum", "section": 2, "summary": "", "modules": []map[string]any{
				{"id": 506, "name": "Sheet 2", "instance": 62, "modname": "assign", "url": "/mod/assign/view.php?id=506"}}})
	})
	rule := &admission.Rule{Groups: []admission.Group{
		{Name: "Theory", ExerciseType: admission.TypeTheory, Min: admission.Min{Value: 5, Unit: admission.Points}},
		{Name: "Lab", ExerciseType: admission.TypeLab, Min: admission.Min{Value: 5, Unit: admission.Points}},
	}}
	c, s := hostAdmission(t, e, rule, nil)
	g := items(c, "groups")
	if len(g) != 2 || g[0]["open"] != float64(10) || g[1]["achieved"] != float64(8) || g[1]["state"] != "reached" {
		t.Errorf("answer: %s", s)
	}
}

// The quiz condition of a host's rule is shown and keeps the admission
// from reading reached on the points alone.
func TestAdmissionHostRuleSheetQuizzes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rule := &admission.Rule{Combined: &admission.Min{Value: 1, Unit: admission.Points}, SheetQuizzes: &admission.SheetQuizzes{AllowedMisses: 1}}
	c, s := hostAdmission(t, e, rule, nil)
	q := obj(c["sheetQuizzes"])
	if c["state"] != "unknown" || q["state"] != "unknown" || q["allowedMisses"] != float64(1) ||
		!strings.Contains(s, "quizzes are not read") {
		t.Errorf("answer: %s", s)
	}
}
