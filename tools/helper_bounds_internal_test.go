// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/moodle"
)

// Every address in a text is found, not only its first.
func TestTextAddressesTakesEveryAddress(t *testing.T) {
	t.Parallel()
	found := map[string]bool{}
	textAddresses([]any{"Ask una@uni.example or Ben@uni.example, not @home"}, found)
	if len(found) != 2 || !found["una@uni.example"] || !found["ben@uni.example"] {
		t.Errorf("found %v", found)
	}
}

// A section file names its section; section 0 is none (its id is the
// database's, not the place in the course).
func TestSectionFileNeedsASectionID(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]int64{"/30/course/section/7/a.png": 7, "/30/course/section/0/a.png": 0, "/30/course/section/-1/a.png": 0,
		"/30/course/summary/7/a.png": 0} {
		if id, ok := sectionFile(path); ok != (want > 0) || ok && id != want {
			t.Errorf("%s: %d %v, want %d", path, id, ok, want)
		}
	}
}

// The cursor of an outline starts at an entry from 1 on and keeps the
// pages it was asked for.
func TestOutlineCursorStart(t *testing.T) {
	t.Parallel()
	for cursor, want := range map[string]int{"outline 1": 1, "outline 121 pages 3-9": 121, "outline 0": 0, "outline -2": 0, "outline x": 0} {
		sel, err := outlineSelection(readFileIn{Continue: cursor})
		if (err == nil) != (want > 0) || err == nil && sel.First != want {
			t.Errorf("%q: first %d %v, want %d", cursor, sel.First, err, want)
		}
	}
}

// The place of a failed rule is read wherever the text names it.
func TestSchemaPathOfAnError(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]string{
		"validating root: validating /items/properties/kind: enum: x": "/items/properties/kind",
		"validating /items: type: x":                                  "/items",
		"validating root: type: x":                                    "",
		"type: x":                                                     "",
	} {
		if got := schemaPath(msg); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
	}
}

// trimLists drops about as many entries as the excess takes in one go,
// and none from an answer that fits exactly.
func TestTrimListsDropsTheExcess(t *testing.T) {
	t.Parallel()
	answer := func() map[string]any {
		l := make([]any, 10)
		for i := range l {
			l[i] = "aaaaaaaa"
		}
		return map[string]any{"items": l}
	}
	v := answer()
	if trimLists(v, 200, 200) || len(v["items"].([]any)) != 10 || v["truncated"] != nil {
		t.Errorf("an answer that fits was trimmed: %v", v)
	}
	// The list is 111 bytes, 11 an entry: 51 too many are 5 entries.
	if !trimLists(v, 111, 60) || len(v["items"].([]any)) != 5 || v["truncated"] != true {
		t.Errorf("trimmed to %v", v)
	}
}

// Accents go in both forms of a letter; written out, an umlaut keeps its
// e, whether it is one character or a letter and its mark.
func TestFoldAccentsDecomposed(t *testing.T) {
	t.Parallel()
	const composed, decomposed = "äöüéë", "a\u0308o\u0308u\u0308e\u0301e\u0308"
	for _, s := range []string{composed, decomposed} {
		if got := foldAccents(s, true); got != "aeoeueee" {
			t.Errorf("%+q written out: %q", s, got)
		}
		if got := foldAccents(s, false); got != "aouee" {
			t.Errorf("%+q: %q", s, got)
		}
	}
}

// The folders of a path are opened one in the other, and the one they
// start from stays open.
func TestSubPathKeepsItsStartOpen(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	d, err := datadir.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	sub, err := subPath(d, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	again, err := d.Sub("a")
	if err != nil {
		t.Fatalf("the start folder is closed: %v", err)
	}
	defer func() { _ = again.Close() }()
	if fi, err := os.Stat(filepath.Join(root, "a", "b")); err != nil || !fi.IsDir() {
		t.Errorf("a/b: %v", err)
	}
}

// askedPolicy keeps the courses it was asked for.
type askedPolicy struct {
	StaticPolicy
	asked []int64
}

func (p *askedPolicy) CourseAllowed(_ context.Context, id int64) bool {
	p.asked = append(p.asked, id)
	return id != 13
}

// The policy is asked once for each course, never for course 0 (an item
// without a course).
func TestAllowedSetAsksOnce(t *testing.T) {
	t.Parallel()
	p := &askedPolicy{}
	set, err := (&call{ctx: t.Context(), p: p}).allowedSet([]int64{0, 12, 13, 12, 0})
	if err != nil || len(set) != 1 || !set[12] || !slices.Equal(p.asked, []int64{12, 13}) {
		t.Errorf("allowed %v %v, asked for %v", set, err, p.asked)
	}
}

// A term is looked for as typed, written out, and with base letters, each
// form once.
func TestFindForms(t *testing.T) {
	t.Parallel()
	for q, want := range map[string][]string{
		"exam": {"exam"}, "Prüfung": {"Prüfung", "pruefung"}, "Pruefung": {"Pruefung", "prufung"},
	} {
		if got := parseQuery(q)[0].findForms(); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", q, got, want)
		}
	}
}

// Files whose names hold the query's words are read first.
func TestFilePreferenceForNamedFiles(t *testing.T) {
	t.Parallel()
	named, other := searchFile{file: moodle.File{FileName: "Graphen.pdf"}}, searchFile{file: moodle.File{FileName: "Notizen.pdf"}}
	terms := parseQuery("Graphen")
	if a, b := filePreference(named, terms), filePreference(other, terms); a <= b {
		t.Errorf("the named file has %d, another %d", a, b)
	}
}

// A section found by its title is one hit; the same word in its text is
// not a second one. In a text before any section it is a hit of its own.
func TestFileHitsOfASectionFoundByItsTitle(t *testing.T) {
	t.Parallel()
	for doc, want := range map[string]int{
		"# Klausur\nDie Klausur ist am Montag.\n":                          1,
		"Eine Klausur gibt es.\n\n# Klausur\nDie Klausur ist am Montag.\n": 2,
	} {
		d, err := doctext.Extract(t.Context(), []byte(doc), "a.md", "text/markdown", doctext.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		hits := (&call{}).fileHits(searchFile{}, d, searchQuery{terms: parseQuery("Klausur"), snippet: 80})
		if len(hits) != want {
			t.Errorf("%q: %d hits, want %d: %+v", doc, len(hits), want, hits)
		}
	}
}

// An answer whose addresses are nobody's here goes out as it is; only
// one that lost an address is built anew.
func TestContactsAnswerKeepsAnUnchangedAnswer(t *testing.T) {
	t.Parallel()
	for known, masked := range map[string]bool{"una@uni.example": true, "ben@uni.example": false} {
		c := &call{book: &contactBook{}, contacts: contactState{seen: map[string]bool{known: true}}}
		got := c.contactsAnswer(map[string]any{"text": "Write to una@uni.example"})
		if _, ok := got.(maskedAnswer); ok != masked {
			t.Errorf("%s known: %T", known, got)
		}
		raw, err := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), "una@") == masked {
			t.Errorf("%s known: %s %v", known, raw, err)
		}
	}
}

// A group's list of exactly as many people as Moodle sends may be cut,
// and the answer says so.
func TestGradingQueueAtMoodlesLimit(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]bool{moodle.MaxListedParticipants - 1: false, moodle.MaxListedParticipants: true} {
		raw, err := json.Marshal(make([]struct{}, n))
		if err != nil {
			t.Fatal(err)
		}
		var qa queueAssign
		var out gradingQOut
		if !(&call{}).countAssign(&qa, moodle.Res{Raw: raw}, true, nil, &out, &problems{}) || qa.Participants != int64(n) || out.Truncated != want {
			t.Errorf("%d people: %d counted, truncated %v", n, qa.Participants, out.Truncated)
		}
	}
}
