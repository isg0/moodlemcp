// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strconv"
	"strings"
	"testing"
)

// prose is about n characters of paragraphs, a line each.
func prose(n int) string {
	const s = "A walk visits vertices along edges, and a path repeats none of them.\n"
	return strings.Repeat(s, n/len(s)+1)
}

// sectionTitles are "level:title" of sections, joined by " | ".
func sectionTitles(secs []Section) string {
	out := make([]string, len(secs))
	for i, s := range secs {
		out[i] = strconv.Itoa(s.Level) + ":" + s.Title
	}
	return strings.Join(out, " | ")
}

// Lecture notes in Markdown with one chapter far longer than one read
// (its sections hold about 15,000 characters each), asked for an outline
// of at most limit entries. The cut outline keeps the chapters and adds
// the long chapter's sections when they all fit within limit, never one
// entry more: limit is what the client has room for. (The short
// chapter's section stays out.)
func TestCutOutlineShowsTheSectionsOfALongChapter(t *testing.T) {
	t.Parallel()
	md := "# Introduction\n" + prose(500) +
		"# Graphs\n" + prose(500) + "## Paths\n" + prose(15000) + "## Trees\n" + prose(15000) + "## Flows\n" + prose(15000) +
		"# Summary\n" + prose(500) + "## Outlook\n" + prose(500)
	d := get(t, []byte(md), "notes.md")
	for _, c := range []struct {
		limit int
		want  string
	}{
		{6, "1:Introduction | 1:Graphs | 2:Paths | 2:Trees | 2:Flows | 1:Summary"},
		{5, "1:Introduction | 1:Graphs | 1:Summary"},
	} {
		secs, cut := d.Outline(c.limit)
		if got := sectionTitles(secs); got != c.want || !cut {
			t.Errorf("limit %d: %q (cut %v)\nwant      %q", c.limit, got, cut, c.want)
		}
	}
}

// Two long chapters and room for the sections of one: the longer
// chapter's sections are shown, whichever comes first.
func TestCutOutlineExpandsTheLongestChapterFirst(t *testing.T) {
	t.Parallel()
	md := "# Introduction\n" + prose(500) +
		"# Graphs\n" + prose(500) + "## Paths\n" + prose(12000) + "## Trees\n" + prose(12000) +
		"# Algebra\n" + prose(500) + "## Groups\n" + prose(20000) + "## Rings\n" + prose(20000)
	d := get(t, []byte(md), "notes.md")
	secs, cut := d.Outline(5)
	if got, want := sectionTitles(secs), "1:Introduction | 1:Graphs | 1:Algebra | 2:Groups | 2:Rings"; got != want || !cut {
		t.Errorf("outline %q (cut %v)\nwant    %q", got, cut, want)
	}
}
