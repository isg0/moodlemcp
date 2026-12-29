// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_entries: the entries of a glossary and the pages of a wiki. The
// search reads the same (searchEntries).

type entriesIn struct {
	CMID   int64  `json:"cmid"`
	Query  string `json:"query,omitempty"`
	From   int    `json:"from,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type entryItem struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// Truncated: detail full gives more of the text.
	Truncated bool   `json:"truncated,omitempty"`
	Link      string `json:"link"`
	Modified  *stamp `json:"modified,omitempty"`
	// ByTeacher and NotApproved belong to glossary entries.
	ByTeacher   bool     `json:"byTeacher,omitempty"`
	NotApproved bool     `json:"notApproved,omitempty"`
	Files       []string `json:"files,omitempty"`
	// GroupID is the group whose wiki a page belongs to.
	GroupID int64 `json:"groupId,omitempty"`

	created, modified int64
	score             int
}

type entriesOut struct {
	zoned
	answerMeta
	readErrors
	CMID     int64  `json:"cmid"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	CourseID int64  `json:"courseId"`
	// Total counts the entries (with a query: those that match).
	Total   int         `json:"total"`
	From    int         `json:"from"`
	Entries []entryItem `json:"entries"`
	Note    string      `json:"note,omitempty"`
	Stored  bool        `json:"stored"`
}

const (
	defaultEntries = 20
	maxEntries     = 100
	// maxEntryScan caps the entries of one glossary a query looks at.
	maxEntryScan = 500
	// maxSubwikis caps the group wikis one call reads.
	maxSubwikis   = 20
	entryText     = 800
	entryTextFull = 12_000
)

func (k *kit) entriesTool() *Tool {
	t := readTool(k, ToolEntries, "Read a glossary or wiki",
		"The entries of a glossary or the pages of a wiki, with their text; query keeps those that hold any of its words, best first.",
		obj(map[string]any{
			"cmid":   intProp("cmid of the glossary or wiki (moodle_course_contents, moodle_search)", 1, 0),
			"query":  strProp("words", 2, 300),
			"from":   intProp("entries to skip", 0, 0),
			"limit":  intProp("default 20", 1, maxEntries),
			"detail": detailProp(),
		}, "cmid"),
		[]string{moodle.FnCourseModule, moodle.FnGlossaryEntries, moodle.FnSubwikis, moodle.FnWikiPages},
		func(c *call, in entriesIn) (any, error) { return c.entries(in) })
	t.OutputSchema = outSchema[entriesOut](map[string][]string{"kind": {moodle.ModGlossary, moodle.ModWiki}})
	return t
}

func (c *call) entries(in entriesIn) (any, error) {
	if in.CMID < 1 || in.From < 0 || in.Limit < 0 {
		return nil, inputError("cmid must be positive, from and limit not negative")
	}
	terms := parseQuery(in.Query)
	if in.Query != "" && len(terms) == 0 {
		return nil, errSearchQuery
	}
	limit := min(cmp.Or(in.Limit, defaultEntries), maxEntries)
	cm, err := c.cmOf(moodle.CourseModuleReq(in.CMID))
	if err != nil {
		return nil, err
	}
	out := entriesOut{CMID: in.CMID, Kind: cm.ModName, Name: cm.Name, CourseID: cm.Course, From: in.From, Entries: []entryItem{}}
	var all []entryItem
	switch cm.ModName {
	case moodle.ModGlossary:
		from, n := in.From, limit
		if len(terms) > 0 {
			from, n = 0, maxEntryScan
		}
		res, err := c.one(moodle.GlossaryEntriesReq(cm.Instance, from, n))
		if err != nil {
			return nil, err
		}
		if all, out.Total, err = c.glossaryEntries(res); err != nil {
			return nil, err
		}
		if len(terms) == 0 {
			// Moodle has cut the page already.
			out.Entries = append(out.Entries, all...)
			break
		}
		if out.Total > maxEntryScan {
			out.Note = "Only the first " + strconv.Itoa(maxEntryScan) + " of " + strconv.Itoa(out.Total) + " entries were searched."
			out.Truncated = true
		}
	case moodle.ModWiki:
		if all, err = c.wikiPages(cm.Instance, &out); err != nil {
			return nil, err
		}
	default:
		return nil, inputError("this activity is neither a glossary nor a wiki")
	}
	if len(terms) > 0 {
		all = matching(all, terms)
	}
	if len(terms) > 0 || cm.ModName == moodle.ModWiki {
		out.Total = len(all)
		all = all[min(in.From, len(all)):]
		out.Entries = append(out.Entries, all[:min(limit, len(all))]...)
	}
	if out.From+len(out.Entries) < out.Total && len(out.Entries) > 0 {
		out.Truncated = true
		out.Note = joinNote(out.Note, "More: from "+strconv.Itoa(out.From+len(out.Entries))+".")
	}
	most := entryText
	if wantsFull(in.Detail) {
		most = entryTextFull
	}
	for i := range out.Entries {
		e := &out.Entries[i]
		short := moodle.Clip(e.Text, most)
		e.Text, e.Truncated = short, len(short) < len(e.Text)
	}
	return out, nil
}

// matching keeps the entries that hold any of the words, best first.
func matching(all []entryItem, terms []searchTerm) []entryItem {
	var out []entryItem
	for _, e := range all {
		if e.score = match(terms, e.Title, e.Text, 0).score; e.score > 0 {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b entryItem) int { return cmp.Compare(b.score, a.score) })
	return out
}

func (c *call) glossaryEntries(r moodle.Res) ([]entryItem, int, error) {
	es, total, err := moodle.GlossaryEntries(r)
	if err != nil {
		return nil, 0, err
	}
	out := make([]entryItem, 0, len(es))
	for _, e := range es {
		it := entryItem{ID: e.ID, Title: text(e.Concept, 200), Text: text(e.Definition, maxSearchText),
			Link: c.ws.Base.String() + "/mod/glossary/showentry.php?eid=" + itoa(e.ID), Modified: c.at(e.TimeModified),
			ByTeacher: bool(e.TeacherEntry), NotApproved: !bool(e.Approved), created: e.TimeCreated, modified: e.TimeModified}
		for _, f := range e.Attachments {
			it.Files = append(it.Files, f.Name)
		}
		out = append(out, it)
	}
	return out, total, nil
}

func (c *call) pagesOf(r moodle.Res, group int64) ([]entryItem, error) {
	ps, err := moodle.WikiPages(r)
	if err != nil {
		return nil, err
	}
	// The page a wiki opens with comes first.
	slices.SortStableFunc(ps, func(a, b moodle.WikiPage) int {
		switch {
		case bool(a.FirstPage) == bool(b.FirstPage):
			return 0
		case bool(a.FirstPage):
			return -1
		}
		return 1
	})
	out := make([]entryItem, 0, len(ps))
	for _, p := range ps {
		out = append(out, entryItem{ID: p.ID, Title: text(p.Title, 200), Text: text(p.Content, maxSearchText),
			Link: c.ws.Base.String() + "/mod/wiki/view.php?pageid=" + itoa(p.ID), Modified: c.at(p.TimeModified), GroupID: group,
			created: p.TimeCreated, modified: p.TimeModified})
	}
	return out, nil
}

// wikiPages are the pages of a wiki: the shared one, those of the groups
// the user may see, or the user's own. Another person's own wiki, which a
// teacher or a group member may see, is left out and counted.
func (c *call) wikiPages(wikiID int64, out *entriesOut) ([]entryItem, error) {
	if err := c.ws.Need(moodle.FnWikiPages); err != nil {
		return nil, err
	}
	res, err := c.one(moodle.SubwikisReq(wikiID))
	if err != nil {
		return nil, err
	}
	subs, err := moodle.Subwikis(res)
	if err != nil {
		return nil, err
	}
	others, more := 0, 0
	var reqs []moodle.Req
	var groups []int64
	for _, s := range subs {
		switch {
		case s.ID < 1: // no page yet
		case s.UserID != 0 && s.UserID != c.ws.Info.UserID:
			others++
		case len(reqs) == maxSubwikis:
			more++
		default:
			reqs, groups = append(reqs, moodle.WikiPagesReq(wikiID, s.Group(), s.UserID)), append(groups, s.Group())
		}
	}
	answers, err := c.run(reqs)
	if err != nil {
		return nil, err
	}
	if others > 0 {
		out.Note = "Other people's own wikis were left out (" + strconv.Itoa(others) + ")."
	}
	if more > 0 {
		out.Note = joinNote(out.Note, strconv.Itoa(more)+" more group wikis were not read.")
		out.Truncated = true
	}
	var probs problems
	var all []entryItem
	for i, r := range answers {
		ps, err := c.pagesOf(r, groups[i])
		if err != nil {
			probs.add("wiki pages", err)
		}
		all = append(all, ps...)
	}
	out.failed(probs)
	return all, nil
}

// searchBook is a glossary or wiki whose contents may be searched.
type searchBook struct {
	course   moodle.Course
	mod      string
	name     string
	cmid     int64
	instance int64
}

// searchEntries reads the glossaries and wikis of the courses (the newest
// courses' first, at most maxSearchBooks) in one batch and matches their
// entries and pages; of a group wiki the pages of the user's group.
func (c *call) searchEntries(idx *searchIndex, q searchQuery, probs *problems) ([]searchHit, int, error) {
	books := slices.DeleteFunc(slices.Clone(idx.books), func(b searchBook) bool { return !c.ws.Has(b.request().Function) })
	slices.SortStableFunc(books, func(a, b searchBook) int {
		return cmp.Or(cmp.Compare(b.course.StartDate, a.course.StartDate), cmp.Compare(a.course.ID, b.course.ID))
	})
	omitted := max(0, len(books)-maxSearchBooks)
	books = books[:len(books)-omitted]
	reqs := make([]moodle.Req, 0, len(books))
	for _, b := range books {
		reqs = append(reqs, b.request())
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, 0, err
	}
	var hits []searchHit
	for i, b := range books {
		var es []entryItem
		var err error
		if b.mod == moodle.ModGlossary {
			es, _, err = c.glossaryEntries(res[i])
		} else {
			es, err = c.pagesOf(res[i], 0)
		}
		if err != nil {
			// A wiki the user's group may not read is no failure.
			if !moodle.Refused(err) {
				probs.add(b.name+" entries", err)
			}
			continue
		}
		for _, e := range es {
			m := match(q.terms, e.Title, e.Text, q.snippet)
			if m.score == 0 {
				continue
			}
			h := searchHit{CourseID: b.course.ID, Course: cmp.Or(b.course.ShortName, b.course.FullName), Kind: kindEntry, Name: e.Title,
				Activity: b.name, CMID: b.cmid, Link: e.Link, Snippet: m.snippet, Type: b.mod, Matched: m.matched, Score: m.score}
			c.dated(&h, e.created, e.modified)
			hits = append(hits, h)
		}
	}
	return hits, omitted, nil
}

func (b searchBook) request() moodle.Req {
	if b.mod == moodle.ModGlossary {
		return moodle.GlossaryEntriesReq(b.instance, 0, maxEntryScan)
	}
	return moodle.WikiPagesReq(b.instance, -1, 0)
}
