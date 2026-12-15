// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// calendarAnswer is a calendar events answer of the given events.
func calendarAnswer(evs ...map[string]any) map[string]any {
	return map[string]any{"events": evs, "warnings": []any{}}
}

// The calendar checks the course of every event Moodle sends back: an
// event of a course outside the connection's access is left out, an
// event without a course (a category event) stays.
func TestCalendarRechecksTheCoursesMoodleSends(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	e.f.Lock(func() {
		e.f.Override[moodle.FnCalendarEvents] = calendarAnswer(
			map[string]any{"id": 1, "name": "Algo exam", "courseid": testmoodle.CourseAlgo, "eventtype": "course", "timestart": testmoodle.Now + 3600},
			map[string]any{"id": 2, "name": "DB secret", "courseid": testmoodle.CourseDB, "eventtype": "course", "timestart": testmoodle.Now + 7200},
			map[string]any{"id": 3, "name": "Faculty day", "courseid": 0, "categoryid": 4, "eventtype": "category", "timestart": testmoodle.Now + 9000},
		)
	})
	v := e.ok(tools.ToolCalendar, `{}`)
	var names []string
	for _, ev := range list(v["events"]) {
		names = append(names, obj(ev)["name"].(string))
	}
	if strings.Join(names, ",") != "Algo exam,Faculty day" {
		t.Errorf("events %v", names)
	}
}

// The calendar's window takes the documented maximum of 400 days each
// way, and it lists at most 200 events, saying how many it left out.
func TestCalendarLimits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCalendar, `{"pastDays":400,"futureDays":400}`)
	if v["truncated"] != nil || len(list(v["events"])) != 3 {
		t.Errorf("seeded events in the widest window: %v", v)
	}
	e.fails(tools.ToolCalendar, `{"pastDays":401}`, "between 0 and 400")
	e.fails(tools.ToolCalendar, `{"futureDays":401}`, "between 0 and 400")
	evs := make([]map[string]any, 201)
	for i := range evs {
		evs[i] = map[string]any{"id": i + 1, "name": "E", "courseid": testmoodle.CourseAlgo, "eventtype": "course",
			"timestart": testmoodle.Now + int64(i)*60}
	}
	e.f.Lock(func() { e.f.Override[moodle.FnCalendarEvents] = calendarAnswer(evs...) })
	v = e.ok(tools.ToolCalendar, `{}`)
	if len(list(v["events"])) != 200 || v["truncated"] != true || v["omitted"] != float64(1) {
		t.Errorf("201 events: %d listed, truncated %v, omitted %v", len(list(v["events"])), v["truncated"], v["omitted"])
	}
}

// A discussion whose answer names no course is refused: course 0 is
// never in scope, whatever the policy allows.
func TestPostsWithoutCourseAreRefused(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Posts[101]["courseid"] = 0 })
	e.fails(tools.ToolForumPosts, `{"discussionId":101}`, "not part of this connection's access")
}

// With a course limit the user is not enrolled in, a tool over all
// courses answers with nothing, not with an enrollment error.
func TestAllCoursesOutsideTheLimitAnswerEmpty(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{555}
	v := e.ok(tools.ToolCalendar, `{}`)
	if len(list(v["events"])) != 0 {
		t.Errorf("events %v", v["events"])
	}
}

// Input schemas list their required arguments and leave the list out
// when there is none; output schemas keep enums on strings, read an
// optional pointer as its plain type, keep a map's value schema and leave
// additionalProperties off nested objects.
func TestSchemaShapes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	byName := map[string]*tools.Tool{}
	for _, tl := range e.reg.Tools() {
		byName[tl.Name] = tl
	}
	posts := byName[tools.ToolForumPosts].InputSchema
	if r, ok := posts["required"].([]string); !ok || len(r) != 1 || r[0] != "discussionId" {
		t.Errorf("posts required %#v", posts["required"])
	}
	if _, ok := byName[tools.ToolCalendar].InputSchema["required"]; ok {
		t.Error("calendar has a required list")
	}
	out := byName[tools.ToolDue].OutputSchema
	item := obj(obj(obj(out["properties"])["items"])["items"])
	props := obj(item["properties"])
	if kind := obj(props["kind"]); kind["type"] != "string" || len(list(kind["enum"])) == 0 && kind["enum"] == nil {
		t.Errorf("kind %v", kind)
	}
	if mp := obj(props["maxPoints"]); mp["type"] != "number" {
		t.Errorf("maxPoints type %#v", mp["type"])
	}
	if _, ok := item["additionalProperties"]; ok {
		t.Errorf("nested item keeps additionalProperties: %v", item["additionalProperties"])
	}
	if _, ok := obj(props["counts"])["enum"]; ok {
		t.Error("an object has an enum")
	}
	names := obj(obj(out["properties"])["courseNames"])
	if ap := obj(names["additionalProperties"]); ap["type"] != "string" {
		t.Errorf("courseNames value schema %#v", names["additionalProperties"])
	}
}

// A section file of the course's own section is readable only when the
// contents link that very file.
func TestReadFileUnlinkedSectionFile(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.SeedNotes()
	e.f.Lock(func() {
		e.f.Files["/5/course/section/1/plan.txt"] = testmoodle.File{MIME: "text/plain", Data: []byte("Plan")}
		e.f.Files["/5/course/section/1/other.txt"] = testmoodle.File{MIME: "text/plain", Data: []byte("Other")}
		e.f.Contents[testmoodle.CourseAlgo][0]["summary"] = `<a href="` + e.f.URL() + `/pluginfile.php/5/course/section/1/plan.txt">Plan</a>`
	})
	if _, err := readFile(t, e, fileArg("/webservice/pluginfile.php/5/course/section/1/plan.txt")); err != "" {
		t.Fatalf("linked file: %q", err)
	}
	reads := e.f.FileReads
	if _, err := readFile(t, e, fileArg("/webservice/pluginfile.php/5/course/section/1/other.txt")); !strings.Contains(err, "not part of the course's contents") {
		t.Errorf("unlinked file of the same section: %q", err)
	}
	if e.f.FileReads != reads {
		t.Error("the unlinked file was downloaded")
	}
}

// Closed page ranges read exactly their pages; text documents get no
// code markers.
func TestReadFilePageRangesAndMarkers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	url := e.f.AddFile(testmoodle.CourseAlgo, 961, "f.pdf", "application/pdf", simplePDF("Alpha one", "Beta two", "Gamma three"))
	for pages, want := range map[string][]string{"1-2": {"Alpha", "Beta"}, "2-2": {"Beta"}} {
		v, err := readFile(t, e, fileArg(url)+`,"pages":"`+pages+`"`)
		if err != "" {
			t.Errorf("%s: %s", pages, err)
			continue
		}
		text, _ := v["text"].(string)
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %s: %q", pages, w, text)
			}
		}
		if strings.Contains(text, "Gamma") || pages == "2-2" && strings.Contains(text, "Alpha") {
			t.Errorf("%s reads too much: %q", pages, text)
		}
	}
	txt := e.f.AddFile(testmoodle.CourseAlgo, 962, "notes.txt", "text/plain", []byte("Plan\nTODO read chapter 2\nFIXME later\n"))
	v, err := readFile(t, e, fileArg(txt))
	if err != "" || v["markers"] != nil {
		t.Errorf("text file markers %v %s", v["markers"], err)
	}
	pdf, err := readFile(t, e, fileArg(e.f.AddFile(testmoodle.CourseAlgo, 963, "t.pdf", "application/pdf", simplePDF("TODO your code here"))))
	if err != "" || pdf["markers"] != nil {
		t.Errorf("pdf markers %v %s", pdf["markers"], err)
	}
}

// A store filled exactly to its cap drops the expired tokens before it
// refuses a new one.
func TestMemoryConfirmStoreSweepsWhenExactlyFull(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := tools.NewMemoryConfirmStore()
	now := time.Unix(testmoodle.Now, 0)
	for i := range tools.MaxPendingConfirmations {
		if err := s.PutToken(ctx, "k"+strconv.Itoa(i), "b", now.Add(time.Minute), now); err != nil {
			t.Fatalf("token %d: %v", i, err)
		}
	}
	if err := s.PutToken(ctx, "one more", "b", now.Add(time.Minute), now); err == nil {
		t.Error("a full store took one more")
	}
	later := now.Add(2 * time.Minute)
	if err := s.PutToken(ctx, "fresh", "b", later.Add(time.Minute), later); err != nil {
		t.Errorf("after the others expired: %v", err)
	}
}

// Without a highlighted section (marker 0) no section is highlighted,
// section 0 included.
func TestNoMarkerHighlightsNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolCourseContents, `{"courseId":12,"detail":"full"}`)
	for _, s := range items(v, "sections") {
		if s["highlighted"] != nil {
			t.Errorf("section %v highlighted", s["number"])
		}
	}
}

// The audit event of a failed call carries its public error text; a
// successful call's carries none.
func TestEventErrorText(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolCalendar, `{}`)
	a := e.call(tools.ToolForumPosts, `{"discussionId":999}`, tools.Confirm{})
	e.pol.mu.Lock()
	defer e.pol.mu.Unlock()
	if len(e.pol.events) != 2 {
		t.Fatalf("%d events", len(e.pol.events))
	}
	if ok := e.pol.events[0]; ok.Error != "" || ok.Outcome == tools.OutcomeError {
		t.Errorf("successful call event %+v", ok)
	}
	if bad := e.pol.events[1]; a.Err == "" || bad.Error != a.Err || bad.Outcome != tools.OutcomeError {
		t.Errorf("failed call event %+v, answer %q", bad, a.Err)
	}
}

// An answer at 90 % of the output cap comes back whole.
func TestAnswerBelowTheCapIsWhole(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	evs := make([]map[string]any, 90)
	for i := range evs {
		evs[i] = map[string]any{"id": i + 1, "name": "Event " + strconv.Itoa(i), "courseid": testmoodle.CourseAlgo, "eventtype": "course",
			"timestart": testmoodle.Now + int64(i)*60}
	}
	e.f.Lock(func() { e.f.Override[moodle.FnCalendarEvents] = calendarAnswer(evs...) })
	size := len(e.call(tools.ToolCalendar, `{}`, tools.Confirm{}).Value)
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }, MaxOutputBytes: size * 10 / 9})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	v := e.ok(tools.ToolCalendar, `{}`)
	if v["truncated"] != nil || len(list(v["events"])) != 90 {
		t.Errorf("an answer of 90 %% of the cap: truncated %v, %d events", v["truncated"], len(list(v["events"])))
	}
}

// A function the site does not offer is described as not offered,
// without a version; one no tool uses has no usedBy.
func TestDescribeFunctionNotOffered(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Offer(moodle.FnPosts, false)
	v := e.ok(tools.ToolDescribe, `{"function":"`+moodle.FnPosts+`"}`)
	if v["offered"] != false || v["version"] != nil {
		t.Errorf("not offered: %v", v)
	}
	v = e.ok(tools.ToolDescribe, `{"function":"local_custom_report"}`)
	if _, ok := v["usedBy"]; ok || v["offered"] != false {
		t.Errorf("unused function: %v", v)
	}
	if v = e.ok(tools.ToolDescribe, `{"function":"`+moodle.FnCalendarEvents+`"}`); v["offered"] != true || v["version"] == nil {
		t.Errorf("offered: %v", v)
	}
}
