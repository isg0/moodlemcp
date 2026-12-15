// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// fileHitNames are the names of the file hits of a search answer.
func fileHitNames(v map[string]any) []string {
	var out []string
	for _, h := range hitsOf(v) {
		if h["kind"] == "file" {
			out = append(out, h["name"].(string))
		}
	}
	return out
}

// Inside files an umlaut matches written out and the other way round,
// as it does everywhere else.
func TestSearchInsideFilesFoldsUmlauts(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Hinweise_a.md", "text/markdown", []byte("# Hinweise\nDie Pruefung ist am Montag.\n"))
	e.f.AddFile(testmoodle.CourseAlgo, 961, "Hinweise_b.md", "text/markdown", []byte("# Hinweise\nDie Prüfung ist am Dienstag.\n"))
	for query, want := range map[string]string{"Prüfung": "Hinweise_a.md", "Pruefung": "Hinweise_b.md"} {
		v := e.ok(tools.ToolSearch, `{"query":"`+query+`","includeFiles":true,"kinds":["file"]}`)
		if names := fileHitNames(v); !slices.Contains(names, want) {
			t.Errorf("%s: file hits %v, want %s", query, names, want)
		}
	}
}

// Inside files a word matches as it does in the course page (exam is not
// in Example) and a quoted phrase only as that phrase, not as its words
// somewhere on one line.
func TestSearchInsideFilesMatchesWordsAndPhrases(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Notes.md", "text/markdown",
		[]byte("# Notes\nAn example of recursion.\nHilfsmittel: keine. Erlaubte Fragen stellen Sie im Forum.\n"))
	for _, query := range []string{`exam`, `\"erlaubte Hilfsmittel\"`} {
		v := e.ok(tools.ToolSearch, `{"query":"`+query+`","includeFiles":true,"kinds":["file"]}`)
		if names := fileHitNames(v); slices.Contains(names, "Notes.md") {
			t.Errorf("%s matched Notes.md: %v", query, hitsOf(v))
		}
	}
	v := e.ok(tools.ToolSearch, `{"query":"recursion","includeFiles":true,"kinds":["file"]}`)
	if names := fileHitNames(v); !slices.Contains(names, "Notes.md") {
		t.Errorf("recursion: %v", hitsOf(v))
	}
}

// A file whose download fails uses up its place in the budget: a course
// full of broken links does not make the search download without end.
func TestSearchFailedDownloadsCountAgainstTheBudget(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	for i := range 12 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(970+i), fmt.Sprintf("Skript_%02d.md", i), "text/markdown", []byte("# Skript\n"))
	}
	e.f.Lock(func() {
		for k, f := range e.f.Files {
			f.ErrorCode = "nopermissions"
			e.f.Files[k] = f
		}
		e.f.FileReads = 0
	})
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true}`)
	e.f.Lock(func() {
		if e.f.FileReads > 8 {
			t.Errorf("%d downloads, budget 8", e.f.FileReads)
		}
	})
	files := obj(v["files"])
	if files["read"].(float64) != 0 || files["skipped"].(float64) < 4 || v["incomplete"] != true {
		t.Errorf("files %v incomplete %v", files, v["incomplete"])
	}
}

// A page's own content file (index.html) is not a course file: its text
// is searched as the page already.
func TestSearchSkipsAPagesOwnFile(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "index.html", "text/html", []byte("<p>Die Klausur ist am Montag.</p>"))
	e.f.Lock(func() {
		for _, s := range e.f.Contents[testmoodle.CourseAlgo] {
			mods, _ := s["modules"].([]map[string]any)
			for _, m := range mods {
				if m["id"] == int64(960) {
					m["modname"] = "page"
				}
			}
		}
		e.f.FileReads = 0
	})
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true}`)
	if names := list(obj(v["files"])["names"]); slices.Contains(names, any("index.html")) || slices.Contains(fileHitNames(v), "index.html") {
		t.Errorf("read the page's own file: %v %v", names, fileHitNames(v))
	}
}

// kinds without file reads no file, includeFiles or not.
func TestSearchIncludeFilesFollowsKinds(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Klausur.md", "text/markdown", []byte("# Klausur\nDie Klausur.\n"))
	e.f.Lock(func() { e.f.FileReads = 0 })
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true,"kinds":["section"]}`)
	if k := kindsOf(hitsOf(v)); !slices.Equal(k, []string{"section"}) || v["files"] != nil {
		t.Errorf("kinds section: %v files %v", k, v["files"])
	}
	e.f.Lock(func() {
		if e.f.FileReads != 0 {
			t.Errorf("%d file reads", e.f.FileReads)
		}
	})
}

// noReadFile denies moodle_read_file, as --deny-tools does.
type noReadFile struct{ recPolicy }

func (p *noReadFile) ToolAllowed(t *tools.Tool) bool { return t.Name != tools.ToolReadFile }

// A caller who may not read files gets no file text through the search
// either, and no advice to use the tool it lacks.
func TestSearchIncludeFilesNeedsReadFile(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	for i := range 10 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(970+i), fmt.Sprintf("Skript_%02d.md", i), "text/markdown", []byte("# Skript\nGeheime Bonuspunkte.\n"))
	}
	e.f.Lock(func() { e.f.FileReads = 0 })
	a, err := e.reg.Call(t.Context(), e.sess, &noReadFile{}, tools.ToolSearch, json.RawMessage(`{"query":"Bonuspunkte","includeFiles":true}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	e.f.Lock(func() {
		if e.f.FileReads != 0 {
			t.Errorf("%d file reads without moodle_read_file", e.f.FileReads)
		}
	})
	if len(hitsOf(v)) != 0 || strings.Contains(string(a.Value), tools.ToolReadFile) || !strings.Contains(str(v["note"]), "includeFiles") {
		t.Errorf("answer %s", a.Value)
	}
}

// When the forums stall, the search answers the hits it has, marked
// incomplete, instead of failing.
func TestSearchKeepsItsHitsOnTimeout(t *testing.T) {
	t.Parallel()
	for _, batching := range []bool{true, false} {
		t.Run(fmt.Sprintf("batching=%v", batching), func(t *testing.T) {
			t.Parallel()
			e := shortEnv(t, 3*time.Second)
			e.f.SeedSearch()
			e.f.Offer(moodle.BatchFunction, batching)
			e.f.Lock(func() { e.f.Stall = []string{moodle.FnDiscussions} })
			a := e.call(tools.ToolSearch, `{"query":"Klausur"}`, tools.Confirm{})
			var v map[string]any
			_ = json.Unmarshal(a.Value, &v)
			if a.Err != "" || v["incomplete"] != true || !slices.Contains(kindsOf(hitsOf(v)), "section") {
				t.Errorf("stalled discussions: %q %s", a.Err, a.Value)
			}
		})
	}
}

// An assignment hit carries the date the assignment last changed.
func TestSearchAssignmentHitsAreDated(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"tasks","kinds":["activity"]}`)
	hits := hitsOf(v)
	if len(hits) != 1 || hits[0]["name"] != "Sheet 1" || hits[0]["modified"] == nil {
		t.Errorf("assignment hit: %v", hits)
	}
}

// The course cap's note names only arguments the search takes.
func TestSearchCapNoteNamesItsOwnArguments(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	manyCourses(e, 60)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur"}`)
	note := str(obj(v["term"])["note"])
	if !strings.Contains(note, "started last") || strings.Contains(note, "termFrom") || !strings.Contains(note, "semester") {
		t.Errorf("note %q", note)
	}
}

// A discussion hit names its discussion and forum, for moodle_forum_posts.
func TestSearchDiscussionHitsCarryTheirIDs(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausurtermin","kinds":["discussion"]}`)
	hits := hitsOf(v)
	if len(hits) != 1 || hits[0]["discussionId"] != float64(testmoodle.SearchDiscussion) || hits[0]["forumId"] != float64(31) {
		t.Errorf("discussion hit: %v", hits)
	}
}
