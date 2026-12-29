// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

func booksEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	e.f.SeedBooks()
	return e
}

func titles(v map[string]any) string {
	var out []string
	for _, i := range items(v, "entries") {
		out = append(out, i["title"].(string))
	}
	return strings.Join(out, ", ")
}

func TestGlossaryEntries(t *testing.T) {
	t.Parallel()
	e := booksEnv(t)
	v := e.ok(tools.ToolEntries, `{"cmid":530}`)
	if titles(v) != "Amortized cost, Heap, Pivot" || v["kind"] != "glossary" || v["total"] != 3.0 || v["truncated"] != nil || v["note"] != nil {
		t.Errorf("glossary: %v", v)
	}
	es := items(v, "entries")
	if es[0]["byTeacher"] != true || es[0]["notApproved"] != nil || es[1]["notApproved"] != true || fmt.Sprint(es[1]["files"]) != "[heap.pdf]" ||
		es[1]["text"] != "A tree with the heap property" || !strings.HasSuffix(es[1]["link"].(string), "/mod/glossary/showentry.php?eid=2") {
		t.Errorf("entries: %v", es)
	}
	v = e.ok(tools.ToolEntries, `{"cmid":530,"from":1,"limit":1}`)
	if titles(v) != "Heap" || v["total"] != 3.0 || v["note"] != "More: from 2." || v["truncated"] != true {
		t.Errorf("a page of it: %v", v)
	}
	// The word in the title counts more than in the text.
	if v = e.ok(tools.ToolEntries, `{"cmid":530,"query":"heap"}`); titles(v) != "Heap, Pivot" || v["total"] != 2.0 {
		t.Errorf("by a word: %v", v)
	}
	if v = e.ok(tools.ToolEntries, `{"cmid":530,"query":"heap","from":1}`); titles(v) != "Pivot" || v["total"] != 2.0 {
		t.Errorf("by a word, from 1: %v", v)
	}
	if v = e.ok(tools.ToolEntries, `{"cmid":530,"from":9}`); titles(v) != "" || v["note"] != nil {
		t.Errorf("after the end: %v", v)
	}
	e.fails(tools.ToolEntries, `{"cmid":502}`, "neither a glossary nor a wiki")
	e.fails(tools.ToolEntries, `{"cmid":530,"query":"a b"}`, "query")
	e.fails(tools.ToolEntries, `{"cmid":0}`, "positive")
	e.fails(tools.ToolEntries, `{"cmid":1}`, "invalidrecord") // a valid id, of no activity
	// Entries Moodle counts but does not send: no page to go on from.
	e.f.Lock(func() {
		e.f.Override[moodle.FnGlossaryEntries] = map[string]any{"count": 3, "entries": []any{}, "ratinginfo": map[string]any{}, "warnings": []any{}}
	})
	if v = e.ok(tools.ToolEntries, `{"cmid":530}`); v["note"] != nil || v["truncated"] != nil {
		t.Errorf("an empty page: %v", v)
	}
	e.pol.Courses = []int64{testmoodle.CourseDB}
	e.fails(tools.ToolEntries, `{"cmid":530}`, "not part")
}

// An entry exported to the main glossary belongs to that one, and is still
// listed in the glossary it came from.
func TestGlossaryExportedEntry(t *testing.T) {
	t.Parallel()
	e := booksEnv(t)
	e.f.Lock(func() {
		out := testmoodle.GlossaryEntry(4, "Queue", "<p>First in, first out</p>")
		out["glossaryid"], out["sourceglossaryid"] = 899, 830
		e.f.Glossaries[830] = append(e.f.Glossaries[830], out)
	})
	if v := e.ok(tools.ToolEntries, `{"cmid":530}`); !strings.Contains(titles(v), "Queue") {
		t.Errorf("entries: %v", titles(v))
	}
	e.f.Lock(func() { e.f.Glossaries[830][3]["sourceglossaryid"] = 0 })
	e.fails(tools.ToolEntries, `{"cmid":530}`, "")
}

func TestLongGlossary(t *testing.T) {
	t.Parallel()
	e := booksEnv(t)
	e.f.Lock(func() {
		es := []map[string]any{testmoodle.GlossaryEntry(1, "Long", "<p>"+strings.Repeat("ä", 13_000)+"</p>")}
		for i := range 510 {
			es = append(es, testmoodle.GlossaryEntry(int64(i+2), fmt.Sprintf("Term %d", i), "x"))
		}
		e.f.Glossaries[830] = es
	})
	for args, want := range map[string]int{`{"cmid":530,"limit":1}`: 800, `{"cmid":530,"limit":1,"detail":"full"}`: 12_000} {
		if i := items(e.ok(tools.ToolEntries, args), "entries")[0]; len([]rune(i["text"].(string))) != want || i["truncated"] != true {
			t.Errorf("%s: %d letters", args, len([]rune(i["text"].(string))))
		}
	}
	v := e.ok(tools.ToolEntries, `{"cmid":530,"query":"nothing"}`)
	if v["note"] != "Only the first 500 of 511 entries were searched." || v["truncated"] != true {
		t.Errorf("a glossary too long to search: %v", v)
	}
}

// A wiki's pages come from every group the user may see; another
// person's own wiki is never read.
func TestWikiPages(t *testing.T) {
	t.Parallel()
	e := booksEnv(t)
	v := e.ok(tools.ToolEntries, `{"cmid":531}`)
	if titles(v) != "Start, Exam questions, Group notes" || v["kind"] != "wiki" || v["total"] != 3.0 || v["note"] != "Other people's own wikis were left out (1)." {
		t.Errorf("wiki: %v", v)
	}
	if es := items(v, "entries"); es[2]["groupId"] != 201.0 || es[0]["groupId"] != nil || es[1]["text"] != "2025\nShow the master theorem" {
		t.Errorf("pages: %v", es)
	}
	if v := e.ok(tools.ToolEntries, `{"cmid":531,"query":"theorem monday"}`); v["total"] != 2.0 {
		t.Errorf("by words: %v", v)
	}
	e.f.Lock(func() {
		sets := e.f.Wikis[831][:3] // without the other person's own wiki
		for i := range 25 {
			sets = append(sets, testmoodle.WikiSet{ID: int64(100 + i), Group: int64(300 + i), Pages: []map[string]any{testmoodle.WikiPage(int64(500+i), "P", "x", true)}})
		}
		e.f.Wikis[831] = sets
	})
	if v := e.ok(tools.ToolEntries, `{"cmid":531}`); v["truncated"] != true || v["note"] != "7 more group wikis were not read. More: from 20." {
		t.Errorf("many groups: %v", v["note"])
	}
}

func TestSearchFindsEntries(t *testing.T) {
	t.Parallel()
	e := booksEnv(t)
	hits := hitsOf(e.ok(tools.ToolSearch, `{"query":"theorem heap","kinds":["entry"]}`))
	if len(hits) != 3 || hits[0]["name"] != "Heap" || hits[0]["activity"] != "Terms" || hits[0]["cmid"] != 530.0 || hits[0]["modified"] == nil {
		t.Errorf("hits: %v", hits)
	}
	if i := slices.IndexFunc(hits, func(h map[string]any) bool { return h["name"] == "Exam questions" }); i < 0 || !strings.Contains(hits[i]["link"].(string), "/mod/wiki/view.php?pageid=41") {
		t.Errorf("no wiki page: %v", hits)
	}
	if hits := hitsOf(e.ok(tools.ToolSearch, `{"query":"monday","kinds":["entry"]}`)); len(hits) != 0 {
		t.Errorf("another group's page: %v", hits)
	}
	// Without the functions, or for a wiki the user may not read, the rest
	// of the search is whole.
	e.f.Offer(moodle.FnGlossaryEntries, false)
	e.f.Lock(func() { e.f.Wikis = nil })
	if v := e.ok(tools.ToolSearch, `{"query":"heap"}`); v["incomplete"] != nil || v["errors"] != nil {
		t.Errorf("a refused wiki: %v", v)
	}
	e.f.Offer(moodle.FnGlossaryEntries, true)
	e.f.Lock(func() {
		secs := e.f.Contents[testmoodle.CourseAlgo]
		mods := secs[len(secs)-1]["modules"].([]map[string]any)
		for i := range 20 {
			mods = append(mods, map[string]any{"id": 900 + i, "name": "Terms", "instance": 830, "modname": "glossary"})
		}
		mods = append(mods, map[string]any{"id": 950, "name": "Hidden", "instance": 830, "modname": "glossary", "uservisible": false})
		secs[len(secs)-1]["modules"] = mods
	})
	// Two of the 22 are left out; the 19 glossaries read have two matches each, the wiki none.
	if v := e.ok(tools.ToolSearch, `{"query":"heap","kinds":["entry"]}`); v["entriesOmitted"] != 2.0 || v["found"] != 38.0 || !strings.Contains(v["note"].(string), "2 glossaries and wikis were not searched") {
		t.Errorf("many glossaries: %v omitted, %v found, %v", v["entriesOmitted"], v["found"], v["note"])
	}
}
