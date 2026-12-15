// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"
)

// week_plan reads the contents of every course with something this week,
// a calendar event included, and lists the material that week uses even
// when it was uploaded earlier; the answer groups each day's items and
// ends with the items without a date.
func TestWeekPlanCoversCalendarCoursesAndGroupsEachDay(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	text := promptText(t, fx.getPrompt("week_plan", map[string]any{}))
	for _, want := range []string{
		"a deadline or a calendar event this week", `marked "uploaded earlier"`,
		"each day in these groups, in this order", `Last, a list "date unknown"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("week_plan lacks %q", want)
		}
	}
	order := []string{`"new and due soon"`, "Then day by day", "fixed events", "hand-ins", "material for that day",
		"work blocks", `"uploaded early, used later"`, `"date unknown" for items`}
	at := -1
	for _, part := range order {
		i := strings.Index(text, part)
		if i <= at {
			t.Errorf("week_plan: %q is missing or out of order", part)
		}
		at = max(at, i)
	}
}
