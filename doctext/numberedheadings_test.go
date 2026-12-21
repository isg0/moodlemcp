// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// scriptDoc is a PDF of pages of lines as the extraction leaves them; a
// line that starts with "*" stands out (bold or larger), the "*" left
// out.
func scriptDoc(pages ...[]string) *Doc {
	d := &Doc{Kind: KindPDF, Unit: UnitPage, units: make([]unitStat, len(pages))}
	for p, ls := range pages {
		for _, t := range ls {
			emph := strings.HasPrefix(t, "*")
			d.lines = append(d.lines, line{text: strings.TrimPrefix(t, "*"), unit: p + 1, emph: emph})
		}
	}
	return d
}

// headingList is "level:title" of headings, joined by " | ".
func headingList(hs []heading) string {
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = fmt.Sprintf("%d:%s", h.level, h.title)
	}
	return strings.Join(out, " | ")
}

const body = "Some text of the section that runs on for a while."

// Numbered headings of scripts and handouts in plain text (no bold, no
// larger font), as many LaTeX and Word exports leave them.
func TestPlainNumberedHeadings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		pages [][]string
		want  string
	}{
		// One chapter of a script as its own PDF: sections only, no
		// chapter line above them.
		{"sections of one chapter", [][]string{{"1.1 Basics", body, "1.2 Terms", body}, {"2.1 Proofs", body}},
			"2:1.1 Basics | 2:1.2 Terms | 2:2.1 Proofs"},
		// A short report of two chapters, one a page.
		{"two chapters", [][]string{{"1 Introduction", body}, {"2 Method", body}}, "1:1 Introduction | 1:2 Method"},
		// A one-page handout with two sections.
		{"one page, two sections", [][]string{{"1 Graphs", body, "2 Trees", body}}, "1:1 Graphs | 1:2 Trees"},
		{"one chapter a page", [][]string{{"1 Graphs", body}, {"2 Trees", body}, {"3 Paths", body}}, "1:1 Graphs | 1:2 Trees | 1:3 Paths"},
		// Lab sheets whose pages each start a new numbered list: the
		// items restart at 1, so they are no outline.
		{"lists that restart", [][]string{{"Lab setup", "1. Open the terminal", body}, {"Lab tasks", "1. Install the package", body}, {"Lab end", "1. Run the tests", body}}, ""},
		// Three headings on a page count; a page of four numbered steps
		// is a list, not chapters.
		{"list page beside chapters", [][]string{{"1 Introduction", body, "1.1 Motivation", body, "1.2 Goals", body}, {"2 Method", body},
			{"Steps", "1 Open the file", "2 Edit the file", "3 Save the file", "4 Close the editor"}},
			"1:1 Introduction | 2:1.1 Motivation | 2:1.2 Goals | 1:2 Method"},
		// Chapters with numbered steps under them ("1. Load the data"):
		// the steps rise too and come a level below the chapters.
		{"steps under chapters", [][]string{{"1 Introduction", body, "1. Load the data", body}, {"2 Model", body, "2. Fit the model", body}},
			"1:1 Introduction | 2:1. Load the data | 1:2 Model | 2:2. Fit the model"},
	} {
		if got := headingList(numberedHeadings(scriptDoc(c.pages...))); got != c.want {
			t.Errorf("%s: %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Numbered headings that stand out (bold or larger, marked "*"), with
// plain numbered lines beside them.
func TestStrongNumberedHeadings(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		pages [][]string
		want  string
	}{
		// A book chapter file whose first page is a bold agenda of nine
		// numbered topics: a page with more than eight strong lines holds
		// a list, and the chapters after it make the outline.
		{"bold agenda page", [][]string{{"*1 Sets", "*2 Relations", "*3 Functions", "*4 Orders", "*5 Lattices", "*6 Groups", "*7 Rings", "*8 Fields", "*9 Graphs"},
			{"*10 Trees", body}, {"*11 Paths", body}, {"*12 Flows", body}}, "1:10 Trees | 1:11 Paths | 1:12 Flows"},
		// A one-page handout with two bold sections and a plain numbered
		// list between them: two strong headings are an outline.
		{"two bold sections", [][]string{{"*1 Introduction", body, "1 Open the file", "2 Close the file", "*2 Method", body}},
			"1:1 Introduction | 1:2 Method"},
		// Two handouts merged into one PDF, the second starting at
		// chapter 1 again: the chapter numbers repeat, so the bold lines
		// are no outline of the whole.
		{"merged handouts", [][]string{{"*1 Sets", body, "*1.1 Basics", body}, {"*1.2 Terms", body, "*2 Relations", body},
			{"*2.1 Orders", body, "*2.2 Lattices", body}, {"*3 Functions", body, "*3.1 Maps", body}, {"*1 Graphs", body, "*1.1 Trees", body}}, ""},
		// A grading table with bold point values that fall: no headings.
		{"grading table", [][]string{{"Grading", "*15 Very good", "*10 Good", "*5 Sufficient", body}}, ""},
		// A chapter file whose bold headings are all sections, with
		// numbered steps in plain text beside them: the sections are the
		// outline.
		{"bold sections only", [][]string{{"*3.1 Graphs", body, "1 Pick a vertex", "2 Mark it"}, {"*3.2 Trees", body, "1 Pick an edge"}},
			"2:3.1 Graphs | 2:3.2 Trees"},
	} {
		if got := headingList(numberedHeadings(scriptDoc(c.pages...))); got != c.want {
			t.Errorf("%s: %q\nwant %q", c.name, got, c.want)
		}
	}
}
