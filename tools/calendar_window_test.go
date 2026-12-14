// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The calendar window starts at 00:00 of today in the user's zone (UTC
// here; this morning's lecture is in it) and ends at the end of the last
// day; futureDays 0 is today only. The answer shows it to the minute.
func TestCalendarWindowIsWholeDays(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	day := 24 * time.Hour
	now := time.Unix(testmoodle.Now, 0).UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	cases := []struct {
		args     string
		from, to time.Time
	}{
		{`{}`, today, today.Add(61*day - time.Second)},
		{`{"futureDays":0}`, today, today.Add(day - time.Second)},
		{`{"pastDays":2,"futureDays":1}`, today.Add(-2 * day), today.Add(2*day - time.Second)},
	}
	for _, c := range cases {
		v := e.ok(tools.ToolCalendar, c.args)
		if v["from"] != c.from.Format("2006-01-02T15:04Z07:00") || v["to"] != c.to.Format("2006-01-02T15:04Z07:00") {
			t.Errorf("%s: %v to %v, want %v to %v", c.args, v["from"], v["to"], c.from, c.to)
		}
		var p map[string]string
		e.f.Lock(func() {
			q := e.f.Params[moodle.FnCalendarEvents]
			p = map[string]string{"from": q.Get("options[timestart]"), "to": q.Get("options[timeend]")}
		})
		if p["from"] != strconv.FormatInt(c.from.Unix(), 10) || p["to"] != strconv.FormatInt(c.to.Unix(), 10) {
			t.Errorf("%s: asked Moodle for %v", c.args, p)
		}
	}
}
