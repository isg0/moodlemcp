// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// ContentTimes dates the search hits and "what's new": a module is added
// when its earliest file was created (a file without a time does not make
// it older), modified at its latest change, and each file keeps its own
// times by URL. Modules without a usable id are left out, and a module
// without contentsinfo still counts.
func TestContentTimesDatesModulesAndFiles(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`[{"modules":[
		{"id":"x","contents":[{"fileurl":"https://moodle.example.org/x","timecreated":1}]},
		{"id":0,"contents":[{"fileurl":"https://moodle.example.org/zero","timecreated":1}]},
		{"id":5,"contentsinfo":{"lastmodified":100},"contents":[
			{"fileurl":"https://moodle.example.org/a","timecreated":300,"timemodified":310},
			{"fileurl":"https://moodle.example.org/b","timecreated":200,"timemodified":250},
			{"fileurl":"","timecreated":0,"timemodified":260}]},
		{"id":6},
		{"id":7,"contentsinfo":{"lastmodified":100}}]}]`)
	got := moodle.ContentTimes(moodle.Res{Function: moodle.FnContents, Raw: raw})
	if len(got) != 3 {
		t.Fatalf("modules %v, want 5, 6 and 7", got)
	}
	m := got[5]
	if m.Added != 200 || m.Modified != 310 {
		t.Errorf("module 5 added %d, modified %d; want 200 and 310", m.Added, m.Modified)
	}
	a, b := m.Files["https://moodle.example.org/a"], m.Files["https://moodle.example.org/b"]
	if len(m.Files) != 2 || a.Created != 300 || a.Modified != 310 || b.Created != 200 || b.Modified != 250 {
		t.Errorf("module 5 files %+v", m.Files)
	}
	if m := got[6]; m.Added != 0 || m.Modified != 0 || len(m.Files) != 0 {
		t.Errorf("module 6 without times: %+v", m)
	}
	if m := got[7]; m.Modified != 100 {
		t.Errorf("module 7 modified %d, want contentsinfo's 100", m.Modified)
	}
	// Best effort: a failed or broken answer dates nothing, and says so
	// with an empty map rather than an error.
	if got := moodle.ContentTimes(moodle.Res{Raw: raw, Err: errors.New("failed")}); len(got) != 0 {
		t.Errorf("a failed call: %v", got)
	}
	if got := moodle.ContentTimes(moodle.Res{Raw: json.RawMessage(`not json`)}); len(got) != 0 {
		t.Errorf("a broken answer: %v", got)
	}
}

// Intros hands the search the activity descriptions by course module; an
// activity without a course module (0) cannot be linked and is left out.
func TestIntrosByCourseModule(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`{"pages":[
		{"id":1,"coursemodule":11,"course":3,"name":"Week 1","intro":"<p>Read this</p>","content":"Body","timemodified":9},
		{"id":2,"coursemodule":0,"course":3,"name":"Orphan"}]}`)
	got, err := moodle.Intros(moodle.Res{Function: moodle.FnPages, Raw: raw})
	if err != nil {
		t.Fatal(err)
	}
	want := moodle.Intro{CMID: 11, Course: 3, Intro: "<p>Read this</p>", Content: "Body", Modified: 9}
	if len(got) != 1 || got[11] != want {
		t.Errorf("intros %+v", got)
	}
	if _, err := moodle.Intros(moodle.Res{Function: moodle.FnPages, Err: errors.New("failed")}); err == nil {
		t.Error("a failed call gave no error")
	}
}
