// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// pagesBoxed is a PDF in Helvetica (F1) whose pages have their own media
// boxes: "0 0 842 595" is A4 landscape, "0 0 595 842" A4 portrait.
func pagesBoxed(t *testing.T, boxes []string, contents ...string) []byte {
	t.Helper()
	p := &pdfB{}
	cat := p.add("")
	pagesN := p.add("")
	fontN := p.add(helv)
	var kids []string
	for i, c := range contents {
		cs := p.stream("", []byte(c), false)
		kids = append(kids, fmt.Sprintf("%d 0 R", p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [%s] /Contents %d 0 R >>", pagesN, boxes[i], cs))))
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /Resources << /Font << /F1 %d 0 R >> >> >>",
		strings.Join(kids, " "), len(kids), fontN))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

const (
	landscapeA4 = "0 0 842 595"
	portraitA4  = "0 0 595 842"
)

// Lecture slides exported to PDF (A4 landscape pages, no bookmarks) whose
// diagrams carry numbered labels: the outline has one entry per slide,
// named by the slide's first line even when that line does not look like
// a heading (lowercase, ending in a comma); the labels, numbered on from
// slide to slide like the steps of one pipeline, are not taken for
// chapters.
func TestLandscapeDeckHasOneEntryPerSlide(t *testing.T) {
	t.Parallel()
	d := extract(t, pagesBoxed(t, []string{landscapeA4, landscapeA4, landscapeA4},
		textOps("iterative deepening,", "1 Load", "2 Parse", "Depth grows by one per round."),
		textOps("Breadth-first search", "3 Check", "4 Store", "Each vertex is seen once."),
		textOps("Summary", "5 Report", "Both find shortest paths.")))
	if got, want := outlineOf(d), "1:iterative deepening,@1-1 | 1:Breadth-first search@2-2 | 1:Summary@3-3"; got != want {
		t.Errorf("outline %q\nwant    %q", got, want)
	}
}

// A two-page course handout, the first page portrait, the second a
// landscape schedule: half its pages are landscape, which does not make
// it a slide deck. Its pages have no heading-like line, so the outline
// names them by their pages instead of by their first lines.
func TestHalfLandscapeHandoutIsNotSlides(t *testing.T) {
	t.Parallel()
	d := extract(t, pagesBoxed(t, []string{portraitA4, landscapeA4},
		textOps("the course runs twelve weeks,", "with one exam at the end."),
		textOps("weekly schedule,", "Week 1: graphs. Week 2: trees.")))
	if got, want := outlineOf(d), "1:pp. 1–2@1-2"; got != want {
		t.Errorf("outline %q\nwant    %q", got, want)
	}
}

// A course handout whose first page is portrait and holds numbered
// sections, the second a landscape schedule: half its pages are
// landscape, so it is a document, not slides, and its numbered sections
// make the outline.
func TestHalfLandscapeHandoutKeepsItsSections(t *testing.T) {
	t.Parallel()
	d := extract(t, pagesBoxed(t, []string{portraitA4, landscapeA4},
		textOps("1 Course goals", "You learn to model problems as graphs.", "2 Exams", "One written exam at the end."),
		textOps("3 Weekly schedule", "Week 1: graphs. Week 2: trees.")))
	if got, want := outlineOf(d), "1:1 Course goals@1-1 | 1:2 Exams@1-1 | 1:3 Weekly schedule@2-2"; got != want {
		t.Errorf("outline %q\nwant    %q", got, want)
	}
}
