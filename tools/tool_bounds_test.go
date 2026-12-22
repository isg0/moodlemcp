// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/admission"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// Course 1 and activity 1 are ids like any other: a refusal is about the
// course or the activity, never about a missing argument.
func TestTheFirstIDsAreIDs(t *testing.T) {
	t.Parallel()
	for name, args := range map[string]string{
		tools.ToolParticipants: `{"courseId":1}`,
		tools.ToolSubmissions:  `{"courseId":1,"assignmentId":61}`,
		tools.ToolForumPost:    `{"courseId":1,"forumId":5,"subject":"Hello","message":"Text"}`,
		tools.ToolMarkDone:     `{"cmid":1}`,
	} {
		e := writeEnv(t)
		a := e.call(name, args, tools.Confirm{})
		for _, missing := range []string{"give courseId", "needs courseId", "must be a positive number"} {
			if strings.Contains(a.Err, missing) {
				t.Errorf("%s %s: %q", name, args, a.Err)
			}
		}
	}
}

// A write whose outcome is unknown carries its error into the audit
// event; one that went through has none.
func TestUnknownWriteEventCarriesItsError(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{true, false} {
		e := writeEnv(t)
		args := `{"cmid":502}`
		p := e.preview(tools.ToolMarkDone, args, tools.Confirm{})
		if fails {
			e.f.Lock(func() {
				e.f.Outage = testmoodle.ProxyError()
				e.f.Outage.Functions = []string{moodle.FnCompletionManually}
			})
		}
		a := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{})
		if last := lastEvent(t, e.pol); last.Error != a.Err || (a.Err != "") != fails {
			t.Errorf("fails %v: event error %q, answer error %q", fails, last.Error, a.Err)
		}
	}
}

// A failing tool filter is logged without its error's text (it may name
// the host's database); a working one logs nothing.
func TestFailingToolFilterIsLogged(t *testing.T) {
	t.Parallel()
	for _, fail := range []bool{true, false} {
		var log bytes.Buffer
		reg, err := tools.New(moodle.New(nil), tools.Options{Log: slog.New(slog.NewTextHandler(&log, nil))})
		if err != nil {
			t.Fatal(err)
		}
		reg.AllowedContext(t.Context(), &toolFilter{allow: []string{tools.ToolDue}, fail: fail})
		if got := log.String(); strings.Contains(got, "the tool access check failed") != fail || strings.Contains(got, "10.0.0.5") {
			t.Errorf("fail %v: log %q", fail, got)
		}
	}
}

// An archive's entry read a second time comes from the cache and still
// says which entry it is.
func TestReadFileCachedEntryKeepsItsName(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	f, _ := w.Create("src/notes.md")
	_, _ = f.Write([]byte("# Notes\n\nThe exam is on Monday.\n"))
	_ = w.Close()
	url := e.f.AddFile(testmoodle.CourseAlgo, 962, "code.zip", "application/zip", zb.Bytes())
	for i := range 2 {
		v, err := readFile(t, e, fileArg(url)+`,"entry":"src/notes.md"`)
		if err != "" || v["entry"] != "src/notes.md" || !strings.Contains(fmt.Sprint(v["text"]), "Monday") {
			t.Errorf("read %d: %s %v", i+1, err, v)
		}
	}
	if e.f.FileReads != 1 {
		t.Errorf("%d fetches, want 1", e.f.FileReads)
	}
}

// The outline of a range of pages that comes in parts stays within the
// range.
func TestReadFileOutlineOfPagesGoesOnInThem(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pages := make([]string, 140)
	for i := range pages {
		pages[i] = fmt.Sprintf("Topic %c%c\n", 'a'+i/26, 'a'+i%26) + strings.Repeat(fmt.Sprintf("Body text %d of the slide. ", i*7), 8)
	}
	url := e.f.AddFile(testmoodle.CourseAlgo, 967, "folien.pdf", "application/pdf", simplePDF(pages...))
	v, err := readFile(t, e, fileArg(url)+`,"mode":"outline","pages":"1-130"`)
	next, _ := v["continue"].(string)
	if err != "" || len(outlineTitles(v)) != 120 || !strings.HasSuffix(next, " pages 1-130") {
		t.Fatalf("first part: %s, %d entries, continue %q", err, len(outlineTitles(v)), next)
	}
	v, err = readFile(t, e, fileArg(url)+`,"continue":`+quote(next))
	if got := outlineTitles(v); err != "" || len(got) != 10 || !strings.HasSuffix(got[9], " 130-130") {
		t.Errorf("rest: %s %v", err, got)
	}
}

// The note on courses without meeting rooms counts them.
func TestRecordingsNoteCountsTheCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	rooms(e, 0)
	if v := e.ok(tools.ToolRecordings, `{"courseId":12}`); v["note"] != "no BigBlueButton rooms in the 1 course looked at" {
		t.Errorf("one course: %v", v["note"])
	}
	if v := e.ok(tools.ToolRecordings, `{}`); !strings.HasSuffix(fmt.Sprint(v["note"]), " courses looked at") {
		t.Errorf("all courses: %v", v["note"])
	}
}

// A download for the coming week takes what is due up to the last second
// of the seven days.
func TestDownloadDueAtTheEndOfTheWeek(t *testing.T) {
	t.Parallel()
	const week = int64(7 * 24 * time.Hour / time.Second)
	for after, want := range map[int64]string{week: "new", week + 1: ""} {
		e, _ := dlEnv(t, tools.Options{})
		e.f.Lock(func() { e.f.Assignments[dlCourse][0]["duedate"] = testmoodle.Now + after })
		if got := statuses(download(t, e, `,"due":"week","dryRun":true`))[pSheet2]; got != want {
			t.Errorf("due in %d s: %q, want %q", after, got, want)
		}
	}
}

// everyCourseRule is a host with one admission rule for every course.
type everyCourseRule struct {
	recPolicy
	rule *admission.Rule
}

func (p *everyCourseRule) AdmissionRule(context.Context, int64) (*admission.Rule, error) {
	return p.rule, nil
}

// Groups by exercise type read the sections of every course they need,
// each course its own.
func TestAdmissionGroupsByTypeInTwoCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pol := &everyCourseRule{rule: &admission.Rule{Groups: []admission.Group{
		{Name: "Theory", ExerciseType: admission.TypeTheory, Min: admission.Min{Value: 5, Unit: admission.Points}},
	}}}
	a, err := e.reg.Call(t.Context(), e.sess, pol, tools.ToolAdmission, []byte(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	s := string(a.Value)
	if strings.Count(s, `"ruleSource":"host"`) != 2 || strings.Contains(s, "sections could not be read") {
		t.Errorf("answer: %s", s)
	}
}

// A term without courses asks for no assignments: Moodle would list
// those of every course.
func TestAdmissionWithoutCoursesAsksNothing(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolAdmission, `{"term":"future"}`)
	if n := e.f.Count(moodle.FnAssignments); n != 0 {
		t.Errorf("%d requests for assignments", n)
	}
}

// Where Moodle hides the range, an activity's own maximum fills it in: 0
// is none, and a minimum the item has stays.
func TestGradeSummaryFillsMissingMaximums(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		item := func(name, module string, instance int64) map[string]any {
			return map[string]any{"id": instance, "itemname": name, "itemtype": "mod", "itemmodule": module, "iteminstance": instance}
		}
		low := item("With a minimum", "assign", 3001)
		low["grademin"] = 2
		e.f.GradeItems[testmoodle.CourseAlgo] = []map[string]any{low, item("Plain", "assign", 3002), item("No points", "assign", 3003), item("Practice", "quiz", 3004)}
		for id, grade := range map[int64]int{3001: 10, 3002: 10, 3003: 0} {
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo],
				map[string]any{"id": id, "cmid": 3000 + id, "course": testmoodle.CourseAlgo, "name": "x", "duedate": 0, "grade": grade})
		}
	})
	addQuiz(e, map[string]any{"id": 3004, "coursemodule": 6004, "name": "Practice", "grade": 0})
	got := map[string][2]any{}
	for _, l := range items(items(e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`), "courses")[0], "lines") {
		got[str(l["name"])] = [2]any{l["min"], l["max"]}
	}
	want := map[string][2]any{"With a minimum": {2.0, 10.0}, "Plain": {0.0, 10.0}, "No points": {nil, nil}, "Practice": {nil, nil}}
	if !maps.Equal(got, want) {
		t.Errorf("minimum and maximum: %v, want %v", got, want)
	}
}

// Exactly as many sheets past their cut-off as one call checks are all
// checked, and no note speaks of older ones.
func TestAdmissionChecksExactlyTheMostSheets(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const day, n = 86400, 60
	e.f.Lock(func() {
		for i := range int64(n) {
			id, name := 3000+i, "Sheet "+strconv.FormatInt(100+i, 10)
			e.f.Assignments[testmoodle.CourseAlgo] = append(e.f.Assignments[testmoodle.CourseAlgo], map[string]any{
				"id": id, "cmid": 3000 + id, "course": testmoodle.CourseAlgo, "name": name,
				"duedate": testmoodle.LastWeek - 2*day - i, "cutoffdate": testmoodle.LastWeek - i, "grade": 10})
			e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo], map[string]any{
				"id": 5000 + id, "itemname": name, "itemtype": "mod", "itemmodule": "assign", "iteminstance": id,
				"grademin": 0, "grademax": 10})
		}
	})
	v := e.ok(tools.ToolAdmission, `{"courseId":12,"detail":"full"}`)
	if got := e.f.Count(moodle.FnSubmissionStatus); got != n {
		t.Errorf("status requests: %d, want %d", got, n)
	}
	if strings.Contains(fmt.Sprint(v), "older ones count as open") {
		t.Errorf("a note on older sheets: %v", v["notes"])
	}
}

// Files left out for their number are not blamed on the time.
func TestSearchFilesNoteNamesItsReason(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	for i := range 12 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(970+i), fmt.Sprintf("Skript_%02d.md", i), "text/markdown", []byte("# Skript\nKlausur.\n"))
	}
	note := str(e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true}`)["note"])
	if !strings.Contains(note, "searched inside") || strings.Contains(note, "time ran out") {
		t.Errorf("note %q", note)
	}
}

// An event that names a module but no instance (0) is looked up nowhere.
func TestCalendarLooksUpNoInstanceZero(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Events = []map[string]any{{"id": 810, "name": "Loose event", "courseid": testmoodle.CourseAlgo, "modulename": "assign",
			"instance": 0, "eventtype": "due", "timestart": testmoodle.Now + 3600}}
	})
	if ev, ok := byEventName(e.ok(tools.ToolCalendar, `{}`))["Loose event"]; !ok || ev["cmid"] != nil {
		t.Errorf("event %v", ev)
	}
	if n := e.f.Count(moodle.FnModuleByInstance); n != 0 {
		t.Errorf("%d lookups, want none", n)
	}
}

// A course whose category the site does not name (0) has no category
// path to read.
func TestSemesterAsksForNoCategoryZero(t *testing.T) {
	t.Parallel()
	for category, want := range map[int]bool{0: false, 5: true} {
		e := newEnv(t)
		e.f.Lock(func() {
			for _, c := range e.f.Courses {
				c["category"] = category
			}
		})
		e.ok(tools.ToolMyCourses, `{"semester":"SoSe 2026"}`)
		if n := e.f.Count(moodle.FnCategories); (n > 0) != want {
			t.Errorf("category %d: %d requests", category, n)
		}
	}
}

// A figure is saved with the version of the downloaded file: a download
// of the same bytes under a new time leaves it valid, one of other bytes
// marks it stale.
func TestFigureAfterTheNextDownload(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]any{"same bytes": nil, "other bytes": true} {
		e, root, fileID, link := figureEnv(t)
		r := writeFigure(t, e, map[string]any{"op": "figure", "from": fileID, "page": 2, "kind": "plot", "text": "a curve"})
		if r["ok"] != true {
			t.Fatalf("%s: write: %v", name, r)
		}
		data := readOn(t, root, strings.TrimSuffix(pSyllabusMD, ".md"))
		if want != nil {
			data = string(figurePDF("Course syllabus, new\nWeek one: trees", "[figure]"))
		}
		setFile(e, strings.TrimPrefix(link, e.f.URL()+testmoodle.FileScript), data, testmoodle.Now-3600)
		if st := statuses(download(t, e, `,"sections":["0"]`))[strings.TrimSuffix(pSyllabusMD, ".md")]; st != "updated" {
			t.Errorf("%s: download %q", name, st)
		}
		fig := obj(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"`+r["id"].(string)+`"}`)["figure"])
		if fig == nil || fig["stale"] != want {
			t.Errorf("%s: figure %v, want stale %v", name, fig, want)
		}
	}
}
