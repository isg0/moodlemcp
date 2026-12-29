// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/moodle"
)

// moodle_search looks for words in the user's courses the way a student
// asks ("where did they say anything about the exam?"): section names and
// summaries, activity names and descriptions, pages, labels, the recent
// discussions of the forums and the names of the course files, read live
// in one batch and never stored. With includeFiles it also reads inside
// course files (doctext), within a budget of files and bytes, preferring
// scripts, slides, tutorial slides, solutions and sheets.
//
// Several words find any of them; a hit that holds more of them, or holds
// them in its name, ranks first. The words the exam prompts search for
// (exam, Klausur, Prüfung, Zulassung, admission, Bonus, Termin) are plain
// words of the query, not built in: the prompts name them.

// ToolSearch searches the user's courses.
const ToolSearch = "moodle_search"

// Kinds of a search hit (and of the kinds argument).
const (
	kindSection    = "section"
	kindActivity   = "activity"
	kindLabel      = "label"
	kindPage       = "page"
	kindDiscussion = "discussion"
	kindFile       = "file"
	// kindEntry: an entry of a glossary or a page of a wiki.
	kindEntry = "entry"
	// kindCourse: the course's summary, its text blocks and its custom
	// fields (where exam rules and rooms are often written).
	kindCourse = "course"
)

var searchKinds = []string{kindCourse, kindSection, kindActivity, kindLabel, kindPage, kindDiscussion, kindEntry, kindFile}

// Limits of moodle_search.
const (
	// defaultSearchHits and maxSearchHits cap the hits of an answer.
	defaultSearchHits = 20
	maxSearchHits     = 50
	// maxSearchTerms caps the words of a query.
	maxSearchTerms = 12
	// maxSearchForums caps the forums whose discussions are read (the
	// newest courses' first, news forums first in each),
	// searchDiscussions the discussions of each (the newest).
	maxSearchForums   = 20
	searchDiscussions = 25
	// maxSearchBooks caps the glossaries and wikis that are read.
	maxSearchBooks = 20
	// maxSearchFiles and maxSearchBytes are the budget of includeFiles;
	// maxFileHits caps the hits of one file.
	maxSearchFiles = 8
	maxSearchBytes = 40 << 20
	maxFileHits    = 3
	// maxSearchText caps the text of one item that is searched.
	maxSearchText = 200_000
	// maxLabelName caps the name of a label hit (the start of its text).
	maxLabelName = 80
	// snippetRunes is the text around a hit (detail full: twice that).
	snippetRunes = 160
)

// Weights of a word found in a hit's name or in its text; every further
// word found adds searchMoreWords.
const (
	weightName      = 6
	weightText      = 2
	searchMoreWords = 3
)

// fileHints are the words of file, activity and section names that mark
// the files includeFiles reads first: scripts, slides, tutorials,
// solutions, exercise sheets.
var fileHints = []string{"skript", "script", "folien", "slides", "vorlesung", "lecture", "tutorium", "tutorial", "ubung", "uebung",
	"exercise", "losung", "loesung", "solution", "blatt", "sheet", "zusammenfassung", "summary"}

// Sort orders.
const (
	sortRelevance = "relevance"
	sortNewest    = "newest"
)

type searchIn struct {
	termIn
	Query        string   `json:"query"`
	CourseID     int64    `json:"courseId,omitempty"`
	Kinds        []string `json:"kinds,omitempty"`
	Sort         string   `json:"sort,omitempty"`
	IncludeFiles bool     `json:"includeFiles,omitempty"`
	Limit        int      `json:"limit,omitempty"`
	Detail       string   `json:"detail,omitempty"`
}

// filePart is where in a file a text hit is: the outline entry (its index
// for moodle_read_file's section) and the page, slide, sheet or line
// range (for pages).
type filePart struct {
	Section int    `json:"section,omitempty"`
	Title   string `json:"title,omitempty"`
	Unit    string `json:"unit"`
	From    int    `json:"from"`
	To      int    `json:"to"`
}

type searchHit struct {
	CourseID int64  `json:"courseId"`
	Course   string `json:"course"`
	Section  string `json:"section,omitempty"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	// Activity is the activity a file belongs to.
	Activity string `json:"activity,omitempty"`
	CMID     int64  `json:"cmid,omitempty"`
	// DiscussionID and ForumID name a discussion hit's discussion and
	// forum.
	DiscussionID int64  `json:"discussionId,omitempty"`
	ForumID      int64  `json:"forumId,omitempty"`
	Link         string `json:"link,omitempty"`
	// FileURL is the file's link for moodle_read_file.
	FileURL string    `json:"fileUrl,omitempty"`
	Part    *filePart `json:"part,omitempty"`
	Snippet string    `json:"snippet,omitempty"`
	Added   *stamp    `json:"added,omitempty"`
	// Modified is the last change Moodle reports (a file, a page, a
	// discussion's last post).
	Modified *stamp `json:"modified,omitempty"`
	// Detail full: the activity type, the words found and the score.
	Type    string   `json:"type,omitempty"`
	Matched []string `json:"matched,omitempty"`
	Score   int      `json:"score,omitempty"`

	sortTime int64
}

// searchFiles says what includeFiles read.
type searchFiles struct {
	Read    int      `json:"read"`
	MB      float64  `json:"mb"`
	Skipped int      `json:"skipped"`
	Names   []string `json:"names,omitempty"`
}

type searchOut struct {
	zoned
	answerMeta
	readErrors
	Query string      `json:"query"`
	Words []string    `json:"words"`
	Sort  string      `json:"sort"`
	Term  termView    `json:"term"`
	Hits  []searchHit `json:"hits"`
	// Found counts the hits before the limit.
	Found int          `json:"found"`
	Files *searchFiles `json:"files,omitempty"`
	Note  string       `json:"note,omitempty"`
	// DiscussionsOmitted counts the forums whose discussions were not
	// read (more than maxSearchForums).
	DiscussionsOmitted int `json:"discussionsOmitted,omitempty"`
	// EntriesOmitted counts the glossaries and wikis not read.
	EntriesOmitted int  `json:"entriesOmitted,omitempty"`
	Stored         bool `json:"stored"`
}

func (k *kit) searchTool() *Tool {
	// The term without termFrom and termTo (semester names a term), and
	// short texts: the tool list is the budget (about 1.2 KB a tool).
	props := map[string]any{
		"query":    strProp("words; any of them, best first", 2, 300),
		"courseId": courseIDProp,
		"term":     map[string]any{"type": "string", "enum": []string{termCurrent, termPast, termFuture, termAll}},
		"kinds": map[string]any{"type": "array",
			"items": map[string]any{"type": "string", "enum": searchKinds}},
		"sort":         map[string]any{"type": "string", "enum": []string{sortRelevance, sortNewest}},
		"includeFiles": boolProp("search inside files too (budget 8)"),
		"limit":        map[string]any{"type": "integer", "minimum": 1, "maximum": maxSearchHits},
		"detail":       detailProp(),
	}
	t := readTool(k, ToolSearch, "Search the courses",
		"Search the user's courses for words: course summary, text blocks and fields, sections, activities, pages, labels, "+
			"recent forum discussions, glossaries, wikis, file names. "+
			"Hits link their source, with dates; sort newest for the latest.",
		obj(filterProps(props), "query"),
		[]string{moodle.FnUsersCourses, moodle.FnContents, moodle.FnPages, moodle.FnResources, moodle.FnFolders, moodle.FnURLs,
			moodle.FnQuizzes, moodle.FnAssignments, moodle.FnForums, moodle.FnDiscussions, moodle.FnCoursesByField, moodle.FnCourseBlocks,
			moodle.FnGlossaryEntries, moodle.FnWikiPages},
		func(c *call, in searchIn) (any, error) { return c.search(k, in) })
	t.OutputSchema = outSchema[searchOut]()
	return t
}

// Errors of moodle_search (fixed texts).
var errSearchQuery = inputError("query: one or more words of at least 2 letters")

// noFilesNote answers includeFiles for a caller who may not read files;
// filesCheckNote when the host's check of that access failed.
const (
	noFilesNote    = "includeFiles was ignored: this connection may not read course files."
	filesCheckNote = "includeFiles was ignored: the check whether this connection may read course files failed; try again later."
)

// searchCapNote is capNote for moodle_search, which takes no termFrom
// and termTo.
func searchCapNote(omitted int) string {
	return "Only the " + strconv.Itoa(maxCourseFanout) + " courses that started last were read; " + strconv.Itoa(omitted) +
		" that started earlier were left out (give a courseId, or a term or semester that matches fewer courses)."
}

// readFileAllowed tells whether the caller may use moodle_read_file:
// includeFiles reads the same text, so it follows that tool's access
// (a host's deny list, its ToolFilterPolicy). A failing check is the
// error (the search then leaves the files out and says so).
func (k *kit) readFileAllowed(c *call) (bool, error) {
	t, ok := k.reg.lookup(ToolReadFile)
	if !ok {
		return false, nil
	}
	return toolAllowedCtx(c.ctx, c.p, t.clone())
}

// searchTerm is one word or quoted phrase of a query, folded both ways
// (umlauts without marks and written out).
type searchTerm struct {
	raw          string
	plain, trans string
	// long words (minInnerRunes letters or more) also match inside a
	// compound (Abschlussklausur), weighted lower; shorter ones only at
	// the start of a word (see quality).
	long bool
}

// How a term matched a text (quality): not, inside a compound or at the
// start of a compound (weighted half), or as a word with at most an
// ending (full weight).
const (
	matchNone = iota
	matchPart
	matchFull
)

// Rules of where a word matches (quality).
const (
	// minInnerRunes: a word this long also matches inside a word.
	minInnerRunes = 6
	// minHeadRunes: inside a word, a match needs this many letters of the
	// word before it (Abschluss|klausur, not de|termine).
	minHeadRunes = 3
	// maxEndingRunes: letters that may follow a shorter word as its
	// ending (exam|s, Test|at); more make a different word (Exam|ple)
	// unless they are a known ending or a word of their own (minTailRunes).
	maxEndingRunes = 2
	// minTailRunes: the rest of a compound (Bonus|punkte) has at least
	// this many letters, a final s, e or n not counted (Exam|ples is not
	// a compound).
	minTailRunes = 4
)

// wordEndings are endings of three letters that keep a shorter word
// itself (Test|ing, Prüf|ung).
var wordEndings = map[string]bool{"ing": true, "ern": true, "ens": true, "ung": true, "ers": true}

// longEndings are the endings that keep a long word itself (Termin|e,
// Klausur|en, solution|s, lecture|d); any other tail makes another word
// (Termin|al, termin|ate) unless it is a word of its own (tail).
var longEndings = map[string]bool{"s": true, "e": true, "n": true, "d": true, "en": true, "er": true, "es": true, "em": true,
	"ed": true, "ern": true, "ens": true, "ers": true, "ing": true, "ings": true, "ung": true, "ungen": true}

// parseQuery splits a query into words and "quoted phrases" (commas and
// spaces separate), each once, at most maxSearchTerms.
func parseQuery(q string) []searchTerm {
	var parts []string
	for i, chunk := range strings.Split(q, `"`) {
		if i%2 == 1 {
			parts = append(parts, strings.TrimSpace(chunk))
			continue
		}
		parts = append(parts, strings.FieldsFunc(chunk, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) })...)
	}
	var out []searchTerm
	seen := map[string]bool{}
	for _, p := range parts {
		plain := foldSearch(p, false).s
		plain = strings.Join(strings.Fields(plain), " ")
		if utf8.RuneCountInString(plain) < 2 || seen[plain] || len(out) == maxSearchTerms {
			continue
		}
		seen[plain] = true
		trans := strings.Join(strings.Fields(foldSearch(p, true).s), " ")
		out = append(out, searchTerm{raw: p, plain: plain, trans: trans, long: utf8.RuneCountInString(plain) >= minInnerRunes})
	}
	return out
}

// folded is a text in lower case without marks, and for each byte of it
// the rune of the original text it came from.
type folded struct {
	s  string
	at []int
}

// searchFolds take umlauts and other letters with marks to their base
// letters; with translit umlauts are written out (ü: ue). A combining
// mark (a decomposed letter, as macOS writes file names) is dropped; with
// translit a diaeresis after a, o or u writes the e.
var searchFolds = map[rune]string{
	'ä': "a", 'ö': "o", 'ü': "u", 'ß': "ss", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'á': "a", 'à': "a", 'â': "a", 'å': "a",
	'ó': "o", 'ò': "o", 'ô': "o", 'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ú': "u", 'ù': "u", 'û': "u", 'ç': "c", 'ñ': "n",
	'ø': "o", 'æ': "ae", 'œ': "oe",
}

var searchTranslit = map[rune]string{'ä': "ae", 'ö': "oe", 'ü': "ue"}

func foldSearch(s string, translit bool) folded {
	var b strings.Builder
	at := make([]int, 0, len(s))
	i := 0
	last := byte(0)
	for _, r := range s {
		r = unicode.ToLower(r)
		out, ok := searchTranslit[r]
		if !translit || !ok {
			out, ok = searchFolds[r]
		}
		switch {
		case ok:
		case unicode.Is(unicode.Mn, r):
			out = ""
			if translit && r == '̈' && (last == 'a' || last == 'o' || last == 'u') {
				out = "e"
			}
		default:
			out = string(r)
		}
		if out != "" {
			last = out[len(out)-1]
		}
		b.WriteString(out)
		for range len(out) {
			at = append(at, i)
		}
		i++
	}
	return folded{s: b.String(), at: at}
}

// find is the rune of the original text where a term starts (-1 when the
// text does not hold it) and how it matched there: the first match as a
// word, else the first inside or at the start of a compound.
func (t searchTerm) find(plain, trans folded) (int, int) {
	at, best := -1, matchNone
	for _, p := range []struct {
		text folded
		term string
	}{{plain, t.plain}, {trans, t.trans}} {
		from := 0
		for {
			i := strings.Index(p.text.s[from:], p.term)
			if i < 0 {
				break
			}
			i += from
			switch q := t.quality(p.text.s, i, len(p.term)); {
			case q == matchFull:
				return p.text.at[i], matchFull
			case q > best:
				at, best = p.text.at[i], q
			}
			from = i + 1
		}
	}
	return at, best
}

// quality is how the term found at byte i of s (n bytes) matches: at the
// start of a word fully with an ending (a shorter word: any of at most
// maxEndingRunes letters; a word of minInnerRunes letters or more: one of
// longEndings), in part as the start of a compound; a long word also in
// part inside a word (after minHeadRunes letters of it), followed by an
// ending or the rest of a compound.
func (t searchTerm) quality(s string, i, n int) int {
	rest := s[i+n:]
	rest = rest[:wordEnd(rest)]
	k := utf8.RuneCountInString(rest)
	ending := rest == "" || t.long && longEndings[rest] || !t.long && (k <= maxEndingRunes || wordEndings[rest])
	tail := k > minTailRunes || k == minTailRunes && !strings.ContainsAny(rest[len(rest)-1:], "sen")
	if !wordStart(s, i) {
		if t.long && (ending || tail) && utf8.RuneCountInString(s[wordBegin(s, i):i]) >= minHeadRunes {
			return matchPart
		}
		return matchNone
	}
	switch {
	case ending:
		return matchFull
	case tail:
		return matchPart
	}
	return matchNone
}

// isWordRune tells whether r belongs to a word.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordStart tells whether byte i of s starts a word.
func wordStart(s string, i int) bool {
	if i == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return !isWordRune(r)
}

// wordBegin is the byte where the word holding byte i of s begins.
func wordBegin(s string, i int) int {
	for i > 0 {
		r, n := utf8.DecodeLastRuneInString(s[:i])
		if !isWordRune(r) {
			break
		}
		i -= n
	}
	return i
}

// wordEnd is the length of the word s starts with.
func wordEnd(s string) int {
	if j := strings.IndexFunc(s, func(r rune) bool { return !isWordRune(r) }); j >= 0 {
		return j
	}
	return len(s)
}

// scored is what matching found in an item: the score, the words found
// and the snippet around the first word found in the text.
type scored struct {
	score   int
	matched []string
	snippet string
}

// match scores an item: its name and its text (plain).
func match(terms []searchTerm, name, text string, snippetLen int) scored {
	text = moodle.Clip(text, maxSearchText)
	n0, n1 := foldSearch(name, false), foldSearch(name, true)
	t0, t1 := foldSearch(text, false), foldSearch(text, true)
	var s scored
	first := -1
	for _, t := range terms {
		_, inName := t.find(n0, n1)
		at, inText := t.find(t0, t1)
		// The better place counts: a word in part in the name (Abschluss-
		// klausur) and as a word in the text scores what the name does.
		w := max(placeWeight(inName, weightName), placeWeight(inText, weightText))
		if w == 0 {
			continue
		}
		s.score += w
		s.matched = append(s.matched, t.raw)
		if at >= 0 && (first < 0 || at < first) {
			first = at
		}
	}
	if len(s.matched) > 1 {
		s.score += searchMoreWords * (len(s.matched) - 1)
	}
	if first >= 0 {
		s.snippet = snippetAt(text, first, snippetLen)
	}
	return s
}

// placeWeight is the weight of a word found in a place with weight w:
// all of it as a word, half of it in part.
func placeWeight(q, w int) int {
	switch q {
	case matchFull:
		return w
	case matchPart:
		return w / 2
	}
	return 0
}

// snippetAt is about n runes of text around rune at, cut at spaces.
func snippetAt(text string, at, n int) string {
	runes := []rune(text)
	from := max(0, at-n/3)
	to := min(len(runes), from+n)
	if from > 0 {
		if sp := strings.IndexFunc(string(runes[from:at]), unicode.IsSpace); sp >= 0 {
			from += utf8.RuneCountInString(string(runes[from:at])[:sp]) + 1
		}
	}
	if to < len(runes) {
		if sp := strings.LastIndexFunc(string(runes[at:to]), unicode.IsSpace); sp > 0 {
			to = at + utf8.RuneCountInString(string(runes[at:to])[:sp])
		}
	}
	out := strings.Join(strings.Fields(string(runes[from:to])), " ")
	if from > 0 {
		out = "…" + out
	}
	if to < len(runes) {
		out += "…"
	}
	return out
}

// searchQuery is a checked search: the words, the kinds and how to
// answer.
type searchQuery struct {
	terms   []searchTerm
	kinds   map[string]bool
	full    bool
	snippet int
}

func (q searchQuery) want(kinds ...string) bool {
	return slices.ContainsFunc(kinds, func(k string) bool { return q.kinds[k] })
}

func (c *call) search(k *kit, in searchIn) (any, error) {
	q := searchQuery{terms: parseQuery(in.Query), kinds: map[string]bool{}, full: wantsFull(in.Detail), snippet: snippetRunes}
	if len(q.terms) == 0 {
		return nil, errSearchQuery
	}
	if q.full {
		q.snippet *= 2
	}
	kinds := in.Kinds
	if len(kinds) == 0 {
		kinds = searchKinds
	}
	for _, kd := range kinds {
		q.kinds[kd] = true
	}
	limit := cmp.Or(in.Limit, defaultSearchHits)
	// A timeout keeps the hits read before it (partialTools, set here so
	// the search's own file stays the place to read it).
	c.partial = true
	// Files are read only for the file kind, and only for a caller who
	// may read them with moodle_read_file.
	withFiles, filesOff := in.IncludeFiles && q.want(kindFile), ""
	if withFiles {
		ok, err := k.readFileAllowed(c)
		switch {
		case err != nil:
			withFiles, filesOff = false, filesCheckNote
		case !ok:
			withFiles, filesOff = false, noFilesNote
		}
	}
	cs, view, err := c.termCourses(in.CourseID, in.termIn, k.now().UTC(), termCurrent, q.full)
	if err != nil {
		return nil, err
	}
	if view.Truncated {
		view.Note = strings.Replace(view.Note, capNote(view.Omitted), searchCapNote(view.Omitted), 1)
	}
	out := searchOut{Query: in.Query, Sort: cmp.Or(in.Sort, sortRelevance), Term: view, Hits: []searchHit{}}
	for _, t := range q.terms {
		out.Words = append(out.Words, t.raw)
	}
	out.Note = filesOff
	if len(cs) == 0 {
		return out, nil
	}
	var probs problems
	idx, err := c.searchIndex(cs, q, withFiles, &probs)
	if err != nil {
		return nil, err
	}
	hits := idx.hits
	if q.want(kindDiscussion) {
		more, omitted, err := c.searchDiscussions(idx, q, &probs)
		if err != nil {
			return nil, err
		}
		hits = append(hits, more...)
		out.DiscussionsOmitted = omitted
		out.Truncated = omitted > 0
		if omitted > 0 {
			out.Note = joinNote(out.Note, forumsNote(omitted, in.CourseID > 0))
		}
	}
	if q.want(kindEntry) {
		more, omitted, err := c.searchEntries(idx, q, &probs)
		if err != nil {
			return nil, err
		}
		hits = append(hits, more...)
		if out.EntriesOmitted = omitted; omitted > 0 {
			out.Truncated = true
			out.Note = joinNote(out.Note, "The entries of "+strconv.Itoa(omitted)+" glossaries and wikis were not searched: at most "+
				strconv.Itoa(maxSearchBooks)+" are read, the newest courses' first.")
		}
	}
	if withFiles {
		more, files := c.searchInFiles(k, idx, q, &probs)
		hits = append(hits, more...)
		out.Files = files
		if files.Skipped > 0 {
			out.Note = joinNote(out.Note, filesNote(files, c.late != nil, in.CourseID > 0))
		}
	}
	sortHits(hits, out.Sort)
	out.Found = len(hits)
	if out.Found == 0 {
		out.Note = joinNote(out.Note, nothingNote(in, q, view))
	}
	if len(hits) > limit {
		hits = hits[:limit]
		out.Truncated = true
	}
	for i := range hits {
		if !q.full {
			hits[i].Type, hits[i].Matched, hits[i].Score = "", nil, 0
		}
	}
	out.Hits = append(out.Hits, hits...)
	out.failed(probs)
	return out, nil
}

// forumsNote says how many forums' discussions were not read, and how
// to reach them.
func forumsNote(omitted int, course bool) string {
	n := strconv.Itoa(omitted) + " forums were"
	if omitted == 1 {
		n = "1 forum was"
	}
	how := " (give a courseId, or a term or semester that matches fewer courses)."
	if course {
		how = "."
	}
	return "The discussions of " + n + " not searched: at most " + strconv.Itoa(maxSearchForums) +
		" forums are read, the newest courses' first, news forums first in each course" + how
}

// nothingNote is the hint of a search without hits: a wider term, other
// words (the course's language), the text inside files.
func nothingNote(in searchIn, q searchQuery, view termView) string {
	var try []string
	if in.CourseID == 0 && view.Name != termAll {
		try = append(try, `term "all" for older courses`)
	}
	try = append(try, "other words or the course's language (Klausur, Prüfung for exam)")
	if !in.IncludeFiles && q.want(kindFile) {
		try = append(try, "includeFiles to search inside files")
	}
	return "Nothing found; try " + strings.Join(try, ", ") + "."
}

// filesNote says that includeFiles left files out: the time ran out
// (late) or the budget was used. courseId is advised only when none was
// given.
func filesNote(files *searchFiles, late, course bool) string {
	read := "Only " + strconv.Itoa(files.Read) + " files were searched inside"
	if files.Read == 1 {
		read = "Only 1 file was searched inside"
	}
	more := strconv.Itoa(files.Skipped) + " more were not."
	if files.Skipped == 1 {
		more = "1 more was not."
	}
	narrow := " Narrow the search with courseId or words that name the file, or read a file with " + ToolReadFile + "."
	if course {
		narrow = " Narrow the search with words that name the file, or read a file with " + ToolReadFile + "."
	}
	if late {
		return read + " before the time ran out; " + more + narrow
	}
	return read + " (the budget is " + strconv.Itoa(maxSearchFiles) + " files and " + strconv.Itoa(maxSearchBytes>>20) +
		" MB, scripts, slides, tutorials, solutions and sheets first); " + more + narrow
}

// sortHits orders hits by score (relevance) or by their latest date
// (newest; undated last), the other as the tie-break.
func sortHits(hits []searchHit, by string) {
	slices.SortStableFunc(hits, func(a, b searchHit) int {
		byScore, byTime := cmp.Compare(b.Score, a.Score), cmp.Compare(b.sortTime, a.sortTime)
		if by == sortNewest {
			return cmp.Or(byTime, byScore)
		}
		return cmp.Or(byScore, byTime)
	})
}

// searchIndex is what one batch read of the courses gave: the hits of
// the sections, activities, labels, pages and file names, and what the
// discussion and file searches need.
type searchIndex struct {
	hits   []searchHit
	forums []searchForum
	files  []searchFile
	books  []searchBook
}

// searchForum is a forum whose discussions may be searched.
type searchForum struct {
	id     int64
	news   bool
	course moodle.Course
	name   string
}

// searchFile is a file of a course: a candidate of includeFiles.
type searchFile struct {
	course   moodle.Course
	section  string
	activity string
	cmid     int64
	file     moodle.File
	times    moodle.FileTimes
	prefer   int
}

// searchIndex reads the courses in one batch: their contents, the
// activities' own descriptions (*_by_courses, assignments) and forums.
func (c *call) searchIndex(cs []moodle.Course, q searchQuery, files bool, probs *problems) (*searchIndex, error) {
	ids := courseIDs(cs)
	var reqs []moodle.Req
	if q.want(kindSection, kindActivity, kindLabel, kindPage, kindEntry, kindFile) || files {
		for _, co := range cs {
			reqs = append(reqs, moodle.ContentsReq(co.ID, 0))
		}
	}
	if q.want(kindActivity, kindPage) {
		for _, fn := range []string{moodle.FnPages, moodle.FnResources, moodle.FnFolders, moodle.FnURLs, moodle.FnQuizzes} {
			reqs = append(reqs, moodle.ByCoursesReq(fn, ids))
		}
		reqs = append(reqs, moodle.AssignmentsReq(ids))
	}
	if q.want(kindActivity, kindDiscussion) {
		reqs = append(reqs, moodle.ForumsReq(ids))
	}
	var asked [][]int64
	if q.want(kindCourse) {
		var more []moodle.Req
		more, asked = c.courseTextReqs(ids)
		reqs = append(reqs, more...)
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, err
	}
	byID := map[int64]moodle.Course{}
	for _, co := range cs {
		byID[co.ID] = co
	}
	intros := map[int64]moodle.Intro{}
	idx := &searchIndex{}
	var contents, blocks []moodle.Res
	fields := map[int64]moodle.CourseInfo{}
	for _, r := range res {
		switch r.Function {
		case moodle.FnContents:
			contents = append(contents, r)
		case moodle.FnCourseBlocks:
			blocks = append(blocks, r)
		case moodle.FnCoursesByField:
			addCourseFields(fields, r, asked[0], probs)
			asked = asked[1:]
		case moodle.FnAssignments:
			m, err := moodle.AssignmentsByCourse(r)
			if err != nil {
				probs.add("assignment descriptions", err)
			}
			changed := moodle.AssignmentTimes(r)
			for _, as := range m {
				for _, a := range as {
					intros[a.CMID] = moodle.Intro{CMID: a.CMID, Course: a.Course, Intro: a.Intro, Modified: changed[a.CMID]}
				}
			}
		case moodle.FnForums:
			fs, err := moodle.Forums(r)
			if err != nil {
				probs.add("forums", err)
			}
			for _, f := range fs {
				co, ok := byID[f.Course]
				if !ok {
					continue // not a course of this search
				}
				intros[f.CMID] = moodle.Intro{CMID: f.CMID, Course: f.Course, Intro: f.Intro}
				idx.forums = append(idx.forums, searchForum{id: f.ID, news: f.Type == "news", course: co, name: f.Name})
			}
		default:
			m, err := moodle.Intros(r)
			if err != nil {
				probs.add(strings.TrimSuffix(strings.TrimPrefix(r.Function, "mod_"), "_by_courses")+" descriptions", err)
			}
			for id, it := range m {
				if _, ok := byID[it.Course]; ok {
					intros[id] = it
				}
			}
		}
	}
	for i, r := range contents {
		c.indexContents(idx, cs[i], r, intros, q, probs)
	}
	if q.want(kindCourse) {
		c.indexCourses(idx, cs, fields, blocks, q, probs)
	}
	return idx, nil
}

// courseTextReqs are the requests of the courses' own texts: their
// fields (summary, custom fields) by ids in chunks (asked), and their
// blocks, each where the site offers the function.
func (c *call) courseTextReqs(ids []int64) (reqs []moodle.Req, asked [][]int64) {
	if c.ws.Has(moodle.FnCoursesByField) {
		for chunk := range slices.Chunk(ids, maxInfoIDs) {
			reqs = append(reqs, moodle.CoursesByIDsReq(chunk))
			asked = append(asked, chunk)
		}
	}
	if c.ws.Has(moodle.FnCourseBlocks) {
		for _, id := range ids {
			reqs = append(reqs, moodle.CourseBlocksReq(id))
		}
	}
	return reqs, asked
}

// addCourseFields adds the courses of one fields answer to fields.
func addCourseFields(fields map[int64]moodle.CourseInfo, r moodle.Res, asked []int64, probs *problems) {
	m, err := moodle.CourseInfos(r, asked)
	if err != nil {
		probs.add("course fields", err)
	}
	maps.Copy(fields, m)
}

// indexCourses adds the hits of the courses' own texts; blocks are the
// blocks answers in the courses' order.
func (c *call) indexCourses(idx *searchIndex, cs []moodle.Course, fields map[int64]moodle.CourseInfo, blocks []moodle.Res,
	q searchQuery, probs *problems,
) {
	for i, co := range cs {
		var bs []moodle.Block
		if i < len(blocks) {
			var err error
			if bs, err = moodle.Blocks(blocks[i]); err != nil && !moodle.Refused(err) {
				probs.add(cmp.Or(co.ShortName, co.FullName)+" blocks", err)
			}
		}
		c.indexCourse(idx, co, fields[co.ID], bs, q)
	}
}

// indexCourse adds the hits of a course's own texts: its summary, its
// text blocks (only blocks of type html: the others are lists Moodle
// makes, of events, people or links) and its custom fields.
func (c *call) indexCourse(idx *searchIndex, co moodle.Course, info moodle.CourseInfo, blocks []moodle.Block, q searchQuery) {
	course := cmp.Or(co.ShortName, co.FullName)
	link := c.ws.Base.String() + "/course/view.php?id=" + strconv.FormatInt(co.ID, 10)
	add := func(name, text string) {
		if m := match(q.terms, name, text, q.snippet); m.score > 0 {
			idx.hits = append(idx.hits, searchHit{CourseID: co.ID, Course: course, Kind: kindCourse, Name: name,
				Link: link, Snippet: m.snippet, Matched: m.matched, Score: m.score})
		}
	}
	add("Course summary", moodle.HTMLText(cmp.Or(co.Summary, info.Summary)))
	for _, b := range blocks {
		if b.Name != "html" {
			continue
		}
		text := strings.TrimSpace(moodle.HTMLText(b.Contents.Content) + "\n" + moodle.HTMLText(b.Contents.Footer))
		add(cmp.Or(strings.TrimSpace(moodle.HTMLText(b.Contents.Title)), "Text block"), text)
	}
	for _, f := range info.CustomFields {
		if v := strings.TrimSpace(moodle.HTMLText(f.Value)); v != "" {
			add(cmp.Or(strings.TrimSpace(f.Name), "Course field"), v)
		}
	}
}

// indexContents adds the hits of one course's contents and its file
// candidates.
func (c *call) indexContents(idx *searchIndex, co moodle.Course, r moodle.Res, intros map[int64]moodle.Intro, q searchQuery, probs *problems) {
	course := cmp.Or(co.ShortName, co.FullName)
	secs, err := moodle.DecodeSections(r)
	if err != nil {
		probs.add(course+" contents", err)
		return
	}
	times := moodle.ContentTimes(r)
	site := c.ws.Base.String()
	for _, s := range secs {
		secName := cmp.Or(strings.TrimSpace(s.Name), "Section "+strconv.Itoa(s.Section))
		// The section's own page (course/section.php, Moodle 4.4 and
		// later) shows it, its summary and its labels.
		secLink := site + "/course/section.php?id=" + strconv.FormatInt(s.ID, 10)
		if q.want(kindSection) {
			if m := match(q.terms, s.Name, moodle.HTMLText(s.Summary), q.snippet); m.score > 0 {
				idx.hits = append(idx.hits, searchHit{CourseID: co.ID, Course: course, Section: secName, Kind: kindSection, Name: secName,
					Link: secLink, Snippet: m.snippet, Matched: m.matched, Score: m.score})
			}
		}
		for _, mod := range s.Modules {
			t := times[mod.ID]
			if mod.URL == "" {
				// A label has no page of its own.
				mod.URL = secLink
			}
			c.indexModule(idx, co, secName, mod, t, intros[mod.ID], q)
			if (mod.ModName == moodle.ModGlossary || mod.ModName == moodle.ModWiki) && (mod.UserVisible == nil || bool(*mod.UserVisible)) {
				idx.books = append(idx.books, searchBook{course: co, mod: mod.ModName, name: mod.Name, cmid: mod.ID, instance: mod.Instance})
			}
			if mod.ModName == "page" {
				// A page's own files (its content as index.html) are
				// the page, searched above from mod_page's content.
				continue
			}
			for _, f := range mod.Contents {
				if f.Type != "file" || f.FileURL == "" {
					continue
				}
				ft := t.Files[f.FileURL]
				if q.want(kindFile) {
					if m := match(q.terms, f.FileName, "", q.snippet); m.score > 0 {
						h := searchHit{CourseID: co.ID, Course: course, Section: secName, Kind: kindFile, Name: f.FileName, Activity: mod.Name,
							CMID: mod.ID, FileURL: moodle.RedactURL(f.FileURL), Type: mod.ModName, Matched: m.matched, Score: m.score}
						c.dated(&h, ft.Created, cmp.Or(ft.Modified, f.TimeModified))
						idx.hits = append(idx.hits, h)
					}
				}
				sf := searchFile{course: co, section: secName, activity: mod.Name, cmid: mod.ID, file: f, times: ft}
				idx.files = append(idx.files, sf)
			}
		}
	}
}

// indexModule adds the hit of one activity or label: its name, the
// description the course page shows, its own description and a page's
// content.
func (c *call) indexModule(idx *searchIndex, co moodle.Course, secName string, mod moodle.Module, t moodle.ModuleTimes, it moodle.Intro, q searchQuery) {
	kind := kindActivity
	switch mod.ModName {
	case "label":
		kind = kindLabel
	case "page":
		kind = kindPage
	}
	if !q.want(kind) {
		return
	}
	name := mod.Name
	parts := []string{moodle.HTMLText(mod.Description)}
	if it.Intro != "" && it.Intro != mod.Description {
		parts = append(parts, moodle.HTMLText(it.Intro))
	}
	if kind == kindLabel {
		// A label's name is the start of its text.
		name = ""
	}
	if kind == kindPage {
		parts = append(parts, moodle.HTMLText(it.Content))
	}
	m := match(q.terms, name, strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), "\n"), q.snippet)
	if m.score == 0 {
		return
	}
	hitName := mod.Name
	if kind == kindLabel {
		// Moodle names a label by its text with the paragraphs run
		// together (KlausurAm 3. Februar): the text with spaces reads.
		hitName = cmp.Or(moodle.Clip(strings.Join(strings.Fields(parts[0]), " "), maxLabelName), mod.Name)
	}
	h := searchHit{CourseID: co.ID, Course: cmp.Or(co.ShortName, co.FullName), Section: secName, Kind: kind,
		Name: moodle.Clip(hitName, 200), CMID: mod.ID, Link: moodle.RedactURL(mod.URL), Snippet: m.snippet, Type: mod.ModName,
		Matched: m.matched, Score: m.score}
	c.dated(&h, t.Added, max(t.Modified, it.Modified))
	idx.hits = append(idx.hits, h)
}

// dated sets a hit's dates; the latest is what newest sorts by.
func (c *call) dated(h *searchHit, added, modified int64) {
	h.Added, h.Modified = c.at(added), c.at(modified)
	h.sortTime = max(added, modified)
}

// searchDiscussions reads the newest discussions of the courses' forums
// (the newest courses' first, news forums first in each course, at most
// maxSearchForums) in one batch and matches their subjects and first
// posts. Course by course: the news forums of many older courses must
// not crowd out the current course's discussion forum.
func (c *call) searchDiscussions(idx *searchIndex, q searchQuery, probs *problems) ([]searchHit, int, error) {
	forums := slices.Clone(idx.forums)
	slices.SortStableFunc(forums, func(a, b searchForum) int {
		news := func(f searchForum) int {
			if f.news {
				return 0
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.course.StartDate, a.course.StartDate), cmp.Compare(a.course.ID, b.course.ID), cmp.Compare(news(a), news(b)))
	})
	omitted := 0
	if len(forums) > maxSearchForums {
		omitted, forums = len(forums)-maxSearchForums, forums[:maxSearchForums]
	}
	reqs := make([]moodle.Req, 0, len(forums))
	for _, f := range forums {
		reqs = append(reqs, moodle.DiscussionsReq(f.id, 0, searchDiscussions))
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, 0, err
	}
	site := c.ws.Base.String()
	var hits []searchHit
	for i, f := range forums {
		ds, err := moodle.Discussions(res[i])
		if err != nil {
			probs.add(f.name+" discussions", err)
			continue
		}
		for _, d := range ds {
			subject := cmp.Or(strings.TrimSpace(d.Subject), strings.TrimSpace(d.Name))
			m := match(q.terms, subject, moodle.HTMLText(d.Message), q.snippet)
			if m.score == 0 {
				continue
			}
			h := searchHit{CourseID: f.course.ID, Course: cmp.Or(f.course.ShortName, f.course.FullName), Section: moodle.Clip(f.name, 200),
				Kind: kindDiscussion, Name: moodle.Clip(subject, 200), DiscussionID: d.DiscussionID(), ForumID: f.id,
				Link: site + "/mod/forum/discuss.php?d=" + strconv.FormatInt(d.DiscussionID(), 10), Snippet: m.snippet,
				Type: "forum", Matched: m.matched, Score: m.score}
			c.dated(&h, d.Created, d.TimeModified)
			hits = append(hits, h)
		}
	}
	return hits, omitted, nil
}

// searchInFiles reads the files includeFiles may (the budget) and
// matches their outline titles and text. The files that name a word of
// the query or look like scripts, slides, tutorials, solutions or sheets
// come first, then the newest.
func (c *call) searchInFiles(k *kit, idx *searchIndex, q searchQuery, probs *problems) ([]searchHit, *searchFiles) {
	var gate *fileGate
	if k.reg != nil {
		gate = k.reg.files
	}
	var cands []searchFile
	for _, f := range idx.files {
		kind := doctext.Detect(f.file.FileName, f.file.MimeType, nil)
		if kind == "" || kind == "image" || kind == doctext.KindArchive {
			continue
		}
		f.prefer = filePreference(f, q.terms)
		cands = append(cands, f)
	}
	slices.SortStableFunc(cands, func(a, b searchFile) int {
		return cmp.Or(cmp.Compare(b.prefer, a.prefer), cmp.Compare(max(b.times.Modified, b.file.TimeModified),
			max(a.times.Modified, a.file.TimeModified)))
	})
	files := &searchFiles{}
	var hits []searchHit
	used := int64(0)
	// tried counts the downloads, failed ones too: a failed download
	// takes its place in the budget, so broken links cannot make the
	// search download without end.
	tried := 0
	for _, f := range cands {
		size := f.file.FileSize
		if tried == maxSearchFiles || size > maxFileBytes || used+max(size, 0) > maxSearchBytes || c.ctx.Err() != nil {
			files.Skipped++
			continue
		}
		path, err := moodle.FilePath(c.ws.Base, f.file.FileURL)
		if err != nil {
			continue // not a file of this site
		}
		// A file read lately at this version: its text, without a
		// download (textcache.go).
		key, cacheable := "", size > 0
		if cacheable {
			key, cacheable = c.cacheKey(k.reg, "text-cache", path, "", f.file.TimeModified, size)
		}
		if cacheable {
			if ct, ok := k.reg.texts.get(key); ok {
				files.Read++
				files.Names = append(files.Names, f.file.FileName)
				hits = append(hits, c.fileHits(f, ct.doc, q)...)
				continue
			}
		}
		// The registry's budget of file reads (as moodle_read_file): the
		// text inside files is an extra, so a search does not wait for it.
		if !gate.tryAcquire(maxFileBytes) {
			probs.add(moodle.Clip(f.file.FileName, 200), errFilesBusy)
			files.Skipped++
			continue
		}
		tried++
		data, err := c.ws.File(c.ctx, path, maxFileBytes)
		if err != nil {
			gate.release(maxFileBytes)
			if isTimeout(err) {
				// The deadline ends the search here: the hits read so
				// far are answered, marked incomplete (c.late).
				c.late = err
			}
			probs.add(moodle.Clip(f.file.FileName, 200), err)
			continue
		}
		used += int64(len(data.Data))
		files.Read++
		files.Names = append(files.Names, f.file.FileName)
		d, err := doctext.Extract(c.ctx, data.Data, f.file.FileName, data.MIME, doctext.DefaultLimits())
		gate.release(maxFileBytes)
		if err != nil {
			probs.add(moodle.Clip(f.file.FileName, 200), docError(err))
			continue
		}
		if cacheable {
			k.reg.texts.put(key, cachedText{doc: d, name: data.Name, bytes: len(data.Data)}, d.Size())
		}
		hits = append(hits, c.fileHits(f, d, q)...)
	}
	files.MB = float64(used*10>>20) / 10
	return hits, files
}

// filePreference ranks a file for includeFiles: a word of the query in
// its name, its activity's or its section's counts most, a name that
// marks a script, slides, a tutorial, a solution or a sheet next.
func filePreference(f searchFile, terms []searchTerm) int {
	names := f.file.FileName + " " + f.activity + " " + f.section
	n0, n1 := foldSearch(names, false), foldSearch(names, true)
	p := 0
	for _, t := range terms {
		if _, q := t.find(n0, n1); q != matchNone {
			p += 4
		}
	}
	for _, h := range fileHints {
		if strings.Contains(n0.s, h) || strings.Contains(n1.s, h) {
			p += 2
			break
		}
	}
	return p
}

// maxFileFinds caps the places of a file kept per form of a word, counted
// after the word check (fileHits): places where only the letters match
// (Example for exam) do not use up the cap.
const maxFileFinds = 8 * maxFileHits

// findForms are the forms of a term doctext.Find looks for: Find folds
// umlauts to their base letters only (ü: u), so a term is also looked
// for written out (Prüfung: pruefung) and, typed written out, with the
// base letter (Pruefung: prufung).
func (t searchTerm) findForms() []string {
	forms := []string{t.raw}
	if t.trans != t.plain {
		forms = append(forms, t.trans)
	}
	r := strings.NewReplacer("ae", "a", "oe", "o", "ue", "u")
	if base := r.Replace(t.plain); base != t.plain {
		forms = append(forms, base)
	}
	return forms
}

// fileHits are the best hits of one file: outline entries whose titles
// hold a word, then places in the text (doctext.Find per word and form).
func (c *call) fileHits(f searchFile, d *doctext.Doc, q searchQuery) []searchHit {
	base := searchHit{CourseID: f.course.ID, Course: cmp.Or(f.course.ShortName, f.course.FullName), Section: f.section, Kind: kindFile,
		Name: f.file.FileName, Activity: f.activity, CMID: f.cmid, FileURL: moodle.RedactURL(f.file.FileURL), Type: d.Kind}
	created, modified := f.times.Created, cmp.Or(f.times.Modified, f.file.TimeModified)
	var hits []searchHit
	seen := map[[2]int]bool{}
	outline, _ := d.Outline(maxOutline)
	for _, s := range outline {
		m := match(q.terms, s.Title, "", q.snippet)
		if m.score == 0 || seen[[2]int{s.Index, 0}] {
			continue
		}
		seen[[2]int{s.Index, 0}] = true
		h := base
		h.Part = &filePart{Section: s.Index, Title: s.Title, Unit: d.Unit, From: s.From, To: s.To}
		h.Matched, h.Score = m.matched, m.score
		c.dated(&h, created, modified)
		hits = append(hits, h)
	}
	// last is the hit of a text place by its snippet: the same line on
	// the next unit (a slide header) widens that hit's range instead of
	// taking another of the file's places.
	last := map[string]int{}
	for _, t := range q.terms {
		for _, form := range t.findForms() {
			for _, fh := range t.findInFile(d, form) {
				key := [2]int{fh.Section, fh.Unit}
				if seen[key] || seen[[2]int{fh.Section, 0}] && fh.Section > 0 {
					continue
				}
				seen[key] = true
				if i, ok := last[fh.Snippet]; ok && hits[i].Part.To == fh.Unit-1 {
					hits[i].Part.To = fh.Unit
					continue
				}
				m := match(q.terms, fh.Title, fh.Snippet, q.snippet)
				if !slices.Contains(m.matched, t.raw) {
					// A phrase that goes on in the next line.
					m.matched = append(m.matched, t.raw)
					m.score += weightText + min(len(m.matched)-1, 1)*searchMoreWords
				}
				h := base
				h.Part = &filePart{Section: fh.Section, Title: fh.Title, Unit: d.Unit, From: fh.Unit, To: fh.Unit}
				h.Snippet, h.Matched, h.Score = fh.Snippet, m.matched, m.score
				c.dated(&h, created, modified)
				last[fh.Snippet] = len(hits)
				hits = append(hits, h)
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b searchHit) int { return cmp.Compare(b.Score, a.Score) })
	return hits[:min(len(hits), maxFileHits)]
}

// findInFile are the places of a file where the term matches in one form
// (doctext.Find), at most maxFileFinds. Find matches letters (and a
// phrase's words anywhere on a line): a place counts only where the term
// matches as everywhere else in the search, checked before the cap. Find
// is asked for maxFileFinds places first and for all of them (one per
// line of the file at most) only when too few of those passed.
func (t searchTerm) findInFile(d *doctext.Doc, form string) []doctext.Hit {
	found, total := d.Find(form, maxFileFinds)
	var out []doctext.Hit
	for range 2 {
		out = out[:0]
		for _, fh := range found {
			if match([]searchTerm{t}, fh.Title, fh.Snippet, 0).score > 0 || t.endsLine(fh.Snippet) {
				out = append(out, fh)
				if len(out) == maxFileFinds {
					return out
				}
			}
		}
		if total <= len(found) {
			break
		}
		found, _ = d.Find(form, 0)
	}
	return out
}

// endsLine tells whether a line ends with the first words of a phrase
// (Find found the rest at the start of the next line). A line that holds
// every word of the phrase is one Find gave for its words apart: no.
func (t searchTerm) endsLine(line string) bool {
	plain, trans := strings.Fields(t.plain), strings.Fields(t.trans)
	if len(plain) < 2 || len(trans) != len(plain) {
		return false
	}
	lp := strings.Join(strings.Fields(foldSearch(line, false).s), " ")
	lt := strings.Join(strings.Fields(foldSearch(line, true).s), " ")
	holds := func(w string) bool { return strings.Contains(lp, w) || strings.Contains(lt, w) }
	if !slices.ContainsFunc(plain, func(w string) bool { return !holds(w) }) {
		return false
	}
	for k := len(plain) - 1; k >= 1; k-- {
		for _, p := range [][2]string{{lp, strings.Join(plain[:k], " ")}, {lt, strings.Join(trans[:k], " ")}} {
			if strings.HasSuffix(p[0], p[1]) && wordStart(p[0], len(p[0])-len(p[1])) {
				return true
			}
		}
	}
	return false
}
