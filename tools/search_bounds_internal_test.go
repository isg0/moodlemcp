// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// The snippet shows the first place of the text that holds a word: of
// two compounds the first, and a word at the very start also when the
// query names it before a word further down.
func TestSnippetShowsTheFirstPlace(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat("filler ", 40)
	for _, tc := range []struct{ query, text, start string }{
		{"Bonus", "Bonuszahl " + filler + "Bonusblatt am Ende", "Bonuszahl filler"},
		{"Klausur Bonus", "Klausur " + filler + "Bonus am Ende", "Klausur filler"},
	} {
		if m := match(parseQuery(tc.query), "", tc.text, 80); !strings.HasPrefix(m.snippet, tc.start) {
			t.Errorf("%q: snippet %q, want it to start with %q", tc.query, m.snippet, tc.start)
		}
	}
}

// A quoted phrase that goes on in the next line scores as a word of the
// text, with the bonus only when another word of the query is there too.
func TestFileHitScoreOfAPhraseAcrossLines(t *testing.T) {
	t.Parallel()
	doc := "# Rules\nIn der Klausur sind erlaubte\nHilfsmittel ein Blatt.\n"
	d, err := doctext.Extract(t.Context(), []byte(doc), "Rules.md", "text/markdown", doctext.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	c := &call{}
	for query, want := range map[string]int{
		`"erlaubte Hilfsmittel"`:         weightText,
		`"erlaubte Hilfsmittel" Klausur`: 2*weightText + searchMoreWords,
	} {
		hits := c.fileHits(searchFile{}, d, searchQuery{terms: parseQuery(query), snippet: 80})
		if len(hits) != 1 || hits[0].Score != want {
			t.Errorf("%s: hits %+v, want one of score %d", query, hits, want)
		}
	}
}

// A search does not wait while other reads hold the budget for files: it
// answers without the file and counts it as skipped.
func TestSearchCountsAFileItCouldNotRead(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedSearch()
	f.AddFile(testmoodle.CourseAlgo, 960, "Notes.md", "text/markdown", []byte("# Notes\nThe exam is on Monday.\n"))
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := New(mc, Options{FileReadBytes: maxFileBytes, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	if !reg.files.tryAcquire(maxFileBytes) {
		t.Fatal("the budget is not free")
	}
	a, err := reg.Call(t.Context(), &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, &StaticPolicy{}, ToolSearch,
		json.RawMessage(`{"query":"exam","courseId":12,"includeFiles":true,"kinds":["file"]}`), Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("search: %v %s", err, a.Err)
	}
	var v struct {
		Files struct{ Read, Skipped int }
	}
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	if v.Files.Read != 0 || v.Files.Skipped != 1 || f.FileReads != 0 {
		t.Errorf("files %+v, %d file reads", v.Files, f.FileReads)
	}
}
