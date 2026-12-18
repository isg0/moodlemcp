// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// byEventName maps the events of a calendar answer by name.
func byEventName(v map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, ev := range items(v, "events") {
		out[ev["name"].(string)] = ev
	}
	return out
}

// An activity's calendar event carries the activity's cmid (Moodle's
// calendar answer names only the module and instance), so a deadline
// leads straight to the sheet; detail full adds the link. A course or
// group event, an activity Moodle does not find and one of another
// course carry none; one lookup serves events of the same activity.
func TestCalendarEventsCarryTheCMID(t *testing.T) {
	t.Parallel()
	cases := []struct {
		detail string
		link   bool
	}{{"concise", false}, {"full", true}}
	for _, c := range cases {
		e := newEnv(t)
		e.f.Lock(func() {
			e.f.Modules[701] = map[string]any{"id": 701, "course": testmoodle.CourseDB, "module": 9, "name": "DB forum",
				"modname": "forum", "instance": 5, "completion": 0}
			e.f.Events = append(e.f.Events,
				map[string]any{"id": 810, "name": "Sheet 1 opens", "courseid": testmoodle.CourseAlgo, "modulename": "assign",
					"instance": 61, "eventtype": "open", "timestart": testmoodle.Now + 3600},
				map[string]any{"id": 811, "name": "Lost quiz", "courseid": testmoodle.CourseAlgo, "modulename": "quiz",
					"instance": 999, "eventtype": "close", "timestart": testmoodle.Now + 7200},
				map[string]any{"id": 812, "name": "Foreign forum", "courseid": testmoodle.CourseAlgo, "modulename": "forum",
					"instance": 5, "eventtype": "due", "timestart": testmoodle.Now + 7200})
		})
		v := e.ok(tools.ToolCalendar, `{"detail":"`+c.detail+`"}`)
		evs := byEventName(v)
		link := e.f.URL() + "/mod/assign/view.php?id=504"
		for _, name := range []string{"Sheet 1 is due", "Sheet 1 opens"} {
			ev := evs[name]
			if ev["cmid"] != float64(504) {
				t.Errorf("%s %s: cmid %v", c.detail, name, ev["cmid"])
			}
			if got, _ := ev["url"].(string); c.link && got != link || !c.link && got != "" {
				t.Errorf("%s %s: url %q", c.detail, name, got)
			}
		}
		for _, name := range []string{"Exam Algorithms", "DB lab", "Lost quiz", "Foreign forum"} {
			if ev, ok := evs[name]; !ok || ev["cmid"] != nil || ev["url"] != nil {
				t.Errorf("%s %s: %v", c.detail, name, ev)
			}
		}
		if v["errors"] != nil || v["incomplete"] != nil {
			t.Errorf("%s: a refused lookup is no failed read: %v %v", c.detail, v["errors"], v["incomplete"])
		}
		if n := e.f.Count(moodle.FnModuleByInstance); n != 3 {
			t.Errorf("%s: %d lookups, want one per activity (3)", c.detail, n)
		}
	}
}

// A site without the lookup function answers the events without a
// cmid; a failed lookup says so and keeps the events.
func TestCalendarCMIDLookupMissingOrFailing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		setup     func(f *testmoodle.Fake)
		wantError bool
	}{
		{"not offered", func(f *testmoodle.Fake) { f.Offer(moodle.FnModuleByInstance, false) }, false},
		{"failing", func(f *testmoodle.Fake) {
			f.Offer(moodle.BatchFunction, false)
			f.Lock(func() {
				f.Outage = &testmoodle.Outage{Status: 502, Body: "<html>down</html>", Functions: []string{moodle.FnModuleByInstance}}
			})
		}, true},
	}
	for _, c := range cases {
		e := newEnv(t)
		c.setup(e.f)
		v := e.ok(tools.ToolCalendar, `{}`)
		evs := byEventName(v)
		if ev, ok := evs["Sheet 1 is due"]; !ok || ev["cmid"] != nil {
			t.Errorf("%s: %v", c.name, ev)
		}
		if got := v["incomplete"] == true && len(list(v["errors"])) > 0; got != c.wantError {
			t.Errorf("%s: errors %v incomplete %v", c.name, v["errors"], v["incomplete"])
		}
	}
}

// A timeline activity other than an assignment or quiz carries the cmid
// its link names, in the concise answers of moodle_due and
// moodle_overview too; an event without an activity link carries none.
func TestTimelineEventsCarryTheCMID(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.ActionEvents = append(e.f.ActionEvents,
			map[string]any{"id": 900, "name": "Peer review", "modulename": "workshop", "instance": 3,
				"eventtype": "submission", "timestart": testmoodle.Now + 2*86400, "overdue": false,
				"url":    "https://moodle.invalid/mod/workshop/view.php?id=9",
				"course": map[string]any{"id": testmoodle.CourseAlgo}, "action": map[string]any{"name": "Submit", "actionable": true}},
			map[string]any{"id": 901, "name": "Choose a slot", "modulename": "scheduler", "instance": 4,
				"eventtype": "due", "timestart": testmoodle.Now + 3*86400,
				"url":    "https://moodle.invalid/calendar/view.php?view=day",
				"course": map[string]any{"id": testmoodle.CourseAlgo}})
	})
	cases := []struct{ tool, args, key string }{
		{tools.ToolDue, `{"days":7}`, "items"},
		{tools.ToolDue, `{"days":7,"detail":"full"}`, "items"},
		{tools.ToolOverview, `{"days":7}`, "next"},
	}
	for _, c := range cases {
		got := map[string]map[string]any{}
		for _, it := range items(e.ok(c.tool, c.args), c.key) {
			got[it["name"].(string)] = it
		}
		if it := got["Peer review"]; it["cmid"] != float64(9) {
			t.Errorf("%s %s: peer review %v", c.tool, c.args, it)
		}
		if it, ok := got["Choose a slot"]; !ok || it["cmid"] != nil {
			t.Errorf("%s %s: slot %v", c.tool, c.args, it)
		}
	}
}
