// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// With term all, the news forums of many older courses do not crowd out
// the current course's discussion forum: the newest course's forums are
// read first, and the answer says how many forums were left out.
func TestSearchForumsOfTheNewestCourseFirst(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	const old = 700
	e.f.Lock(func() {
		e.f.Courses = append(e.f.Courses, map[string]any{"id": old, "shortname": "OLD1", "fullname": "Older course",
			"startdate": testmoodle.Now - 400*86400, "enddate": testmoodle.Now - 300*86400, "visible": 1})
		for i := range 22 {
			e.f.Forums = append(e.f.Forums, map[string]any{"id": 800 + i, "course": old, "type": "news",
				"name": "Announcements " + strconv.Itoa(i), "intro": "", "cmid": 900 + i})
		}
	})
	v := e.ok(tools.ToolSearch, `{"query":"exam","term":"all","kinds":["discussion"]}`)
	found := false
	for _, h := range hitsOf(v) {
		found = found || h["name"] == "Exam dates"
	}
	if !found {
		t.Errorf("the current course's discussion forum was not read: %v", hitsOf(v))
	}
	if n, note := v["discussionsOmitted"], str(v["note"]); n == nil || !strings.Contains(note, fmt.Sprint(n)+" forums") {
		t.Errorf("omitted %v, note %q", n, note)
	}
}

// Over the forum cap inside one course, the note says how many forums
// were not searched, without the advice to give a courseId: the call
// already named one, and that advice would send the agent in a circle.
func TestSearchForumCapInOneCourse(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() {
		for i := range 22 {
			e.f.Forums = append(e.f.Forums, map[string]any{"id": 800 + i, "course": testmoodle.CourseAlgo, "type": "general",
				"name": "Forum " + strconv.Itoa(i), "intro": "", "cmid": 900 + i})
		}
	})
	v := e.ok(tools.ToolSearch, `{"query":"exam","courseId":12,"kinds":["discussion"]}`)
	note := str(v["note"])
	if v["discussionsOmitted"] == nil || !strings.Contains(note, "news forums first in each course.") || strings.Contains(note, "give a courseId") {
		t.Errorf("omitted %v, note %q", v["discussionsOmitted"], note)
	}
}

// A word found in part in the name and as a word in the text scores at
// least what the name alone scores.
func TestSearchScoreIsTheBestPlace(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseDB] = append(e.f.Contents[testmoodle.CourseDB],
			map[string]any{"id": 71, "name": "Abschlussklausur", "section": 1, "summary": "<p>Die Klausur ist im Februar.</p>", "modules": []any{}},
			map[string]any{"id": 72, "name": "Abschlussklausur Nachtermin", "section": 2, "summary": "", "modules": []any{}})
	})
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","kinds":["section"],"courseId":`+strconv.Itoa(testmoodle.CourseDB)+`,"detail":"full"}`)
	score := map[string]float64{}
	for _, h := range hitsOf(v) {
		score[str(h["name"])] = h["score"].(float64)
	}
	if score["Abschlussklausur"] < score["Abschlussklausur Nachtermin"] || score["Abschlussklausur"] == 0 {
		t.Errorf("scores %v", score)
	}
}

// A label is named by its text with the spaces between its paragraphs,
// not by Moodle's name that runs them together.
func TestSearchLabelNameFromItsText(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseDB] = append(e.f.Contents[testmoodle.CourseDB],
			map[string]any{"id": 73, "name": "Termine", "section": 1, "summary": "", "modules": []map[string]any{
				{"id": 740, "name": "KlausurAm 3. Februar", "instance": 84, "modname": "label",
					"description": "<p>Klausur</p><p>Am 3. Februar</p>"}}})
	})
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","kinds":["label"],"courseId":`+strconv.Itoa(testmoodle.CourseDB)+`}`)
	h := hitsOf(v)
	if len(h) != 1 || h[0]["name"] != "Klausur Am 3. Februar" {
		t.Errorf("hits %v", h)
	}
}

// The files budget note names courseId only when none was given, and
// counts in the singular for one file.
func TestSearchFilesBudgetNote(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	for i := range 12 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(970+i), fmt.Sprintf("Skript_%02d.md", i), "text/markdown", []byte("# Skript\nKlausur.\n"))
	}
	for _, args := range []string{`{"query":"Klausur","includeFiles":true}`,
		`{"query":"Klausur","includeFiles":true,"courseId":` + strconv.Itoa(testmoodle.CourseAlgo) + `}`} {
		v := e.ok(tools.ToolSearch, args)
		note := str(v["note"])
		if strings.Contains(args, "courseId") == strings.Contains(note, "courseId") {
			t.Errorf("%s: note %q", args, note)
		}
		if strings.Contains(note, " 1 more were") || strings.Contains(note, "Only 1 files") {
			t.Errorf("%s: note %q", args, note)
		}
	}
}

// A line repeated on consecutive units (a slide header) is one hit with
// a range, so it does not take every place of the file.
func TestSearchMergesARepeatedLine(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	var b strings.Builder
	b.WriteString("# Inhalt\n")
	for range 5 {
		b.WriteString("Klausurvorbereitung WS 2026\n")
	}
	b.WriteString("Text\nText\nDie Klausur ist am 3. Februar.\n")
	e.f.AddFile(testmoodle.CourseDB, 960, "Folien.md", "text/markdown", []byte(b.String()))
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true,"kinds":["file"],"courseId":`+strconv.Itoa(testmoodle.CourseDB)+`}`)
	ranged, februar := false, false
	for _, h := range hitsOf(v) {
		p := obj(h["part"])
		ranged = ranged || p["from"] != nil && p["to"].(float64)-p["from"].(float64) == 4
		februar = februar || strings.Contains(str(h["snippet"]), "Februar")
	}
	if !ranged || !februar {
		t.Errorf("hits %v", hitsOf(v))
	}
}

// No hit: the answer says what to try next.
func TestSearchNothingFoundHint(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Zwischenprüfungsordnung"}`)
	if v["found"].(float64) != 0 || !strings.Contains(str(v["note"]), `term "all"`) {
		t.Errorf("found %v note %q", v["found"], v["note"])
	}
	v = e.ok(tools.ToolSearch, `{"query":"Zwischenprüfungsordnung","term":"all"}`)
	if note := str(v["note"]); note == "" || strings.Contains(note, `term "all"`) {
		t.Errorf("term all: note %q", note)
	}
}
