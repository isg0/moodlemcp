// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// activity finds an activity of a contents answer by its cmid.
func activity(t *testing.T, v map[string]any, cmid int) map[string]any {
	t.Helper()
	for _, s := range items(v, "sections") {
		for _, a := range items(s, "activities") {
			if a["cmid"] == float64(cmid) {
				return a
			}
		}
	}
	t.Fatalf("no activity %d", cmid)
	return nil
}

// The contents carry descriptions, summaries, an activity's restriction
// and whether its completion is manual; a small course is not cut.
func TestContentsTextsAndActivities(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		mods := e.f.Contents[testmoodle.CourseAlgo][1]["modules"].([]map[string]any)
		e.f.Contents[testmoodle.CourseAlgo][1]["modules"] = append(mods,
			map[string]any{"id": 511, "name": "Auto", "instance": 43, "modname": "page", "completiondata": map[string]any{"state": 1}})
	})
	v := e.ok(tools.ToolCourseContents, `{"courseId":12}`)
	if v["textTruncated"] != nil {
		t.Errorf("a small course is cut: %v", v["textTruncated"])
	}
	if s := section(t, v, 0); s["summary"] != "Welcome" {
		t.Errorf("section summary %q", s["summary"])
	}
	slides := activity(t, v, 502)
	if slides["description"] != "Read before class" || obj(slides["completion"])["manual"] != true {
		t.Errorf("slides %v", slides)
	}
	if r, _ := activity(t, v, 505)["restriction"].(string); !strings.Contains(r, "Not available") {
		t.Errorf("quiz restriction %q", r)
	}
	if c := obj(activity(t, v, 511)["completion"]); c == nil || c["manual"] != false {
		t.Errorf("completion without isautomatic %v", c)
	}
}

// Descriptions beyond the text budget are cut and the answer says so.
func TestContentsTextBudget(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		var mods []map[string]any
		for i := range 20 {
			mods = append(mods, map[string]any{"id": 700 + i, "name": "Long", "instance": 900 + i, "modname": "page",
				"description": strings.Repeat("word ", 1700)})
		}
		e.f.Contents[testmoodle.CourseAlgo][1]["modules"] = mods
	})
	v := e.ok(tools.ToolCourseContents, `{"courseId":12}`)
	if v["textTruncated"] != true {
		t.Errorf("160000 runes of descriptions not cut: %v", v["textTruncated"])
	}
}

// quizzes gives the ALGO course n quizzes (and only those).
func quizzes(e *env, n int) {
	e.f.Lock(func() {
		var qs []map[string]any
		for i := range n {
			qs = append(qs, map[string]any{"id": 3000 + i, "coursemodule": 3000 + i, "course": testmoodle.CourseAlgo, "name": "Q" + strconv.Itoa(i)})
		}
		e.f.ByCourses["mod_quiz_get_quizzes_by_courses"] = qs
	})
}

// The best grades are read for at most 60 quizzes, and the answer says
// how many it left out; without the best-grade function nothing is cut.
func TestQuizzesBestGradeCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolQuizzes, `{}`); v["bestGradeTruncated"] != nil || v["bestGradeOmitted"] != nil {
		t.Errorf("seeded quizzes: %v", v)
	}
	quizzes(e, 60)
	if v := e.ok(tools.ToolQuizzes, `{}`); v["bestGradeTruncated"] != nil {
		t.Errorf("60 quizzes: %v", v["bestGradeTruncated"])
	}
	quizzes(e, 61)
	if v := e.ok(tools.ToolQuizzes, `{}`); v["bestGradeTruncated"] != true || v["bestGradeOmitted"] != float64(1) {
		t.Errorf("61 quizzes: %v %v", v["bestGradeTruncated"], v["bestGradeOmitted"])
	}
	e.f.Offer(moodle.FnQuizBestGrade, false)
	v := e.ok(tools.ToolQuizzes, `{}`)
	if len(list(v["quizzes"])) != 61 || v["bestGradeTruncated"] != nil {
		t.Errorf("without best grades: %d quizzes, truncated %v", len(list(v["quizzes"])), v["bestGradeTruncated"])
	}
}

// rooms gives the ALGO course n BigBlueButton rooms (and only those).
func rooms(e *env, n int) {
	e.f.Lock(func() {
		var rs []map[string]any
		for i := range n {
			rs = append(rs, map[string]any{"id": 4000 + i, "coursemodule": 4000 + i, "course": testmoodle.CourseAlgo, "name": "R" + strconv.Itoa(i)})
		}
		e.f.ByCourses[moodle.FnBBB] = rs
	})
}

// The recordings are read for at most 40 rooms, and the answer says how
// many it left out; without the recordings function nothing is cut.
func TestRecordingsCap(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolRecordings, `{}`); v["recordingsTruncated"] != nil || v["recordingsOmitted"] != nil {
		t.Errorf("seeded rooms: %v", v)
	}
	rooms(e, 40)
	if v := e.ok(tools.ToolRecordings, `{}`); v["recordingsTruncated"] != nil {
		t.Errorf("40 rooms: %v", v["recordingsTruncated"])
	}
	rooms(e, 41)
	if v := e.ok(tools.ToolRecordings, `{}`); v["recordingsTruncated"] != true || v["recordingsOmitted"] != float64(1) {
		t.Errorf("41 rooms: %v %v", v["recordingsTruncated"], v["recordingsOmitted"])
	}
	e.f.Offer(moodle.FnBBBRecordings, false)
	v := e.ok(tools.ToolRecordings, `{}`)
	if len(list(v["rooms"])) != 41 || v["recordingsTruncated"] != nil {
		t.Errorf("without recordings: %d rooms, truncated %v", len(list(v["rooms"])), v["recordingsTruncated"])
	}
}

// Small answers carry no cap notes: groups, courses and assignments.
func TestSmallAnswersHaveNoCapNotes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolGroups, `{}`); v["truncated"] != nil || v["note"] != nil {
		t.Errorf("groups: %v %v", v["truncated"], v["note"])
	}
	if v := e.ok(tools.ToolMyCourses, `{}`); v["note"] != nil {
		t.Errorf("my courses: %v", v["note"])
	}
	e.f.Lock(func() {
		e.f.Assignments[testmoodle.CourseDB] = nil
		var as []map[string]any
		for i := range 60 {
			as = append(as, map[string]any{"id": 7000 + i, "cmid": 7000 + i, "course": testmoodle.CourseAlgo, "name": "A", "duedate": testmoodle.Now + 86400})
		}
		e.f.Assignments[testmoodle.CourseAlgo] = as
	})
	if v := e.ok(tools.ToolAssignments, `{}`); v["statusTruncated"] != nil || v["count"] != float64(60) {
		t.Errorf("60 assignments: %v, count %v", v["statusTruncated"], v["count"])
	}
}

// Without a course in scope moodle_course_resources asks Moodle nothing.
func TestResourcesWithoutCourses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Courses = []int64{555}
	e.ok(tools.ToolResources, `{}`)
	for fn := range map[string]bool{"mod_page_get_pages_by_courses": true, "mod_resource_get_resources_by_courses": true} {
		if n := e.f.Count(fn); n != 0 {
			t.Errorf("%s asked %d times", fn, n)
		}
	}
}

// The write previews show the submission's grading and lock state; a
// status without a last attempt shows only the submission.
func TestWritePreviewShowsGradingState(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.pol.Write = true
	a := e.call(tools.ToolSubmit, `{"assignmentId":61}`, tools.Confirm{})
	if a.Pending == nil {
		t.Fatalf("no preview: %q", a.Err)
	}
	raw, _ := json.Marshal(a.Pending.Preview)
	if s := string(raw); !strings.Contains(s, `"grading":"notgraded"`) || !strings.Contains(s, `"locked":false`) {
		t.Errorf("preview lacks the grading state: %s", s)
	}
}
