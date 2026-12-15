// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// Lines that only hold the letters of a word (Example) do not use up the
// places a file is searched for: the word further down is found.
func TestSearchInsideFilesLooksPastLetterOnlyLines(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	doc := "# Notes\n" + strings.Repeat("Example of a proof.\n", 30) + "The exam is on Monday.\n"
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Notes.md", "text/markdown", []byte(doc))
	v := e.ok(tools.ToolSearch, `{"query":"exam","includeFiles":true,"kinds":["file"]}`)
	found := false
	for _, h := range hitsOf(v) {
		found = found || h["name"] == "Notes.md" && strings.Contains(str(h["snippet"]), "exam is on Monday")
	}
	if !found {
		t.Errorf("exam below 30 Example lines not found: %v", hitsOf(v))
	}
}

// A quoted phrase that a line break splits is found inside a file, as
// moodle_read_file's find finds it.
func TestSearchInsideFilesFindsAPhraseAcrossALineBreak(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Rules.md", "text/markdown",
		[]byte("# Rules\nOnly these are allowed: erlaubte\nHilfsmittel sind ein Blatt.\n"))
	v := e.ok(tools.ToolSearch, `{"query":"\"erlaubte Hilfsmittel\"","includeFiles":true,"kinds":["file"]}`)
	if names := fileHitNames(v); !slices.Contains(names, "Rules.md") {
		t.Errorf("phrase across a line break: %v", hitsOf(v))
	}
	// The words of the phrase apart are still no hit.
	e.f.AddFile(testmoodle.CourseAlgo, 961, "Other.md", "text/markdown",
		[]byte("# Other\nHilfsmittel: keine.\nErlaubte Fragen im Forum.\nHilfsmittel sind nicht erlaubte\n"))
	v = e.ok(tools.ToolSearch, `{"query":"\"erlaubte Hilfsmittel\"","includeFiles":true,"kinds":["file"]}`)
	if names := fileHitNames(v); slices.Contains(names, "Other.md") {
		t.Errorf("phrase words apart matched: %v", hitsOf(v))
	}
}

// failingFileFilter is a host's ToolFilterPolicy whose check of
// moodle_read_file fails.
type failingFileFilter struct{ recPolicy }

func (p *failingFileFilter) AllowTool(_ context.Context, t tools.ToolView) (bool, error) {
	if t.Name == tools.ToolReadFile {
		return false, errors.New("policy store down at 10.0.0.5")
	}
	return true, nil
}

// When the host's check of moodle_read_file fails, the search answers
// without the text inside files and says so, instead of failing.
func TestSearchFailingFileCheckLeavesFilesOut(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 960, "Skript.md", "text/markdown", []byte("# Skript\nGeheime Bonuspunkte.\n"))
	e.f.Lock(func() { e.f.FileReads = 0 })
	a, err := e.reg.Call(t.Context(), e.sess, &failingFileFilter{}, tools.ToolSearch,
		json.RawMessage(`{"query":"Klausur Bonuspunkte","includeFiles":true}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	e.f.Lock(func() {
		if e.f.FileReads != 0 {
			t.Errorf("%d file reads after a failed check", e.f.FileReads)
		}
	})
	note := str(v["note"])
	if len(hitsOf(v)) == 0 || !strings.Contains(note, "includeFiles") || strings.Contains(string(a.Value), "10.0.0.5") ||
		strings.Contains(string(a.Value), "Geheime") {
		t.Errorf("answer %s", a.Value)
	}
}

// A search without hits answers an empty list, not null.
func TestSearchWithoutHitsAnswersAnEmptyList(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	a := e.call(tools.ToolSearch, `{"query":"Zebrafinken"}`, tools.Confirm{})
	if a.Err != "" || !strings.Contains(string(a.Value), `"hits":[]`) {
		t.Errorf("answer %q %s", a.Err, a.Value)
	}
}

// When a file download runs into the deadline, the search answers the
// hits it has, marked incomplete.
func TestSearchFileTimeoutMarksTheAnswerIncomplete(t *testing.T) {
	t.Parallel()
	e := shortEnv(t, 2*time.Second)
	e.f.SeedSearch()
	// A site in front of the fake whose file script never answers.
	fake := e.f.Server.Config.Handler
	done := make(chan struct{})
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, testmoodle.FileScript+"/") {
			select {
			case <-r.Context().Done():
			case <-done:
			}
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	t.Cleanup(func() { close(done) })
	site, err := moodle.ParseSite(front.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	e.sess.SiteURL = site
	fileURL := e.f.AddFile(testmoodle.CourseAlgo, 960, "Skript.md", "text/markdown", []byte("# Skript\nDie Klausur.\n"))
	e.f.Lock(func() {
		for _, s := range e.f.Contents[testmoodle.CourseAlgo] {
			mods, _ := s["modules"].([]map[string]any)
			for _, m := range mods {
				cs, _ := m["contents"].([]map[string]any)
				for _, c := range cs {
					if c["fileurl"] == fileURL {
						c["fileurl"] = strings.Replace(fileURL, e.f.URL(), front.URL, 1)
					}
				}
			}
		}
	})
	a := e.call(tools.ToolSearch, `{"query":"Klausur","includeFiles":true}`, tools.Confirm{})
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if a.Err != "" || v["incomplete"] != true || !slices.Contains(kindsOf(hitsOf(v)), "section") ||
		!slices.Contains(list(v["errors"]), any("Moodle did not answer in time; the answer is incomplete")) {
		t.Errorf("stalled file: %q %s", a.Err, a.Value)
	}
}
