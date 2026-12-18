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
	// A PDF of slides (most pages wider than high) without bookmarks:
	// one entry per slide; numbered lines there are mostly the labels
	// of diagrams.
	slides := d.Kind == KindPDF && len(d.marks) == 0 && d.landscape*2 > len(d.units)
	switch {
	case slides:
		hs = mergeExercises(unitHeadings(d), ex)
	case len(hs) == 0 && len(ex) > 0:
		hs = ex
	case len(hs) == 0:
		hs = numberedHeadings(d)
	default:
		hs = mergeExercises(hs, ex)
	}
	if d.Kind == KindPDF && len(d.marks) == 0 && !slides {
		// Headings found in the text of a PDF: sparse ones get the
		// pages under them, so that no entry spans many pages.
		hs = withPages(d, hs)
	}
	if len(hs) == 0 && d.Unit != UnitLine {
		hs = unitHeadings(d)
	}
	blocks := len(hs) == 0 // entries cut by size, which split on purpose
	if blocks {
		hs = blockHeadings(d.lines)
	}
	slices.SortStableFunc(hs, func(a, b heading) int {
		if a.line != b.line {
			return a.line - b.line
		}
		return a.level - b.level
	})
	hs = slices.CompactFunc(hs, func(a, b heading) bool { return a.line == b.line && a.title == b.title })
	hs = splitLarge(d, hs)
	if !blocks {
		hs = dropRepeated(hs)
	}
	return sections(d, hs)
}

// dropRepeated leaves out each heading that repeats the one kept before
// it (repeated), so that the kept entry reaches over the pages of both.
func dropRepeated(hs []heading) []heading {
	out := hs[:0]
	for _, h := range hs {
		if n := len(out); n > 0 && repeated(out[n-1], h) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// repeated tells whether heading b, right after a, repeats it: the same
// title at the same level or below (the parts of a long table of
// contents, each titled "Contents", and the parts it is cut into by
// size). A heading above a starts a new part and stays; entries named by
// their pages are cut by size on purpose and stay apart.
func repeated(a, b heading) bool {
	return b.level >= a.level && a.title != pagesTitle && strings.EqualFold(strings.TrimSpace(a.title), strings.TrimSpace(b.title))
}

// splitLarge gives a part of a paged document that runs over
// maxRunRunes before the next heading (front matter, a long appendix
// after the last heading found) entries of its own, one per run of pages
// up to that size, a level below its heading (before the first heading:
// that heading's level), and never above the heading that follows, so
// that a part never reaches over later headings. hs is sorted and stays
// so.
func splitLarge(d *Doc, hs []heading) []heading {
	if d.Unit == UnitLine || len(hs) == 0 {
		return hs
	}
	var out []heading
	split := func(start, end, level int) {
		if textRunes(d.lines[start:end]) <= maxRunRunes {
			return
		}
		acc := 0
		for k := start; k < end; k++ {
			if k > start && d.lines[k].unit != d.lines[k-1].unit && acc > 0 && acc+unitRunes(d, k) > maxRunRunes {
				out = append(out, heading{line: k, level: level, title: clip(d.unitTitle(k), flatTitle)})
				acc = 0
			}
			acc += utf8.RuneCountInString(d.lines[k].text) + 1
		}
	}
	split(0, hs[0].line, hs[0].level)
	for i, h := range hs {
		out = append(out, h)
		end, lv := len(d.lines), h.level+1
		if i+1 < len(hs) {
			end, lv = hs[i+1].line, max(lv, hs[i+1].level)
		}
		split(h.line, end, lv)
	}
	return out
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

// withPages gives the pages of a PDF whose bookmarks (or, without
// bookmarks, the headings found in its text) are sparse (fewer than one
// per two pages, as slide decks with section bookmarks have) entries of
// their own under the heading they fall in.
func withPages(d *Doc, hs []heading) []heading {
	slides := d.Unit == UnitSlide
	n := len(d.marks)
	if n == 0 {
		n = len(hs)
	}
	if !slides && (d.Kind != KindPDF || n == 0 || len(d.units) < 2*n) {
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
		if len(sorted) > 0 && !slides {
			lv = sorted[0].level // before the first heading
		}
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

// numberedHeadings finds short numbered lines ("2.3 Linear maps") that
// make a plausible outline: not a quantity ("50 ms", "16 Bit"), a date
// or an equation, not a line of a table of contents ("4 Simple Modules
// 47"), and chapter numbers that mostly rise. Lines that stand out (a
// larger or bold font in a PDF) or that the table of contents names are
// strong: when they make an outline of their own (numbers that rise and
// chapters that do not repeat), they are the outline, and the plain
// numbered lines beside them (steps, table rows) are not. Otherwise at
// most maxNumberedPerUnit lines a page count, and numbered list items
// ("1.", "2.", "1." again) are no headings beside such chapters; numbers
// with a dot make the outline when they rise and there are no others.
// Appendices ("Appendix A", "A.1") are added either way.
func numberedHeadings(d *Doc) []heading {
	toc := tocEntries(d)
	var cs []numCand
	for i, l := range d.lines {
		t := unglue(strings.TrimSpace(l.text))
		m := reNumbered.FindStringSubmatch(t)
		if m == nil || !headingShape(d, t) {
			continue
		}
		rest := t[len(m[1]):]
		dot := strings.HasPrefix(rest, ".")
		words := strings.Fields(strings.TrimPrefix(rest, "."))
		word := strings.ToLower(strings.TrimFunc(words[0], func(r rune) bool {
			return !unicode.IsLetter(r)
		}))
		if unitWords[word] || isDate(words) || reEquation.MatchString(t) {
			continue
		}
		first, _, _ := strings.Cut(m[1], ".")
		n, _ := strconv.Atoi(first)
		cs = append(cs, numCand{heading{line: i, level: strings.Count(m[1], ".") + 1, title: t}, n, dot, l.unit, l.emph || toc[tocKey(t)]})
	}
	hs := strongHeadings(d, cs)
	if hs == nil {
		hs = plainNumbered(d, cs)
	}
	after := len(d.lines)
	for _, h := range hs {
		if h.level == 1 {
			after = h.line
		}
	}
	if app := appendixHeadings(d, toc, after); len(app) > 0 {
		hs = append(hs, app...)
		slices.SortStableFunc(hs, func(a, b heading) int { return a.line - b.line })
	}
	return contentsHeadings(d, hs)
}

// contentsHeadings adds the numbered entries of a table of contents
// that hs lacks (a chapter set as "Chapter 1" over "Introduction"), each
// on the page its printed page number names: printed and real pages are
// offset by what most headings of hs agree on (at least two). An entry
// goes on the line of that page that holds its title, with or without
// its number; without such a line it is left out.
func contentsHeadings(d *Doc, hs []heading) []heading {
	if d.Unit != UnitPage || len(hs) < 2 {
		return hs
	}
	type entry struct {
		title, name string
		page, level int
	}
	var es []entry
	pages := map[string]int{}
	for _, l := range d.lines {
		t := unglue(strings.TrimSpace(l.text))
		if !reTOCLine.MatchString(t) {
			continue
		}
		page, _ := strconv.Atoi(rePageNum.FindString(t))
		e := entry{title: strings.TrimSpace(reTOCTail.ReplaceAllString(t, "")), page: page}
		if m := reNumbered.FindStringSubmatch(e.title); m != nil {
			e.level, e.name = strings.Count(m[1], ".")+1, e.title[len(m[1]):]
		} else if m := reLettered.FindStringSubmatch(e.title); m != nil {
			e.level, e.name = strings.Count(m[2], ".")+1, e.title[len(m[1])+len(m[2]):]
		} else if reAppendix.MatchString(e.title) {
			e.level = 1
		}
		if e.level == 0 || page == 0 {
			continue
		}
		es = append(es, e)
		pages[tocKey(e.title)] = page
	}
	votes := map[int]int{}
	have := map[string]bool{}
	for _, h := range hs {
		k := tocKey(h.title)
		have[k] = true
		if p, ok := pages[k]; ok {
			votes[d.lines[h.line].unit-p]++
		}
	}
	off, best := 0, 1
	for o, n := range votes {
		if n > best || n == best && best > 1 && o < off {
			off, best = o, n
		}
	}
	if best < 2 {
		return hs
	}
	added := false
	for _, e := range es {
		k := tocKey(e.title)
		if have[k] {
			continue
		}
		u, name := e.page+off, tocKey(strings.TrimLeft(e.name, ". "))
		for i, l := range d.lines {
			if l.unit != u {
				continue
			}
			if lk := tocKey(unglue(strings.TrimSpace(l.text))); lk == k || name != "" && lk == name {
				hs = append(hs, heading{line: i, level: e.level, title: e.title})
				have[k], added = true, true
				break
			}
		}
	}
	if added {
		slices.SortStableFunc(hs, func(a, b heading) int { return a.line - b.line })
	}
	return hs
}

var (
	// reGlued: a section number glued to its title ("11.4.3Using").
	reGlued = regexp.MustCompile(`^((?:\d{1,2}|[A-Z])(?:\.\d{1,2})+)(\p{Lu})`)
	// reGluedChapter: a chapter number of one to three digits glued to
	// a capitalized word ("10Configuring"), taken as such only on a line
	// of a table of contents, whose number column lost its gap.
	reGluedChapter = regexp.MustCompile(`^(\d{1,3})(\p{Lu}\p{Ll})`)
	// rePageNum is the page number at the end of a contents line.
	rePageNum = regexp.MustCompile(`\d{1,4}$`)
)

// unglue puts a space between a section number and its title where the
// text has none ("11.4.3Using" gives "11.4.3 Using"); on a line of a
// table of contents also after a chapter number ("10Configuring
// Simulations 221"), which elsewhere may be a word ("3D", "10Gbit").
func unglue(s string) string {
	s = reGlued.ReplaceAllString(s, "$1 $2")
	if reTOCLine.MatchString(s) {
		s = reGluedChapter.ReplaceAllString(s, "$1 $2")
	}
	return s
}

// numCand is a numbered line that may be a heading: n is its first
// number, dot tells "N." from "N", strong that it stands out or the
// table of contents names it.
type numCand struct {
	heading
	n      int
	dot    bool
	unit   int
	strong bool
}

// headingShape tells whether t is short enough for a heading and no
// sentence, line of a table of contents or running header.
func headingShape(d *Doc, t string) bool {
	return utf8.RuneCountInString(t) <= 80 && !strings.ContainsAny(t[len(t)-1:], ".,;:") &&
		len(strings.Fields(t)) <= 12 && !reTOCLine.MatchString(t) && !d.isRunning(t)
}

// strongHeadings are the strong candidates when they make an outline:
// at least two, at most maxStrongPerUnit a page, chapter numbers that
// do not repeat, and numbers that mostly go on (a chapter's number
// rises, a section's first number stays its chapter's). Else nil.
func strongHeadings(d *Doc, cs []numCand) []heading {
	var st []numCand
	per := map[int]int{}
	for _, c := range cs {
		if c.strong {
			st = append(st, c)
			per[c.unit]++
		}
	}
	if d.Unit != UnitLine {
		st = slices.DeleteFunc(st, func(c numCand) bool { return per[c.unit] > maxStrongPerUnit })
	}
	if len(st) < 2 {
		return nil
	}
	goesOn, chapters := 0, map[int]bool{}
	repeats, top := 0, 0
	for i, c := range st {
		if c.level == 1 {
			top++
			if chapters[c.n] {
				repeats++
			}
			chapters[c.n] = true
		}
		if i > 0 && (c.n > st[i-1].n || c.n == st[i-1].n && c.level > 1) {
			goesOn++
		}
	}
	if goesOn*10 < (len(st)-1)*8 || repeats*10 > top {
		return nil
	}
	hs := make([]heading, len(st))
	for i, c := range st {
		hs[i] = c.heading
	}
	return hs
}

// maxStrongPerUnit is the most strong numbered headings a page may have.
const maxStrongPerUnit = 8

// plainNumbered is the outline of numbered lines without strong ones
// (see numberedHeadings), or nil.
func plainNumbered(d *Doc, cs []numCand) []heading {
	if d.Unit != UnitLine {
		// A page with many numbered lines holds a list or a diagram.
		per := map[int]int{}
		for _, c := range cs {
			per[c.unit]++
		}
		cs = slices.DeleteFunc(cs, func(c numCand) bool { return per[c.unit] > maxNumberedPerUnit })
	}
	rising := func(dot bool) (bool, bool) {
		var ns []int
		for _, c := range cs {
			if c.level == 1 && c.dot == dot {
				ns = append(ns, c.n)
			}
		}
		up := 0
		for i := 1; i < len(ns); i++ {
			if ns[i] > ns[i-1] {
				up++
			}
		}
		return len(ns) > 0, len(ns) >= 2 && up*10 >= (len(ns)-1)*7
	}
	plainAny, plainOK := rising(false)
	dotAny, dotOK := rising(true)
	var hs []heading
	for _, c := range cs {
		switch {
		case !c.dot && (plainOK || !plainAny):
			hs = append(hs, c.heading)
		case c.dot && plainOK && dotOK:
			// Rising "N." beside chapters: a level below them.
			c.level++
			hs = append(hs, c.heading)
		case c.dot && !plainAny && (dotOK || !dotAny):
			hs = append(hs, c.heading)
		}
	}
	if len(hs) < 2 || d.Unit != UnitLine && len(hs) > 2*len(d.units) {
		return nil
	}
	return hs
}

var (
	// reAppendix: "Appendix A", "Anhang B: Tabellen", "Annex C – Data".
	reAppendix = regexp.MustCompile(`^(?i:appendix|anhang|annex|anlage)\s+([A-Z])(?:\s*[:.–—-]?\s+\p{L}.*)?$`)
	// reBareAppendix: an appendix heading that names only its letter.
	reBareAppendix = regexp.MustCompile(`^(?i:appendix|anhang|annex|anlage)\s+[A-Z]$`)
	// reLetterHead: a heading numbered by a letter alone ("A Glossary",
	// "B. Tables").
	reLetterHead = regexp.MustCompile(`^([A-Z])\.?\s+\p{Lu}`)
	// reLettered: "A.1 Terms", "B.2.3 Units".
	reLettered = regexp.MustCompile(`^([A-Z])((?:\.\d{1,2}){1,3})\.?\s+\p{L}`)
	// reEquation: a line with an equals sign or an operator between
	// spaces ("2 x + 3 = 7") is a formula.
	reEquation = regexp.MustCompile(`[=≤≥≠]|\s[+*/<>×·−]\s`)
	// reTOCTail is the page number of a line of a table of contents,
	// with its dot leaders.
	reTOCTail = regexp.MustCompile(`[\s.…]*\d{1,4}$`)
)

// appendixHeadings finds appendices (level 1) and their numbered parts
// ("A.1", level 2; "A.1.2", level 3). An appendix is numbered by its
// letter: after the last numbered chapter (line after), a line that
// stands out or opens its page and starts with a letter ("A Glossary",
// "B. Tables"), when the letters run A, B, ... from the first, and a
// single one only when it has lettered parts; a word before the letter
// ("Appendix A", "Anhang B") is enough on its own anywhere. A part stands
// out or the table of contents names it, and its letter is the appendix
// it falls in or the table of contents names it.
func appendixHeadings(d *Doc, toc map[string]bool, after int) []heading {
	var hs []heading
	letter, opened := "", map[int]bool{}
	next := 'A'
	var lettered []int // indices into hs of appendices by letter alone
	parts := map[string]bool{}
	for i, l := range d.lines {
		t := unglue(strings.TrimSpace(l.text))
		if t == "" || d.isRunning(t) {
			continue
		}
		opens := d.Unit != UnitLine && !opened[l.unit]
		opened[l.unit] = true
		if !headingShape(d, t) {
			continue
		}
		strong := l.emph || toc[tocKey(t)]
		if m := reAppendix.FindStringSubmatch(t); m != nil && (strong || opens) {
			letter = m[1]
			if reBareAppendix.MatchString(t) {
				if title := appendixTitle(d, toc, i, m[1]); title != "" {
					t = title
				}
			}
			hs = append(hs, heading{line: i, level: 1, title: t})
			continue
		}
		if m := reLettered.FindStringSubmatch(t); m != nil && strong && (m[1] == letter || toc[tocKey(t)]) {
			hs = append(hs, heading{line: i, level: strings.Count(m[2], ".") + 1, title: t})
			parts[m[1]] = true
			continue
		}
		if m := reLetterHead.FindStringSubmatch(t); m != nil && i > after && (strong || opens) && m[1] == string(next) {
			letter = m[1]
			next++
			lettered = append(lettered, len(hs))
			hs = append(hs, heading{line: i, level: 1, title: t})
		}
	}
	if len(lettered) == 1 && !parts[hs[lettered[0]].title[:1]] {
		hs = slices.Delete(hs, lettered[0], lettered[0]+1)
	}
	return hs
}

// appendixLook is how many lines after a bare "Appendix A" its title
// may come.
const appendixLook = 3

// appendixTitle is the title of an appendix whose heading line names
// only its letter ("Appendix A" over "Glossary", as LaTeX sets a
// chapter): "A Glossary", from the first of the next appendixLook lines
// of its page that has a heading's shape and stands out or that the
// table of contents names ("A Glossary 239"); "" when none does.
func appendixTitle(d *Doc, toc map[string]bool, line int, letter string) string {
	unit := d.lines[line].unit
	seen := 0
	for j := line + 1; j < len(d.lines) && d.lines[j].unit == unit && seen < appendixLook; j++ {
		t := unglue(strings.TrimSpace(d.lines[j].text))
		if t == "" || d.isRunning(t) {
			continue
		}
		seen++
		title := letter + " " + t
		if !headingShape(d, t) || reAppendix.MatchString(t) {
			continue
		}
		if d.lines[j].emph || toc[tocKey(title)] || toc[tocKey(d.lines[line].text+" "+t)] {
			return title
		}
	}
	return ""
}

// tocEntries are the lines of a table of contents, without their page
// numbers, as tocKey gives them.
func tocEntries(d *Doc) map[string]bool {
	toc := map[string]bool{}
	for _, l := range d.lines {
		t := strings.TrimSpace(l.text)
		if reTOCLine.MatchString(t) {
			if k := tocKey(reTOCTail.ReplaceAllString(unglue(t), "")); k != "" {
				toc[k] = true
			}
		}
	}
	return toc
}

// tocKey is a heading's text for matching it with a line of the table
// of contents: lower case, single spaces, no dot after its number.
func tocKey(s string) string {
	f := strings.Fields(strings.ToLower(unglue(s)))
	if len(f) > 0 {
		f[0] = strings.TrimSuffix(f[0], ".")
	}
	return strings.Join(f, " ")
}

// isDate tells whether the words after a number make a date ("12 March
// 2024", "3. Mai").
func isDate(words []string) bool {
	if len(words) == 0 || !months[strings.ToLower(strings.TrimSuffix(words[0], "."))] {
		return false
	}
	return len(words) == 1 || len(words[1]) == 4 && strings.Trim(words[1], "0123456789") == ""
}

// months are the names of the months in English and German, also
// abbreviated.
var months = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("january february march april may june july august september october november december " +
		"januar februar märz mai juni juli oktober dezember jan feb mar mär apr jun jul aug sep sept oct okt nov dec dez") {
		m[w] = true
	}
	return m
}()

// maxNumberedPerUnit is the most numbered headings a page may have.
const maxNumberedPerUnit = 3

// reTOCLine is a line of a table of contents: its title ends in a page
// number, or dot leaders lead to one.
var reTOCLine = regexp.MustCompile(`(?:\p{L}[)]?\s+\d{1,4}|\.{3,}\s*\d{1,4}|(?:\.\s+){2,}\d{1,4}|…\s*\d{1,4})$`)

// unitWords are units of measure: "50 ms", "16 Bit", "1 RTT" are
// quantities, not numbered headings.
var unitWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("ms s sec sek min h std ns us µs μs ps bit bits byte bytes b kb mb gb tb kib mib gib " +
		"kbit mbit gbit bps kbps mbps gbps rtt rtts hz khz mhz ghz m cm mm km nm kg g mg l ml v mv a ma w kw mw db dbm px pt x " +
		"mal prozent percent pakete paket packets packet segmente segment segments frames frame tage tag days day wochen weeks " +
		"jahre years euro eur usd punkte punkt points pkt p uhr bis to") {
		m[w] = true
	}
	return m
}()

// flatTitle is the length of a title in a flat outline (one entry per
// page or block), where titles are first lines rather than headings.
const flatTitle = 60

// unitHeadings gives every page, slide or sheet an entry: its own title,
// else its first line of text. Consecutive pages with the same title
// share one entry, which reaches over all of them; untitled pages (named
// by their pages) do so up to maxRunRunes.
func unitHeadings(d *Doc) []heading {
	var hs []heading
	var last string
	run := 0
	seen := map[int]bool{}
	for i, l := range d.lines {
		if seen[l.unit] || strings.TrimSpace(l.text) == "" {
			continue
		}
		seen[l.unit] = true
		title := d.unitTitle(i)
		if title == last && run < maxRunRunes {
			run += unitRunes(d, i)
			continue
		}
		last, run = title, unitRunes(d, i)
		hs = append(hs, heading{line: i, level: 1, title: clip(title, flatTitle)})
	}
	return hs
}

// unitTitle is the title of the unit whose first line is i: its own
// title, else its largest line, else its first line, leaving out the
// book's running headers and footers.
func (d *Doc) unitTitle(i int) string {
	if d.Kind == KindPDF && d.Unit == UnitPage && d.landscape*2 <= len(d.units) {
		return d.pageTitle(i)
	}
	u := d.lines[i].unit
	var cands []string
	if u >= 1 && u <= len(d.units) {
		cands = append(cands, d.units[u-1].title, strings.TrimSpace(d.units[u-1].head))
	}
	for k := i; k < len(d.lines) && d.lines[k].unit == u; k++ {
		cands = append(cands, strings.TrimSpace(d.lines[k].text))
	}
	for _, c := range cands {
		if c != "" && !d.isRunning(c) {
			return c
		}
	}
	return strings.TrimSpace(d.lines[i].text)
}

// pageTitle is the title of a PDF page (not a slide) whose first line
// is i: its largest line or its first line when that looks like a
// heading, else "Contents" for a page of a table of contents, else
// pagesTitle (the entry is then named by its pages).
func (d *Doc) pageTitle(i int) string {
	u := d.lines[i].unit
	first, toc, n := "", 0, 0
	for k := i; k < len(d.lines) && d.lines[k].unit == u; k++ {
		t := strings.TrimSpace(d.lines[k].text)
		if t == "" || d.isRunning(t) {
			continue
		}
		if first == "" {
			first = t
		}
		n++
		if reTOCLine.MatchString(t) {
			toc++
		}
	}
	var head string
	if u >= 1 && u <= len(d.units) {
		head = strings.TrimSpace(d.units[u-1].head)
	}
	for _, c := range []string{head, first} {
		if d.headingLike(c) {
			return c
		}
	}
	if toc >= 3 && toc*2 >= n {
		return contentsTitle
	}
	return pagesTitle
}

// headingLike tells whether a line may title a page: short, starting
// with a capital or a digit, and not a sentence going on, a figure or
// table caption, a numbered step ("13.To add"), a line of a table of
// contents or a running header.
func (d *Doc) headingLike(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > flatTitle || d.isRunning(s) || reTOCLine.MatchString(s) ||
		reCaption.MatchString(s) || reStep.MatchString(s) || strings.ContainsAny(s[len(s)-1:], ",;-") {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r) || unicode.IsDigit(r)
}

var (
	// reCaption: "Figure 2.3.", "Abb. 4", "Tabelle 1:".
	reCaption = regexp.MustCompile(`^(?i:figure|fig\.|abbildung|abb\.|table|tabelle|tab\.|listing)\s*\d`)
	// reStep: a numbered step glued to its text ("13.To add").
	reStep = regexp.MustCompile(`^\d+\.\p{L}`)
)

const (
	// contentsTitle names a page of a table of contents.
	contentsTitle = "Contents"
	// pagesTitle stands for a title made of the entry's pages ("p. 4",
	// "pp. 4–7"); sections puts them in.
	pagesTitle = "\x00pages"
)

// maxRunRunes: pages of one title share an entry up to about 4,000
// tokens; then the next page starts an entry of its own.
const maxRunRunes = 16_000

// unitRunes is the text of the unit that starts at line i.
func unitRunes(d *Doc, i int) int {
	n := 0
	for k := i; k < len(d.lines) && d.lines[k].unit == d.lines[i].unit; k++ {
		n += utf8.RuneCountInString(d.lines[k].text) + 1
	}
	return n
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
		if out[i].Title == pagesTitle {
			out[i].Title = pagesName(out[i].From, out[i].To)
		}
	}
	return out
}

// pagesName names an entry by its pages: "p. 4", "pp. 4–7".
func pagesName(from, to int) string {
	if from == to {
		return "p. " + strconv.Itoa(from)
	}
	return "pp. " + strconv.Itoa(from) + "–" + strconv.Itoa(to)
}

func (d *Doc) section(title string, level, start, end int) Section {
	s := Section{Title: title, Level: level, start: start, end: end, From: d.lines[start].unit, To: d.lines[max(end-1, start)].unit}
	s.Tokens = EstimateTokens(textRunes(d.lines[start:end]))
	s.Preview = preview(d.lines[start:end], title)
	if d.Unit != UnitLine {
		for u := s.From; u <= s.To && u >= 1 && u <= len(d.units); u++ {
			if st := d.units[u-1]; st.figure() && st.chars < imageText {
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
			return d.withParts(secs, kept, limit), true, 0
		}
	}
	return secs[:limit], true, secs[limit].Index
}

// maxEntryTokens is the most text an entry of a cut outline should hold
// up to the next entry listed (about one Read).
const maxEntryTokens = 4_500

// withParts adds to a cut outline the entries a level below a kept entry
// whose own text (up to the next kept entry) runs over maxEntryTokens,
// the largest first, as long as the outline stays within limit; so a
// large part's sub-entries and split pages stay visible.
func (d *Doc) withParts(all, kept []Section, limit int) []Section {
	in := map[int]bool{}
	for _, s := range kept {
		in[s.Index] = true
	}
	for {
		type big struct{ at, own int }
		var bigs []big
		for i, s := range kept {
			own := s.end
			if i+1 < len(kept) && kept[i+1].start < own {
				own = kept[i+1].start
			}
			if tok := EstimateTokens(textRunes(d.lines[s.start:own])); tok > maxEntryTokens {
				bigs = append(bigs, big{i, tok})
			}
		}
		slices.SortStableFunc(bigs, func(a, b big) int { return b.own - a.own })
		added := false
		for _, b := range bigs {
			p := kept[b.at]
			var kids []int
			for _, s := range all {
				if !in[s.Index] && s.Level == p.Level+1 && s.start >= p.start && s.start < p.end {
					kids = append(kids, s.Index)
				}
			}
			if len(kids) == 0 || len(kept)+len(kids) > limit {
				continue
			}
			for _, k := range kids {
				in[k] = true
			}
			added = true
			break
		}
		if !added {
			return kept
		}
		kept = slices.DeleteFunc(slices.Clone(all), func(s Section) bool { return !in[s.Index] })
	}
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

// Find looks for a phrase (case, accents and line breaks ignored; an
// umlaut matches written out too, "ue" for "ü", and "ss" for "ß"); when
// the phrase is not found, for lines that hold all of its words, then for
// places that hold them within findWindow lines. It returns at most limit
// hits and the number found.
func (d *Doc) Find(query string, limit int) (hits []Hit, total int) {
	f := newFinder(d, query)
	if f == nil {
		return nil, 0
	}
	for _, at := range []func(int) int{f.phrase, func(i int) int { return f.words(i, 1) }, func(i int) int { return f.words(i, findWindow) }} {
		for i := range d.lines {
			pos := at(i)
			if pos < 0 {
				continue
			}
			total++
			if limit > 0 && len(hits) >= limit {
				continue
			}
			h := Hit{Unit: d.lines[i].unit, Snippet: snippet(d.lines[i].text, pos, f.plain[i]), line: i}
			if s := d.innermost(i); s != nil {
				h.Section, h.Title = s.Index, s.Title
			}
			hits = append(hits, h)
		}
		if total > 0 || len(strings.Fields(f.qs[0])) < 2 {
			break
		}
	}
	return hits, total
}

// finder holds a query and the lines of a document folded for Find: the
// query and each line plainly (ü: u) and written out (ü: ue).
type finder struct {
	d            *Doc
	qs           []string
	plain, trans []string
}

func newFinder(d *Doc, query string) *finder {
	f := &finder{d: d, qs: []string{strings.Join(strings.Fields(fold(query)), " ")}}
	if f.qs[0] == "" {
		return nil
	}
	if t := strings.Join(strings.Fields(foldTranslit(query)), " "); t != f.qs[0] {
		f.qs = append(f.qs, t)
	}
	f.plain = make([]string, len(d.lines))
	f.trans = make([]string, len(d.lines))
	for i, l := range d.lines {
		f.plain[i] = strings.Join(strings.Fields(fold(l.text)), " ")
		f.trans[i] = strings.Join(strings.Fields(foldTranslit(l.text)), " ")
	}
	return f
}

// index finds s in line i (with the next line, for a phrase broken over
// two, when joined), at a byte of the line's plain form, or -1.
func (f *finder) index(i int, s string, joined bool) int {
	for k, form := range [][]string{f.plain, f.trans} {
		text := form[i]
		if joined && i+1 < len(form) {
			text += " " + form[i+1]
		}
		if at := strings.Index(text, s); at >= 0 && at <= len(form[i]) {
			if k == 1 {
				// Near enough for a snippet: the forms differ by a byte
				// per umlaut.
				at = min(at, len(f.plain[i]))
			}
			return at
		}
	}
	return -1
}

// phrase finds the query in line i.
func (f *finder) phrase(i int) int {
	for _, q := range f.qs {
		if at := f.index(i, q, true); at >= 0 {
			return at
		}
	}
	return -1
}

// words finds every word of the query in line i and the n-1 lines after
// it (of its unit); a place counts at line i only when a word is there.
func (f *finder) words(i, n int) int {
	for _, q := range f.qs {
		first, ok := -1, true
		for _, w := range strings.Fields(q) {
			at, k := f.word(i, n, w)
			if at < 0 {
				ok = false
				break
			}
			if k == i && (first < 0 || at < first) {
				first = at
			}
		}
		if ok && first >= 0 {
			return first
		}
	}
	return -1
}

// word finds a word in line i or the n-1 lines after it: its place and
// line, or -1.
func (f *finder) word(i, n int, w string) (at, line int) {
	d := f.d
	for k := i; k < min(i+n, len(d.lines)) && (d.Unit == UnitLine || d.lines[k].unit == d.lines[i].unit); k++ {
		if at := f.index(k, w, false); at >= 0 {
			return at, k
		}
	}
	return -1, -1
}

// findWindow is how many lines the words of a query may spread over.
const findWindow = 3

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

// foldTranslit is fold with ä, ö and ü written out (ae, oe, ue), as a
// German text without umlauts has them.
func foldTranslit(s string) string {
	s = strings.ToLower(s)
	if !strings.ContainsAny(s, "äöü\u0308") {
		return fold(s)
	}
	var b strings.Builder
	prev := rune(0)
	for _, r := range s {
		switch {
		case r == 'ä' || r == 'ö' || r == 'ü':
			b.WriteString(folds[r] + "e")
		case r == '\u0308' && (prev == 'a' || prev == 'o' || prev == 'u'):
			b.WriteByte('e')
		default:
			b.WriteRune(r)
		}
		prev = r
	}
	return fold(b.String())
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
	if u >= 1 && u <= len(d.units) && d.units[u-1].overlayFrom > 0 {
		m = "[" + d.Unit + "s " + strconv.Itoa(d.units[u-1].overlayFrom) + "-" + strconv.Itoa(u)
	}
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
	if to >= 1 && to <= len(d.units) && d.units[to-1].overlay > 0 {
		// A page whose text a later page shows: read up to that one.
		to = d.units[to-1].overlay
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
