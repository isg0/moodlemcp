// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// withZone sets the fake's zone values.
func withZone(e *env, z testmoodle.Zone) { e.f.Lock(func() { e.f.Zone = z }) }

// sentWindow is the calendar window the last calendar read sent.
func sentWindow(e *env) (from, to int64) {
	e.f.Lock(func() {
		q := e.f.Params[moodle.FnCalendarEvents]
		from, _ = strconv.ParseInt(q.Get("options[timestart]"), 10, 64)
		to, _ = strconv.ParseInt(q.Get("options[timeend]"), 10, 64)
	})
	return from, to
}

// The same instant reads in the user's own zone, at home and abroad: the
// exam (2027-01-10 14:40 UTC) and "today" of the calendar (the clock is
// 2026-12-11 14:40 UTC) follow the zone of the user's Moodle profile.
func TestTimesAreInTheUsersZone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		zone, exam, from, to string
	}{
		{"Europe/Berlin", "2027-01-10T15:40+01:00", "2026-12-11T00:00+01:00", "2026-12-11T23:59+01:00"},
		{"America/New_York", "2027-01-10T09:40-05:00", "2026-12-11T00:00-05:00", "2026-12-11T23:59-05:00"},
		{"Asia/Tokyo", "2027-01-10T23:40+09:00", "2026-12-11T00:00+09:00", "2026-12-11T23:59+09:00"},
	} {
		t.Run(c.zone, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			withZone(e, testmoodle.Zone{User: c.zone, Site: "Europe/London", Force: "99"})
			v := e.ok(tools.ToolCalendar, `{"futureDays":0}`)
			if v["timezone"] != c.zone || v["timezoneNote"] != nil || v["from"] != c.from || v["to"] != c.to {
				t.Errorf("today: %v %v %v to %v", v["timezone"], v["timezoneNote"], v["from"], v["to"])
			}
			loc, _ := time.LoadLocation(c.zone)
			from, to := sentWindow(e)
			if from != time.Date(2026, 12, 11, 0, 0, 0, 0, loc).Unix() || to != time.Date(2026, 12, 11, 23, 59, 59, 0, loc).Unix() {
				t.Errorf("sent window %d to %d", from, to)
			}
			v = e.ok(tools.ToolCalendar, `{"futureDays":60}`)
			for _, ev := range items(v, "events") {
				if ev["name"] == "Exam Algorithms" && ev["start"] != c.exam {
					t.Errorf("exam at %v, want %s", ev["start"], c.exam)
				}
			}
		})
	}
}

// A deadline after the switch to summer time has the summer offset, one
// before it the winter offset; a window that ends in summer ends at the
// user's midnight then (2027-03-28 has 23 hours in Berlin).
func TestDeadlinesAcrossTheSummerTimeSwitch(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withZone(e, testmoodle.Zone{User: "Europe/Berlin", Site: "UTC", Force: "99"})
	before := time.Date(2027, 3, 27, 10, 0, 0, 0, time.UTC).Unix()
	after := time.Date(2027, 3, 29, 10, 0, 0, 0, time.UTC).Unix()
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo],
			map[string]any{"id": 64, "cmid": 508, "course": testmoodle.CourseAlgo, "name": "Winter sheet", "duedate": before},
			map[string]any{"id": 65, "cmid": 509, "course": testmoodle.CourseAlgo, "name": "Summer sheet", "duedate": after})
	})
	want := map[string]string{"Winter sheet": "2027-03-27T11:00+01:00", "Summer sheet": "2027-03-29T12:00+02:00"}
	seen := 0
	for _, a := range items(e.ok(tools.ToolAssignments, `{"courseId":12,"withStatus":false}`), "assignments") {
		if w, ok := want[a["name"].(string)]; ok {
			seen++
			if a["due"] != w {
				t.Errorf("%v due %v, want %s", a["name"], a["due"], w)
			}
		}
	}
	if seen != 2 {
		t.Errorf("%d of the two sheets listed", seen)
	}
	v := e.ok(tools.ToolCalendar, `{"futureDays":120}`)
	berlin, _ := time.LoadLocation("Europe/Berlin")
	if _, to := sentWindow(e); v["to"] != "2027-04-10T23:59+02:00" || to != time.Date(2027, 4, 10, 23, 59, 59, 0, berlin).Unix() {
		t.Errorf("window end %v (%d)", v["to"], to)
	}
}

// The zone falls back as Moodle's does: a forced site zone wins, "99"
// means the site's zone, and a zone that cannot be read or is no zone
// name gives the site's zone (or UTC) with a note.
func TestZoneFallsBackAsMoodleDoes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		zone      testmoodle.Zone
		offline   bool
		want      string
		wantNote  bool
		startEnds string
	}{
		// The course starts on 2026-10-12, in summer time.
		{"profile default", testmoodle.Zone{User: "99", Site: "Europe/Berlin", Force: "99"}, false, "Europe/Berlin", false, "+02:00"},
		{"forced", testmoodle.Zone{User: "Asia/Tokyo", Site: "Europe/Berlin", Force: "America/New_York"}, false, "America/New_York", false, "-04:00"},
		{"invalid", testmoodle.Zone{User: "Mars/Olympus", Site: "Europe/Berlin", Force: "99"}, false, "Europe/Berlin", true, "+02:00"},
		{"server zone", testmoodle.Zone{User: "Local", Site: "Europe/Berlin", Force: "99"}, false, "Europe/Berlin", true, "+02:00"},
		{"hidden", testmoodle.Zone{User: "Asia/Tokyo", UserHidden: true, Site: "Europe/Berlin", Force: "99"}, false, "Europe/Berlin", true, "+02:00"},
		{"all defaults", testmoodle.Zone{User: "99", Site: "99", Force: "99"}, false, "UTC", true, "Z"},
		{"not offered", testmoodle.Zone{User: "Asia/Tokyo", Site: "Europe/Berlin", Force: "99"}, true, "UTC", true, "Z"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			withZone(e, c.zone)
			if c.offline {
				e.f.Offer(moodle.FnUserByField, false)
				e.f.Offer(moodle.FnMobileConfig, false)
			}
			v := e.ok(tools.ToolMyCourses, `{}`)
			if v["timezone"] != c.want || (v["timezoneNote"] != nil) != c.wantNote {
				t.Errorf("zone %v, note %v", v["timezone"], v["timezoneNote"])
			}
			cs := items(v, "courses")
			if len(cs) == 0 {
				t.Fatal("no courses")
			}
			if s, _ := cs[0]["start"].(string); len(s) < len(c.startEnds) || s[len(s)-len(c.startEnds):] != c.startEnds {
				t.Errorf("start %q, want the offset %s", s, c.startEnds)
			}
		})
	}
}

// The zone reads ride in the tool's first batch: no request more than
// with a zone the host names, which reads none.
func TestZoneReadsCostNoRoundTrip(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	before := e.f.Requests
	v := e.ok(tools.ToolMyCourses, `{}`)
	fromProfile := e.f.Requests - before
	if v["timezone"] != "Asia/Tokyo" || e.f.Count(moodle.FnUserByField) != 1 || e.f.Count(moodle.FnMobileConfig) != 1 {
		t.Errorf("profile zone %v", v["timezone"])
	}

	h := newEnv(t)
	withZone(h, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	host := &zoneSession{StaticSession: h.sess, zone: "America/New_York"}
	before = h.f.Requests
	okAs(t, h, host, tools.ToolMyCourses)
	if n := h.f.Requests - before; n != fromProfile || h.f.Count(moodle.FnUserByField) != 0 || h.f.Count(moodle.FnMobileConfig) != 0 {
		t.Errorf("host zone: %d requests (profile: %d), zone reads %d %d", n, fromProfile,
			h.f.Count(moodle.FnUserByField), h.f.Count(moodle.FnMobileConfig))
	}
}

// okAs runs a read tool with {} in another session.
func okAs(t *testing.T, e *env, s tools.Session, name string) map[string]any {
	t.Helper()
	a, err := e.reg.Call(t.Context(), s, e.pol, name, []byte(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%s: %v %v", name, err, a)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// zoneSession is a host session that names the user's zone.
type zoneSession struct {
	*tools.StaticSession
	zone string
}

func (s *zoneSession) TimeZone() string { return s.zone }

// A host zone is used as it is; one that is no zone name leaves it to
// the profile.
func TestHostZone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ host, want string }{{"America/New_York", "America/New_York"}, {"nowhere", "Asia/Tokyo"}} {
		e := newEnv(t)
		withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
		v := okAs(t, e, &zoneSession{StaticSession: e.sess, zone: c.host}, tools.ToolDue)
		if v["timezone"] != c.want {
			t.Errorf("host %s: zone %v, want %s", c.host, v["timezone"], c.want)
		}
	}
}

// A write preview shows the submission's times in the user's zone too.
func TestWritePreviewTimesAreInTheUsersZone(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	p := e.preview(tools.ToolSaveSubmission, `{"assignmentId":61,"text":"My answer"}`, tools.Confirm{})
	st, _ := p.Preview.Details["currentStatus"].(map[string]any)
	if st["timezone"] != "Asia/Tokyo" {
		t.Errorf("preview status %v", st)
	}
	if st["modified"] != "2026-12-04T23:40+09:00" {
		t.Errorf("modified %v", st["modified"])
	}
}

// The due window is whole days of the user's zone: from the start of the
// day overdueDays back to the end of the day days ahead.
func TestDueWindowIsWholeDaysOfTheUsersZone(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	for _, name := range []string{tools.ToolDue, tools.ToolOverview} {
		w, _ := e.ok(name, `{"days":1}`)["window"].(map[string]any)
		if w["from"] != "2026-11-27T00:00+09:00" || w["to"] != "2026-12-12T23:59+09:00" {
			t.Errorf("%s window %v", name, w)
		}
	}
}
