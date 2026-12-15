// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/templates"
)

// week_plan asks for three weeks of deadlines and plans the first: work
// due just after the seven days (a holiday week) still shows as work to
// start now. It reads the courses' changed discussion forums too, where
// exam dates are often announced, and leaves out changes of activities
// whose deadline has passed.
func TestWeekPlanLooksPastTheWeek(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("week_plan", map[string]any{}))
	for _, want := range []string{
		"moodle_due with days 21", "plan only the first seven days", `"due later, start now"`,
		"other forums that changed", "exam dates", "at most 3 forums per course",
		"whose deadline has already passed",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("week_plan lacks %q", want)
		}
	}
	if strings.Contains(text, "days 7 for every deadline") {
		t.Error("week_plan still asks for seven days of deadlines")
	}
	later, early := strings.Index(text, `"due later, start now"`), strings.Index(text, `"uploaded early, used later"`)
	if day := strings.Index(text, "Then day by day"); later < day || later > early {
		t.Error(`week_plan: "due later, start now" is not between the days and the early uploads`)
	}
}

// The rules search sorts by relevance: sorted newest, undated rule
// labels and sections came after dated file hits that only match a word
// inside another.
func TestExamPromptsSortTheRulesByRelevance(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, name := range []string{"exam_rules", "exam_prep"} {
		text := promptText(t, fx.getPrompt(name, map[string]any{"course": "Analysis I"}))
		if !strings.Contains(text, "sort relevance") || strings.Contains(text, "sort newest") {
			t.Errorf("%s does not sort the rules search by relevance", name)
		}
	}
}

// exam_prep's standing does not trust a 0/0 total: with leftOut it reads
// every grade item, and gaps come from the sheets' status.
func TestExamPrepStandingReadsLeftOut(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("exam_prep", map[string]any{"course": "Analysis I"}))
	for _, want := range []string{"leftOut is not empty", "again with detail full", "submission and grading status"} {
		if !strings.Contains(text, want) {
			t.Errorf("exam_prep lacks %q", want)
		}
	}
}

// A LaTeX template's description quotes the read and package checks, for
// a client that reads it without a prompt.
func TestLaTeXTemplateDescriptionsQuoteTheChecks(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.post(v2("resources/list", ""), "resources/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := r.Result["resources"].([]any)
	for _, x := range list {
		res, _ := x.(map[string]any)
		name, _ := res["name"].(string)
		if res["mimeType"] != "text/x-tex" {
			continue
		}
		d, _ := res["description"].(string)
		for _, want := range []string{templates.LaTeXReadCheckCommand(name), templates.LaTeXPackageCheckCommand(name)} {
			if !strings.Contains(d, want) {
				t.Errorf("%s: the description lacks %s", name, want)
			}
		}
	}
}
