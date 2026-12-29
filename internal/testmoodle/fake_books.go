// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"net/url"
	"slices"
	"strconv"
)

// WikiSet is a subwiki: the pages of all (no group, no user), of a group
// or of a user.
type WikiSet struct {
	ID, Group, User int64
	Pages           []map[string]any
}

// Course modules of the seeded glossary and wiki (SeedBooks); the
// instances are 830 and 831.
const (
	GlossaryCMID = 530
	WikiCMID     = 531
)

func init() {
	featureAnswers["mod_glossary_get_entries_by_letter"] = (*Fake).glossaryEntries
	featureAnswers["mod_wiki_get_subwikis"] = (*Fake).subwikis
	featureAnswers["mod_wiki_get_subwiki_pages"] = (*Fake).wikiPages
}

// GlossaryEntry is an entry as mod_glossary exports it.
func GlossaryEntry(id int64, concept, definition string) map[string]any {
	return map[string]any{"id": id, "glossaryid": 830, "userid": 7, "userfullname": "Prof. Ada", "concept": concept, "definition": definition,
		"definitionformat": 1, "attachment": false, "attachments": []any{}, "timecreated": LastWeek, "timemodified": LastWeek + 60,
		"teacherentry": true, "approved": true}
}

// WikiPage is a page as mod_wiki exports it.
func WikiPage(id int64, title, content string, first bool) map[string]any {
	return map[string]any{"id": id, "title": title, "cachedcontent": content, "contentformat": 1, "timecreated": LastWeek, "timemodified": LastWeek + 120,
		"userid": 7, "firstpage": first}
}

// SeedBooks adds a glossary and a wiki with group pages to the algorithms
// course.
func (f *Fake) SeedBooks() {
	f.Lock(func() {
		attached := GlossaryEntry(2, "Heap", "<p>A tree with the <b>heap property</b></p>")
		attached["attachments"], attached["teacherentry"], attached["approved"] = []map[string]any{{"filename": "heap.pdf"}}, false, false
		f.Glossaries = map[int64][]map[string]any{830: {
			GlossaryEntry(1, "Amortized cost", "<p>Average cost per operation in the worst case</p>"), attached,
			GlossaryEntry(3, "Pivot", "<p>The element Quicksort splits by; no heap needed</p>")}}
		f.Wikis = map[int64][]WikiSet{831: {
			{ID: 1, Pages: []map[string]any{WikiPage(41, "Exam questions", "<h3>2025</h3><p>Show the master theorem</p>", false),
				WikiPage(42, "Start", "<p>Our shared notes</p>", true)}},
			{ID: 2, Group: 201, Pages: []map[string]any{WikiPage(43, "Group notes", "<p>Meet on Monday</p>", true)}},
			{ID: -1, Group: 202},
			{ID: 3, User: 99, Pages: []map[string]any{WikiPage(44, "Private", "<p>Someone else's page</p>", true)}}}}
		mods := []map[string]any{
			{"id": GlossaryCMID, "name": "Terms", "instance": 830, "modname": "glossary"},
			{"id": WikiCMID, "name": "Course wiki", "instance": 831, "modname": "wiki"}}
		for _, m := range mods {
			f.Modules[int64(m["id"].(int))] = map[string]any{"id": m["id"], "course": CourseAlgo, "module": 31, "name": m["name"], "modname": m["modname"],
				"instance": m["instance"], "completion": 0}
		}
		f.Contents[CourseAlgo] = append(slices.Clone(f.Contents[CourseAlgo]), map[string]any{"id": 10, "name": "Knowledge", "section": 10, "modules": mods})
	})
}

func (f *Fake) glossaryEntries(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("id"), 10, 64)
	es, ok := f.Glossaries[id]
	if !ok {
		return noRecord()
	}
	from, _ := strconv.Atoi(form.Get("from"))
	limit, _ := strconv.Atoi(form.Get("limit"))
	page := es[min(from, len(es)):]
	return map[string]any{"count": len(es), "entries": nonNil(page[:min(limit, len(page))]), "ratinginfo": map[string]any{}, "warnings": []any{}}
}

func (f *Fake) subwikis(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("wikiid"), 10, 64)
	sets, ok := f.Wikis[id]
	if !ok {
		return noRecord()
	}
	out := []map[string]any{}
	for _, s := range sets {
		// groupid is declared as raw text, userid as a number.
		out = append(out, map[string]any{"id": s.ID, "wikiid": id, "groupid": strconv.FormatInt(s.Group, 10), "userid": s.User, "canedit": true})
	}
	return map[string]any{"subwikis": out, "warnings": []any{}}
}

// wikiPages answers a group's or user's pages; group -1 is the fake
// user's current group: none.
func (f *Fake) wikiPages(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("wikiid"), 10, 64)
	group, _ := strconv.ParseInt(form.Get("groupid"), 10, 64)
	user, _ := strconv.ParseInt(form.Get("userid"), 10, 64)
	for _, s := range f.Wikis[id] {
		if s.Group == max(0, group) && s.User == user {
			return map[string]any{"pages": nonNil(s.Pages), "warnings": []any{}}
		}
	}
	return noRecord()
}
