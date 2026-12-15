// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// A search that read every forum and found no more hits than its limit
// is whole; a limit of exactly the hits found cuts nothing.
func TestSearchWholeAnswers(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur"}`)
	if v["truncated"] != nil || v["discussionsOmitted"] != nil {
		t.Errorf("whole search: truncated %v, omitted %v", v["truncated"], v["discussionsOmitted"])
	}
	n := int(v["found"].(float64))
	v = e.ok(tools.ToolSearch, `{"query":"Klausur","limit":`+strconv.Itoa(n)+`}`)
	if v["truncated"] != nil || len(hitsOf(v)) != n {
		t.Errorf("limit %d: truncated %v, %d hits", n, v["truncated"], len(hitsOf(v)))
	}
}

// News forums are read first: of 21 forums the news forum is never the
// one left out, wherever Moodle lists it.
func TestSearchReadsNewsForumsFirst(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() {
		var fs []map[string]any
		for i := range 20 {
			fs = append(fs, map[string]any{"id": 700 + i, "course": testmoodle.CourseAlgo, "type": "general", "name": "F" + strconv.Itoa(i), "cmid": 7700 + i})
		}
		for _, f := range e.f.Forums {
			if f["type"] == "news" {
				fs = append(fs, f)
			}
		}
		e.f.Forums = fs
	})
	v := e.ok(tools.ToolSearch, `{"query":"Klausurtermin","kinds":["discussion"]}`)
	if len(hitsOf(v)) != 1 || v["discussionsOmitted"] != float64(1) || v["truncated"] != true {
		t.Errorf("hits %v, omitted %v, truncated %v", hitsOf(v), v["discussionsOmitted"], v["truncated"])
	}
}

// An activity is found by its name alone; a label's name is its text and
// does not count twice.
func TestSearchNames(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	if hits := hitsOf(e.ok(tools.ToolSearch, `{"query":"Hinweise"}`)); len(hits) != 1 || hits[0]["kind"] != "page" {
		t.Errorf("page by name: %v", hits)
	}
	labels := 0
	for _, h := range hitsOf(e.ok(tools.ToolSearch, `{"query":"Anmeldung","detail":"full"}`)) {
		if h["kind"] == "label" {
			labels++
			if h["score"] != float64(2) {
				t.Errorf("label score %v, want the text's 2", h["score"])
			}
		}
	}
	if labels != 1 {
		t.Errorf("%d label hits", labels)
	}
}

// Searching inside files that all fit the budget says nothing about a
// budget.
func TestSearchFilesWithinBudgetHaveNoNote(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Blatt.md", "text/markdown", []byte("# Blatt\nRekursion\n"))
	v := e.ok(tools.ToolSearch, `{"query":"Rekursion","includeFiles":true}`)
	if v["note"] != nil || obj(v["files"])["skipped"] != float64(0) {
		t.Errorf("note %v, files %v", v["note"], v["files"])
	}
}
