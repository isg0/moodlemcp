// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"strconv"
)

// Contents of glossaries (mod_glossary) and wikis (mod_wiki).
const (
	// FnGlossaryEntries is the one listing every display format allows.
	FnGlossaryEntries = "mod_glossary_get_entries_by_letter"
	FnSubwikis        = "mod_wiki_get_subwikis"
	FnWikiPages       = "mod_wiki_get_subwiki_pages"

	ModGlossary = "glossary"
	ModWiki     = "wiki"
)

// GlossaryEntriesReq reads entries of a glossary, sorted by concept: those
// approved and the user's own.
func GlossaryEntriesReq(glossaryID int64, from, limit int) Req {
	return Req{Function: FnGlossaryEntries, Params: url.Values{"id": {itoa(glossaryID)}, "letter": {"ALL"},
		"from": {strconv.Itoa(from)}, "limit": {strconv.Itoa(limit)}}}
}

// GlossaryEntry is an entry of a glossary.
type GlossaryEntry struct {
	ID           int64  `json:"id"`
	GlossaryID   int64  `json:"glossaryid"`
	Concept      string `json:"concept"`
	Definition   string `json:"definition"`
	TimeCreated  int64  `json:"timecreated"`
	TimeModified int64  `json:"timemodified"`
	TeacherEntry Bool   `json:"teacherentry"`
	Approved     Bool   `json:"approved"`
	Attachments  []struct {
		Name string `json:"filename"`
	} `json:"attachments"`
}

// GlossaryEntries decodes the entries and how many there are in all.
func GlossaryEntries(r Res) ([]GlossaryEntry, int, error) {
	var out struct {
		Count   int             `json:"count"`
		Entries []GlossaryEntry `json:"entries"`
	}
	err := Decode(r, &out)
	return out.Entries, out.Count, err
}

// Subwiki is one of a wiki's sets of pages: one for all, one per group or
// one per user. ID is -1 while it has no page.
type Subwiki struct {
	ID      int64   `json:"id"`
	GroupID numText `json:"groupid"`
	UserID  int64   `json:"userid"`
}

// SubwikisReq lists the subwikis of a wiki the user may see.
func SubwikisReq(wikiID int64) Req {
	return Req{Function: FnSubwikis, Params: url.Values{"wikiid": {itoa(wikiID)}}}
}

// Subwikis decodes them.
func Subwikis(r Res) ([]Subwiki, error) {
	var out struct {
		Subwikis []Subwiki `json:"subwikis"`
	}
	err := Decode(r, &out)
	return out.Subwikis, err
}

// Group is the id of the subwiki's group; 0 for none.
func (s Subwiki) Group() int64 {
	n, err := strconv.ParseInt(string(s.GroupID), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// WikiPagesReq reads the pages of a subwiki with their contents; group -1
// is the user's current group, user 0 the user.
func WikiPagesReq(wikiID, groupID, userID int64) Req {
	return Req{Function: FnWikiPages, Params: url.Values{"wikiid": {itoa(wikiID)}, "groupid": {itoa(groupID)}, "userid": {itoa(userID)}}}
}

// WikiPage is a page of a wiki.
type WikiPage struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Content      string `json:"cachedcontent"`
	TimeCreated  int64  `json:"timecreated"`
	TimeModified int64  `json:"timemodified"`
	FirstPage    Bool   `json:"firstpage"`
}

// WikiPages decodes the pages.
func WikiPages(r Res) ([]WikiPage, error) {
	var out struct {
		Pages []WikiPage `json:"pages"`
	}
	err := Decode(r, &out)
	return out.Pages, err
}
