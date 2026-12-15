// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Section is one entry of the outline.
type Section struct {
	// Index numbers the entries from 1 (Read takes it).
	Index int    `json:"index"`
	Title string `json:"title"`
	Level int    `json:"level"`
	// From and To are the first and last page, slide, sheet or line.
	From int `json:"from"`
	To   int `json:"to"`
	// Preview is the start of the section's text.
	Preview string `json:"preview,omitempty"`
	// Tokens estimates the section's text.
	Tokens int `json:"cost"`
	// ImageHeavy: a page or slide of the range shows images and holds
	// little text.
	ImageHeavy bool `json:"imageHeavy,omitempty"`
	// start and end are the lines [start, end).
	start, end int
}

// heading is a line that starts a section.
type heading struct {
	line  int
	level int
	title string
}

var (
	// reExercise: "Aufgabe 3", "Exercise 2.1:", "Task 4 (10 points)",
	// "Übungsaufgabe H2".
	reExHead = `(?i)^(?:aufgabe|übungsaufgabe|übung|hausaufgabe|präsenzaufgabe|tutoriumsaufgabe|` +
		`zusatzaufgabe|bonusaufgabe|exercise|task|problem|question|frage|assignment)\s*[A-Z]?\d+[a-z]?(?:\.\d+)*`
	reExercise = regexp.MustCompile(reExHead + `(?:\s*[:.)(\-–—]|\s|$)`)
	reExStart  = regexp.MustCompile(reExHead + `(?:\s*\([^)]{0,40}\))?`)
	// reSubtask: "a)", "(b)", "Teil c)", "Teilaufgabe d".
	reSubtask = regexp.MustCompile(`(?i)^(?:\(?[a-h]\)|\([ivx]{1,4}\)|[ivx]{1,4}\)|teil(?:aufgabe)?\s+[a-h]\)?)(?:\s|$)`)
	// reNumbered: "2.3 Linear maps", "1 Introduction".
	reNumbered = regexp.MustCompile(`^(\d{1,2}(?:\.\d{1,2}){0,3})\.?\s+\p{L}`)
)

// isExerciseTitle tells whether a title names an exercise.
func isExerciseTitle(s string) bool { return reExercise.MatchString(strings.TrimSpace(s)) }

// outline builds the sections of a document.
func outline(d *Doc) []Section {
	if len(d.lines) == 0 {
		return nil
	}
	hs := explicitHeadings(d)
	ex := exerciseHeadings(d.lines)
	switch {
	case len(hs) == 0 && len(ex) > 0:
		hs = ex
	case len(hs) == 0:
		hs = numberedHeadings(d.lines)
	default:
		hs = mergeExercises(hs, ex)
	}
	if len(hs) == 0 && d.Unit != UnitLine {
		hs = unitHeadings(d)
	}
	if len(hs) == 0 {
		hs = blockHeadings(d.lines)
	}
	slices.SortStableFunc(hs, func(a, b heading) int {
		if a.line != b.line {
			return a.line - b.line
		}
		return a.level - b.level
	})
	hs = slices.CompactFunc(hs, func(a, b heading) bool { return a.line == b.line && a.title == b.title })
	return sections(d, hs)
}

// explicitHeadings are the headings the format names: heading lines and
// marks (PDF bookmarks) placed on the line that carries their title, else
// on the first line of their unit.
func explicitHeadings(d *Doc) []heading {
	var hs []heading
	for i, l := range d.lines {
		if l.level > 0 {
			title := strings.TrimSpace(l.text)
			if d.titles != nil {
				title = d.titles(l.text)
			}
			hs = append(hs, heading{line: i, level: l.level, title: clip(title, 120)})
		}
	}
	if len(d.marks) == 0 {
		return withPages(d, hs)
	}
	first, placed := map[int]int{}, map[int]int{}
	for i := len(d.lines) - 1; i >= 0; i-- {
		first[d.lines[i].unit] = i
	}
	for _, m := range d.marks {
		at, ok := first[m.unit]
		if !ok {
			// A bookmark to a page without text: the next page with text.
			at = -1
			for i, l := range d.lines {
				if l.unit > m.unit {
					at = i
					break
				}
			}
			if at < 0 {
				continue
			}
		}
		// Bookmarks of one page come in text order: look from the last
		// one placed on.
		from := max(at, placed[d.lines[at].unit])
		want := strings.TrimSpace(reLeadNum.ReplaceAllString(fold(m.title), ""))
		for i := from; i < len(d.lines) && d.lines[i].unit == d.lines[at].unit && want != ""; i++ {
			t := strings.TrimSpace(reLeadNum.ReplaceAllString(fold(d.lines[i].text), ""))
			if t != "" && (strings.HasPrefix(t, want) || strings.HasPrefix(want, t) && len(t) > 3) {
				from = i
				break
			}
		}
		placed[d.lines[at].unit] = from
		hs = append(hs, heading{line: from, level: m.level, title: clip(m.title, 120)})
	}
	return withPages(d, hs)
}

// reLeadNum is the number in front of a heading ("2.1 ").
var reLeadNum = regexp.MustCompile(`^\s*\d+(?:\.\d+)*\.?\s+`)

// withPages gives the pages of a PDF whose bookmarks are sparse (fewer
// than one per two pages, as slide decks with section bookmarks have)
// entries of their own under the bookmark they fall in.
func withPages(d *Doc, hs []heading) []heading {
	slides := d.Unit == UnitSlide
	if !slides && (d.Kind != KindPDF || len(d.marks) == 0 || len(d.units) < 2*len(d.marks)) {
		return hs
	}
	sorted := slices.Clone(hs)
	slices.SortStableFunc(sorted, func(a, b heading) int { return a.line - b.line })
	has := map[int]bool{}
	for _, h := range hs {
		has[d.lines[h.line].unit] = true
	}
	for _, h := range unitHeadings(d) {
		u := d.lines[h.line].unit
		if has[u] {
			continue
		}
		lv := 1
		for _, s := range sorted {
			if s.line > h.line || slides {
				break
			}
			lv = s.level + 1
		}
		hs = append(hs, heading{line: h.line, level: lv, title: h.title})
	}
	return hs
}

// exerciseHeadings finds exercises (level 1) and their subtasks (level 2).
func exerciseHeadings(ls []line) []heading {
	var hs []heading
	in := false
	for i, l := range ls {
		t := strings.TrimSpace(l.text)
		if t == "" || utf8.RuneCountInString(t) > 160 && !reExercise.MatchString(t) {
			continue
		}
		switch {
		case reExercise.MatchString(t):
			hs = append(hs, heading{line: i, level: 1, title: exerciseTitle(t)})
			in = true
		case in && reSubtask.MatchString(t):
			hs = append(hs, heading{line: i, level: 2, title: clip(t, 80)})
		}
	}
	return hs
}

// exerciseTitle is the head of an exercise line: "Aufgabe 1 (4
// Punkte)", or with a name after a colon or dash up to about 40
// characters ("Aufgabe 2: Matrizen").
func exerciseTitle(t string) string {
	head := reExStart.FindString(t)
	rest := strings.TrimSpace(t[len(head):])
	if rest == "" || !strings.ContainsAny(rest[:1], ":–—-.") {
		return strings.TrimSpace(head)
	}
	words := strings.Fields(rest)
	out := strings.TrimSpace(head)
	for i, w := range words {
		if i > 0 && utf8.RuneCountInString(out)+len(w) > 40 {
			break
		}
		if i == 0 {
			out += w
		} else {
			out += " " + w
		}
	}
	return strings.TrimRight(out, " .,;")
}

// mergeExercises adds the exercises and subtasks the explicit headings do
// not cover, one level below the heading they fall under.
func mergeExercises(hs, ex []heading) []heading {
	if len(ex) == 0 {
		return hs
	}
	at := map[int]bool{}
	for _, h := range hs {
		at[h.line] = true
	}
	sorted := slices.Clone(hs)
	slices.SortStableFunc(sorted, func(a, b heading) int { return a.line - b.line })
	out := hs
	for _, e := range ex {
		if at[e.line] {
			continue
		}
		base, exTitled := 0, false
		for _, h := range sorted {
			if h.line > e.line {
				break
			}
			base, exTitled = h.level, isExerciseTitle(h.title)
		}
		lv := base + e.level
		if exTitled {
			lv = base + e.level - 1
			if e.level == 1 {
				lv = base // a sibling exercise the bookmarks missed
			}
		}
		out = append(out, heading{line: e.line, level: max(lv, 1), title: e.title})
	}
	return out
}

// numberedHeadings finds short numbered lines ("2.3 Linear maps").
func numberedHeadings(ls []line) []heading {
	var hs []heading
	for i, l := range ls {
		t := strings.TrimSpace(l.text)
		m := reNumbered.FindStringSubmatch(t)
		if m == nil || utf8.RuneCountInString(t) > 80 || strings.ContainsAny(t[len(t)-1:], ".,;:") ||
			len(strings.Fields(t)) > 12 {
			continue
		}
		hs = append(hs, heading{line: i, level: strings.Count(m[1], ".") + 1, title: t})
	}
	if len(hs) < 2 {
		return nil
	}
	return hs
}

// flatTitle is the length of a title in a flat outline (one entry per
// page or block), where titles are first lines rather than headings.
const flatTitle = 60

// unitHeadings gives every page, slide or sheet an entry: its own title,
// else its first line of text. Consecutive pages with the same title
// share one entry, which reaches over all of them.
func unitHeadings(d *Doc) []heading {
	var hs []heading
	var last string
	seen := map[int]bool{}
	for i, l := range d.lines {
		if seen[l.unit] || strings.TrimSpace(l.text) == "" {
			continue
		}
		seen[l.unit] = true
		title := strings.TrimSpace(l.text)
		if l.unit >= 1 && l.unit <= len(d.units) && d.units[l.unit-1].title != "" {
			title = d.units[l.unit-1].title
		}
		if title == last {
			continue
		}
		last = title
		hs = append(hs, heading{line: i, level: 1, title: clip(title, flatTitle)})
	}
	return hs
}

// blockLines is the size of an outline entry of a text without headings.
const blockLines = 200

// blockHeadings cuts a text without headings into blocks of lines.
func blockHeadings(ls []line) []heading {
	var hs []heading
	for i := 0; i < len(ls); i += blockLines {
		title := ""
		for j := i; j < min(i+blockLines, len(ls)) && title == ""; j++ {
			title = strings.TrimSpace(ls[j].text)
		}
		hs = append(hs, heading{line: i, level: 1, title: clip(title, flatTitle)})
	}
	return hs
}

// startTitle names the text before the first heading.
const startTitle = "(start)"

// sections turns headings (sorted by line) into sections; a heading
// reaches to the next one of its level or above.
func sections(d *Doc, hs []heading) []Section {
	var out []Section
	if len(hs) == 0 {
		return nil
	}
	if hs[0].line > 0 && textRunes(d.lines[:hs[0].line]) >= 40 {
		out = append(out, d.section(startTitle, 1, 0, hs[0].line))
	}
	for i, h := range hs {
		end := len(d.lines)
		for _, n := range hs[i+1:] {
			if n.level <= h.level && n.line > h.line {
				end = n.line
				break
			}
		}
		out = append(out, d.section(h.title, h.level, h.line, end))
	}
	for i := range out {
		out[i].Index = i + 1
	}
	return out
}

func (d *Doc) section(title string, level, start, end int) Section {
	s := Section{Title: title, Level: level, start: start, end: end, From: d.lines[start].unit, To: d.lines[max(end-1, start)].unit}
	s.Tokens = EstimateTokens(textRunes(d.lines[start:end]))
	s.Preview = preview(d.lines[start:end], title)
	if d.Unit != UnitLine {
		for u := s.From; u <= s.To && u >= 1 && u <= len(d.units); u++ {
			if st := d.units[u-1]; st.images > 0 && st.chars < imageText {
				s.ImageHeavy = true
				break
			}
		}
	}
	return s
}

func textRunes(ls []line) int {
	n := 0
	for _, l := range ls {
		n += utf8.RuneCountInString(l.text) + 1
	}
	return n
}

// preview is the first sentence of a section's text after its title.
func preview(ls []line, title string) string {
	var b strings.Builder
	for i, l := range ls {
		t := strings.TrimSpace(l.text)
		if i == 0 {
			tt := strings.TrimSuffix(title, "…")
			if nn := strings.TrimSpace(reLeadNum.ReplaceAllString(t, "")); strings.HasPrefix(nn, tt) {
				t = nn
			}
			t = strings.TrimSpace(strings.TrimPrefix(t, tt))
		}
		if t == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(t)
		if b.Len() >= 120 {
			break
		}
	}
	s := b.String()
	if i := sentenceEnd(s); i > 0 {
		s = s[:i]
	}
	return clip(s, 120)
}

// sentenceEnd is the end of the first sentence (after ". ", "? ", "! "),
// or -1.
func sentenceEnd(s string) int {
	for i := 0; i+1 < len(s); i++ {
		if (s[i] == '.' || s[i] == '?' || s[i] == '!') && s[i+1] == ' ' && i > 20 {
			return i + 1
		}
	}
	return -1
}

// clip cuts s to n runes, with an ellipsis when cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return strings.TrimSpace(string(rs[:n-1])) + "…"
}

// Outline returns the table of contents, at most limit entries (0: all):
// a longer one keeps the upper levels whole and says so with cut.
func (d *Doc) Outline(limit int) (secs []Section, cut bool) {
	secs, cut, _ = d.OutlinePart(OutlineSelection{}, limit)
	return secs, cut
}

// OutlineSelection picks a part of the outline: the entries from index
// First on (0 or 1: from the first) whose range touches units From to To
// (0: from the first, to the last).
type OutlineSelection struct {
	First, From, To int
}

// OutlinePart is Outline of the entries sel picks. When even the entries
// of the first level are more than limit, it returns the first limit of
// them all and next, the index of the first entry left out (else 0):
// an OutlineSelection with First next goes on from there.
func (d *Doc) OutlinePart(sel OutlineSelection, limit int) (secs []Section, cut bool, next int) {
	secs = slices.DeleteFunc(slices.Clone(d.secs), func(s Section) bool {
		return s.Index < sel.First || sel.From > 0 && s.To < sel.From || sel.To > 0 && s.From > sel.To
	})
	if limit <= 0 || len(secs) <= limit {
		return secs, false, 0
	}
	for lv := maxLevel(secs) - 1; lv >= 1; lv-- {
		kept := slices.DeleteFunc(slices.Clone(secs), func(s Section) bool { return s.Level > lv })
		if len(kept) <= limit {
			return kept, true, 0
		}
	}
	return secs[:limit], true, secs[limit].Index
}

func maxLevel(secs []Section) int {
	m := 0
	for _, s := range secs {
		m = max(m, s.Level)
	}
	return m
}

// Find

// Hit is one place a query was found.
type Hit struct {
	// Section is the innermost outline entry holding the hit (its
	// Index), Title its title.
	Section int    `json:"section,omitempty"`
	Title   string `json:"title,omitempty"`
	// Unit is the page, slide, sheet or line of the hit.
	Unit    int    `json:"at"`
	Snippet string `json:"snippet"`
	line    int
}

// Find looks for a phrase (case, accents and line breaks ignored); when
// the phrase is not found, for lines that hold all of its words. It
// returns at most limit hits and the number found.
func (d *Doc) Find(query string, limit int) (hits []Hit, total int) {
	q := strings.Join(strings.Fields(fold(query)), " ")
	if q == "" {
		return nil, 0
	}
	folded := make([]string, len(d.lines))
	for i, l := range d.lines {
		folded[i] = strings.Join(strings.Fields(fold(l.text)), " ")
	}
	match := func(i int) int {
		next := ""
		if i+1 < len(folded) {
			next = folded[i+1]
		}
		at := strings.Index(folded[i]+" "+next, q)
		if at > len(folded[i]) {
			return -1
		}
		return at
	}
	words := strings.Fields(q)
	all := func(i int) int {
		window := folded[i]
		first := -1
		for _, w := range words {
			at := strings.Index(window, w)
			if at < 0 {
				return -1
			}
			if first < 0 || at < first {
				first = at
			}
		}
		return first
	}
	for _, f := range []func(int) int{match, all} {
		for i := range d.lines {
			at := f(i)
			if at < 0 {
				continue
			}
			total++
			if limit > 0 && len(hits) >= limit {
				continue
			}
			h := Hit{Unit: d.lines[i].unit, Snippet: snippet(d.lines[i].text, at, folded[i]), line: i}
			if s := d.innermost(i); s != nil {
				h.Section, h.Title = s.Index, s.Title
			}
			hits = append(hits, h)
		}
		if total > 0 || len(words) < 2 {
			break
		}
	}
	return hits, total
}

// innermost is the deepest section holding line i.
func (d *Doc) innermost(i int) *Section {
	var best *Section
	for k := range d.secs {
		s := &d.secs[k]
		if s.start <= i && i < s.end && (best == nil || s.Level >= best.Level) {
			best = s
		}
	}
	return best
}

// snippet is up to 160 runes of a line around a match at byte at of its
// folded form.
func snippet(text string, at int, folded string) string {
	t := strings.Join(strings.Fields(text), " ")
	rs := []rune(t)
	if len(rs) <= 160 {
		return t
	}
	pos := 0
	if f := utf8.RuneCountInString(folded); f > 0 && at >= 0 && at <= len(folded) {
		pos = utf8.RuneCountInString(folded[:at]) * len(rs) / f
	}
	from := max(0, min(pos-60, len(rs)-160))
	s := string(rs[from : from+160])
	if from > 0 {
		s = "…" + s
	}
	if from+160 < len(rs) {
		s += "…"
	}
	return s
}

// fold is text for matching: lower case, accents dropped, ß as ss.
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if f, ok := folds[r]; ok {
			b.WriteString(f)
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

var folds = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l"}
	for base, rs := range map[string]string{"a": "àáâãäåā", "c": "çćč", "e": "èéêëēė", "i": "ìíîïı", "n": "ñń", "o": "òóôõöō",
		"u": "ùúûüū", "y": "ýÿ", "s": "śš", "z": "źżž"} {
		for _, r := range rs {
			m[r] = base
		}
	}
	return m
}()

// Read

// Selection names a part of a document for Read: a section (its Index),
// a range of pages, slides, sheets or lines (From to To, inclusive; To 0
// means to the end), or the Cursor of an earlier Read.
type Selection struct {
	Section int
	From    int
	To      int
	Cursor  string
}

// Chunk is a part of the text.
type Chunk struct {
	Text string `json:"text"`
	// From and To are the first and last page, slide, sheet or line
	// read.
	From   int `json:"from"`
	To     int `json:"to"`
	Tokens int `json:"cost"`
	// Continue is the cursor of the rest of the selection ("" when it
	// was read whole).
	Continue string `json:"continue,omitempty"`
}

// Errors of Read (fixed texts).
var (
	ErrNoSection = errors.New("there is no section with this number; ask for the outline")
	ErrRange     = errors.New("the range is outside the document")
	ErrCursor    = errors.New("the continue value is not one this document gave")
)

// Read returns the selected part, at most maxRunes characters (0: no
// limit; at least one line is returned), with a cursor to the rest.
func (d *Doc) Read(sel Selection, maxRunes int) (Chunk, error) {
	start, end, err := d.lineRange(sel)
	if err != nil {
		return Chunk{}, err
	}
	var b strings.Builder
	n, unit := 0, -1
	stop := end
	for i := start; i < end; i++ {
		l := d.lines[i]
		add := utf8.RuneCountInString(l.text) + 1
		marker := ""
		if d.Unit != UnitLine && l.unit != unit {
			marker = d.marker(l.unit)
			add += utf8.RuneCountInString(marker) + 1
			if i > start {
				add++ // the blank line before the marker
			}
		}
		if maxRunes > 0 && n+add > maxRunes && i > start {
			stop = i
			break
		}
		if marker != "" {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(marker)
			b.WriteByte('\n')
			unit = l.unit
		}
		b.WriteString(l.text)
		b.WriteByte('\n')
		n += add
	}
	c := Chunk{Text: b.String(), Tokens: EstimateTokens(n)}
	if start < end {
		c.From, c.To = d.lines[start].unit, d.lines[max(stop-1, start)].unit
	} else {
		c.From, c.To = max(sel.From, 1), max(sel.To, sel.From, 1)
	}
	if stop < end {
		c.Continue = "L" + strconv.Itoa(stop) + "-" + strconv.Itoa(end)
	}
	return c, nil
}

// marker heads the text of a unit in Read.
func (d *Doc) marker(u int) string {
	m := "[" + d.Unit + " " + strconv.Itoa(u)
	if u >= 1 && u <= len(d.units) && d.units[u-1].title != "" {
		m += ": " + clip(d.units[u-1].title, 80)
	}
	return m + "]"
}

// lineRange resolves a selection to lines [start, end).
func (d *Doc) lineRange(sel Selection) (start, end int, err error) {
	switch {
	case sel.Cursor != "":
		a, b, ok := strings.Cut(strings.TrimPrefix(sel.Cursor, "L"), "-")
		s, err1 := strconv.Atoi(a)
		e, err2 := strconv.Atoi(b)
		if !strings.HasPrefix(sel.Cursor, "L") || !ok || err1 != nil || err2 != nil || s < 0 || e > len(d.lines) || s >= e {
			return 0, 0, ErrCursor
		}
		return s, e, nil
	case sel.Section != 0:
		if sel.Section < 1 || sel.Section > len(d.secs) {
			return 0, 0, ErrNoSection
		}
		s := d.secs[sel.Section-1]
		return s.start, s.end, nil
	}
	from, to := max(sel.From, 1), sel.To
	if to == 0 {
		to = d.Units()
	}
	if from > to || from > d.Units() {
		return 0, 0, ErrRange
	}
	start = -1
	for i, l := range d.lines {
		if l.unit >= from && l.unit <= to {
			if start < 0 {
				start = i
			}
			end = i + 1
		}
	}
	if start < 0 {
		// Pages without text: an empty chunk that names them.
		return len(d.lines), len(d.lines), nil
	}
	return start, end, nil
}

// Cells returns a range of cells ("B2:D40", "A:C" for whole columns, "5:9"
// for whole rows) of a sheet (1-based), one line per row, at most maxRunes
// characters. The cursor to the rest names the sheet:
// "cells <sheet>!<range>", e.g. "cells 2!A7:A50".
func (d *Doc) Cells(sheet int, rng string, maxRunes int) (Chunk, error) {
	return d.cells(sheet, rng, maxRunes, false)
}

// Formulas is Cells with the formula text ("=A1*2") in place of the
// computed value where a cell has a formula; its cursor is
// "formulas <sheet>!<range>".
func (d *Doc) Formulas(sheet int, rng string, maxRunes int) (Chunk, error) {
	return d.cells(sheet, rng, maxRunes, true)
}

// HasFormulas tells whether a sheet of the document has a formula.
func (d *Doc) HasFormulas() bool {
	for _, g := range d.sheets {
		if len(g.formulas) > 0 {
			return true
		}
	}
	return false
}

func (d *Doc) cells(sheet int, rng string, maxRunes int, formulas bool) (Chunk, error) {
	if sheet < 1 || sheet > len(d.sheets) {
		return Chunk{}, ErrNoSheet
	}
	g := d.sheets[sheet-1]
	c1, r1, c2, r2, ok := parseRange(rng)
	if !ok {
		return Chunk{}, ErrCells
	}
	var b strings.Builder
	n, first, last := 0, 0, 0
	for i, r := range g.rows {
		if r < r1 || r > r2 {
			continue
		}
		cells := g.cells[i]
		lo, hi := min(c1-1, len(cells)), min(c2, len(cells))
		shown := cells[lo:hi]
		if formulas && len(g.formulas) > 0 {
			shown = slices.Clone(shown)
			for j := range shown {
				if f, ok := g.formulas[[2]int{i, lo + j + 1}]; ok {
					shown[j] = f
				}
			}
		}
		row := "R" + strconv.Itoa(r) + ": " + strings.Join(shown, " | ")
		if maxRunes > 0 && n+len(row) > maxRunes && n > 0 {
			prefix := "cells "
			if formulas {
				prefix = "formulas "
			}
			return Chunk{Text: b.String(), From: first, To: last, Tokens: EstimateTokens(n),
				Continue: prefix + strconv.Itoa(sheet) + "!" + cellName(c1, r) + ":" + cellName(c2, min(r2, 1<<20))}, nil
		}
		if first == 0 {
			first = r
		}
		last = r
		b.WriteString(row)
		b.WriteByte('\n')
		n += utf8.RuneCountInString(row) + 1
	}
	return Chunk{Text: b.String(), From: first, To: last, Tokens: EstimateTokens(n)}, nil
}

// Errors of Cells.
var (
	ErrNoSheet = errors.New("there is no sheet with this number; ask for the outline")
	ErrCells   = errors.New("the cell range must look like B2:D40, A:C or 5:9")
)

// parseRange reads "B2:D40", "A:C", "5:9" or one cell.
func parseRange(s string) (c1, r1, c2, r2 int, ok bool) {
	a, b, found := strings.Cut(strings.TrimSpace(s), ":")
	if !found {
		b = a
	}
	end := func(x string, last bool) (int, int, bool) {
		if c, r, ok := parseCell(x); ok {
			return c, r, true
		}
		if n, err := strconv.Atoi(x); err == nil && n > 0 {
			if last {
				return 1 << 14, n, true
			}
			return 1, n, true
		}
		if c, _, ok := parseCell(x + "1"); ok {
			if last {
				return c, 1 << 30, true
			}
			return c, 1, true
		}
		return 0, 0, false
	}
	c1, r1, ok1 := end(a, false)
	c2, r2, ok2 := end(b, true)
	if !ok1 || !ok2 || c2 < c1 || r2 < r1 {
		return 0, 0, 0, 0, false
	}
	return c1, r1, c2, r2, true
}
