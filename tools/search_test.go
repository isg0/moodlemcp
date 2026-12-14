// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// searchEnv is a fake with the search seed.
func searchEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.f.SeedSearch()
	return e
}

// hitsOf are the hits of a search answer.
func hitsOf(v map[string]any) []map[string]any {
	var out []map[string]any
	for _, h := range list(v["hits"]) {
		out = append(out, obj(h))
	}
	return out
}

// kindsOf are the kinds of the hits, in order.
func kindsOf(hits []map[string]any) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h["kind"].(string))
	}
	return out
}

// The exam words find the exam wherever the course mentions it: a section
// summary, a label, a page, an announcement and a file name, each with
// its course, section and a link to the source.
func TestSearchFindsTheExamEverywhere(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur, Prüfung"}`)
	hits := hitsOf(v)
	for _, want := range []string{"section", "label", "page", "discussion", "file"} {
		if !slices.Contains(kindsOf(hits), want) {
			t.Errorf("no %s hit: %v", want, kindsOf(hits))
		}
	}
	for _, h := range hits {
		if h["course"] != "ALGO" || h["courseId"].(float64) != testmoodle.CourseAlgo {
			t.Errorf("hit without its course: %v", h)
		}
		if h["link"] == nil && h["fileUrl"] == nil {
			t.Errorf("hit without a link: %v", h)
		}
		if h["kind"] != "discussion" && h["section"] == nil {
			t.Errorf("hit without its section: %v", h)
		}
		if h["score"] != nil || h["matched"] != nil {
			t.Errorf("concise answers carry no score: %v", h)
		}
	}
	// The section names both words (name and summary): it ranks first.
	if hits[0]["kind"] != "section" || !strings.Contains(hits[0]["snippet"].(string), "Klausur") {
		t.Errorf("first hit %v", hits[0])
	}
	if v["found"].(float64) != float64(len(hits)) || v["sort"] != "relevance" {
		t.Errorf("found %v sort %v", v["found"], v["sort"])
	}
}

// Words match without case and umlaut marks, written out or not, inside
// longer words (Klausurtermin), and a page's content counts.
func TestSearchFoldsUmlautsAndCompounds(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"PRUEFUNGSAMT"}`)
	if k := kindsOf(hitsOf(v)); !slices.Equal(k, []string{"label"}) {
		t.Errorf("Pruefungsamt: %v", k)
	}
	v = e.ok(tools.ToolSearch, `{"query":"hilfsmittel","kinds":["page"]}`)
	if hits := hitsOf(v); len(hits) != 1 || hits[0]["name"] != "Hinweise" || !strings.Contains(hits[0]["snippet"].(string), "Hilfsmittel") {
		t.Errorf("page content: %v", hits)
	}
	v = e.ok(tools.ToolSearch, `{"query":"termin","kinds":["discussion"]}`)
	if hits := hitsOf(v); len(hits) != 1 || hits[0]["name"] != "Klausurtermin" || hits[0]["added"] == nil {
		t.Errorf("compound: %v", hits)
	}
}

// Short words match only at the start of a word: "ws" does not find
// "Answers".
func TestSearchShortWordsStartWords(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"um"}`)
	for _, h := range hitsOf(v) {
		if s, _ := h["snippet"].(string); !strings.Contains(strings.ToLower(s), " um ") && !strings.HasPrefix(strings.ToLower(s), "um ") {
			t.Errorf("um matched inside a word: %v", h)
		}
	}
	if len(hitsOf(v)) != 1 {
		t.Errorf("um: %v", hitsOf(v))
	}
}

// sort newest puts the latest change first ("what was published last");
// undated hits come last.
func TestSearchNewestFirst(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur Prüfung","sort":"newest","detail":"full"}`)
	hits := hitsOf(v)
	if hits[0]["name"] != testmoodle.SearchFileName || hits[0]["modified"] == nil || hits[0]["added"] == nil {
		t.Errorf("newest first: %v", hits[0])
	}
	last := hits[len(hits)-1]
	if last["modified"] != nil || last["added"] != nil {
		t.Errorf("an undated hit is last: %v", last)
	}
	if hits[0]["score"] == nil || hits[0]["matched"] == nil || hits[0]["type"] != "resource" {
		t.Errorf("detail full: %v", hits[0])
	}
}

// kinds narrows what is read: discussions alone need no course contents.
func TestSearchKindsNarrowTheReads(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","kinds":["discussion"]}`)
	if k := kindsOf(hitsOf(v)); !slices.Equal(k, []string{"discussion"}) {
		t.Errorf("kinds: %v", k)
	}
	if !strings.Contains(hitsOf(v)[0]["link"].(string), "/mod/forum/discuss.php?d=113") {
		t.Errorf("discussion link: %v", hitsOf(v)[0])
	}
	e.f.Lock(func() {
		if e.f.Calls["core_course_get_contents"] != 0 || e.f.Calls["mod_page_get_pages_by_courses"] != 0 {
			t.Errorf("read more than the discussions: %v", e.f.Calls)
		}
	})
}

// limit caps the hits; found counts them all and truncated says so.
func TestSearchLimit(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","limit":1}`)
	if len(hitsOf(v)) != 1 || v["found"].(float64) < 3 || v["truncated"] != true {
		t.Errorf("limit: %v", v)
	}
}

func TestSearchRefusesEmptyQueries(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.fails(tools.ToolSearch, `{"query":"a ,  b"}`, "query: one or more words")
	e.fails(tools.ToolSearch, `{"query":"Klausur","semester":"Klausur"}`, "semester:")
}

// A course with nothing that matches answers no hits, not an error.
func TestSearchNoHits(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Quantenchromodynamik","courseId":13}`)
	if len(hitsOf(v)) != 0 || v["found"].(float64) != 0 || v["incomplete"] != nil {
		t.Errorf("no hits: %v", v)
	}
}

// The semester filter narrows the courses as in moodle_overview.
func TestSearchSemester(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","semester":"SoSe 2026"}`)
	if len(hitsOf(v)) != 0 || obj(v["term"])["semester"] != "SoSe 2026" {
		t.Errorf("summer semester: %v", v)
	}
	v = e.ok(tools.ToolSearch, `{"query":"Klausur","semester":"WiSe 2026/27"}`)
	if len(hitsOf(v)) == 0 {
		t.Errorf("winter semester: %v", v)
	}
}

// includeFiles reads inside the course files: a hit names the file, the
// outline entry and the page, so moodle_read_file can read just that
// part.
func TestSearchInsideFiles(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	url := e.f.AddFile(testmoodle.CourseAlgo, 960, "Uebungsblatt_3.pdf", "application/pdf",
		simplePDF("Uebungsblatt 3", "Aufgabe 1\nBeweisen Sie die Induktion.", "Aufgabe 2\nRekursion und Master-Theorem."))
	v := e.ok(tools.ToolSearch, `{"query":"Master-Theorem","includeFiles":true}`)
	hits := hitsOf(v)
	if len(hits) != 1 {
		t.Fatalf("hits %v", hits)
	}
	h := hits[0]
	part := obj(h["part"])
	if h["kind"] != "file" || h["name"] != "Uebungsblatt_3.pdf" || part["from"].(float64) != 3 || part["unit"] != "page" ||
		!strings.Contains(h["snippet"].(string), "Master-Theorem") {
		t.Errorf("file hit %v", h)
	}
	if h["fileUrl"] != url && h["fileUrl"] != strings.TrimSuffix(url, "?forcedownload=1")+"?forcedownload=1" {
		t.Errorf("fileUrl %v, want %v", h["fileUrl"], url)
	}
	files := obj(v["files"])
	if files["read"].(float64) != 1 || files["skipped"].(float64) != 0 {
		t.Errorf("files %v", files)
	}
	// Without includeFiles, the text inside stays unread.
	v = e.ok(tools.ToolSearch, `{"query":"Master-Theorem"}`)
	if len(hitsOf(v)) != 0 || v["files"] != nil {
		t.Errorf("without includeFiles: %v", v)
	}
	// The hit's part reads with moodle_read_file.
	got, errText := readFile(t, e, fileArg(h["fileUrl"].(string))+`,"pages":"3"`)
	if errText != "" || !strings.Contains(got["text"].(string), "Master-Theorem") {
		t.Errorf("read the part: %v %s", got, errText)
	}
}

// The file budget: at most 8 files, scripts and sheets (and files that
// name a word) first; the answer says how many were left and how to go on.
func TestSearchFileBudget(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	for i := range 10 {
		e.f.AddFile(testmoodle.CourseAlgo, int64(970+i), fmt.Sprintf("notes%02d.md", i), "text/markdown", []byte("# Notes\nnothing here\n"))
	}
	e.f.AddFile(testmoodle.CourseAlgo, 990, "Folien_Woche_9.md", "text/markdown", []byte("# Woche 9\nDie Bonuspunkte zählen.\n"))
	v := e.ok(tools.ToolSearch, `{"query":"Bonuspunkte","includeFiles":true}`)
	files := obj(v["files"])
	if files["read"].(float64) != 8 || files["skipped"].(float64) != 3 {
		t.Errorf("budget: %v", files)
	}
	if !slices.Contains(list(files["names"]), any("Folien_Woche_9.md")) {
		t.Errorf("slides not read first: %v", files["names"])
	}
	if hits := hitsOf(v); len(hits) != 1 || hits[0]["name"] != "Folien_Woche_9.md" {
		t.Errorf("hits %v", hits)
	}
	if !strings.Contains(v["note"].(string), "Only 8 files") {
		t.Errorf("note %v", v["note"])
	}
}

// A file that cannot be read is an error of the answer, not of the
// search.
func TestSearchUnreadableFile(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	e.f.AddFile(testmoodle.CourseAlgo, 991, "Skript.pdf", "application/pdf", []byte("%PDF-1.4 broken"))
	v := e.ok(tools.ToolSearch, `{"query":"Klausur","includeFiles":true}`)
	if v["incomplete"] != true || len(list(v["errors"])) == 0 || len(hitsOf(v)) == 0 {
		t.Errorf("unreadable file: %v", v)
	}
}

// A file link that carries a token (as the app's addresses do) is
// answered without it, ready for moodle_read_file.
func TestSearchFileLinksCarryNoToken(t *testing.T) {
	t.Parallel()
	e := searchEnv(t)
	v := e.ok(tools.ToolSearch, `{"query":"week1","kinds":["file"]}`)
	hits := hitsOf(v)
	if len(hits) != 1 || hits[0]["name"] != "week1.pdf" || strings.Contains(hits[0]["fileUrl"].(string), "token") {
		t.Errorf("file hit %v", hits)
	}
}
