// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// fillWords make filler lines that differ in their words, not only in
// numbers (a footer's numbers do not count).
var fillWords = strings.Fields("alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike " +
	"november oscar papa quebec romeo sierra tango uniform victor whiskey xray yankee zulu")

// bodyLines are n lines of filler text for page p (about 70 runes each).
func bodyLines(p, n int) []string {
	out := make([]string, n)
	for i := range out {
		k := p*31 + i*7
		out[i] = fmt.Sprintf("The %s %s %s model explains the simulation with words for its length",
			fillWords[k%len(fillWords)], fillWords[(k/3)%len(fillWords)], fillWords[(k/5+i)%len(fillWords)])
	}
	return out
}

// A long manual: front matter without headings, dense numbered
// chapters, and a long tail after the last heading. No outline entry
// may stay one giant block: an oversized part is split by pages, so each
// entry's own text (up to its first sub-entry) fits about 4,000 tokens.
func TestPDFManualSplitsGiantSections(t *testing.T) {
	t.Parallel()
	var pages []string
	for p := 1; p <= 12; p++ { // front matter: about 5,000 tokens
		pages = append(pages, textOps(bodyLines(p, 25)...))
	}
	for c := 1; c <= 32; c++ {
		pages = append(pages, textOps(append([]string{fmt.Sprintf("%d Chapter on %s", c, fillWords[c%len(fillWords)])}, bodyLines(12+c, 5)...)...))
	}
	for p := 45; p <= 59; p++ { // the tail after the last heading: about 6,500 tokens
		pages = append(pages, textOps(bodyLines(p, 25)...))
	}
	d := extract(t, buildPDF(t, nil, helv, true, pages...))
	secs, _ := d.Outline(0)
	if len(secs) < 32 {
		t.Fatalf("outline %d entries", len(secs))
	}
	for i, s := range secs {
		own := s.end
		if i+1 < len(secs) && secs[i+1].start < own {
			own = secs[i+1].start
		}
		if tok := EstimateTokens(textRunes(d.lines[s.start:own])); tok > 4_500 {
			t.Errorf("entry %d %q (pages %d-%d): own text %d tokens", s.Index, s.Title, s.From, s.To, tok)
		}
	}
}

// A book's running header (the chapter's name at the top of each of its
// pages) and a roman page number never title a page's entry.
func TestPDFRunningHeaderIsNoTitle(t *testing.T) {
	t.Parallel()
	romans := []string{"i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix", "x"}
	var pages []string
	for p := 1; p <= 10; p++ {
		head := "Editing NED Files"
		if p > 5 {
			head = "C++ Development"
		}
		ops := "BT /F1 9 Tf 72 770 Td (" + head + ") Tj ET\n" +
			strings.Replace(textOps(append([]string{fmt.Sprintf("Topic %d of the guide", p)}, bodyLines(p, 4)...)...), "760", "680", 1) +
			"BT /F1 9 Tf 300 30 Td (" + romans[p-1] + ") Tj ET\n"
		pages = append(pages, ops)
	}
	d := extract(t, boxedPDF(t, pages...))
	secs, _ := d.Outline(0)
	for _, s := range secs {
		if s.Title == "Editing NED Files" || s.Title == "C++ Development" || s.Title == "iii" {
			t.Errorf("entry %d titled %q", s.Index, s.Title)
		}
	}
	if !slices.Contains(d.Removed, "page numbers") {
		t.Errorf("removed %q", d.Removed)
	}
}

// boxedPDF is buildPDF with a letter-size media box, so the top and
// bottom tenth of each page are known.
func boxedPDF(t *testing.T, contents ...string) []byte {
	t.Helper()
	p := &pdfB{}
	cat, pagesN, fontN := p.add(""), p.add(""), p.add(helv)
	var kids []string
	for _, c := range contents {
		cs := p.stream("", []byte(c), true)
		kids = append(kids, fmt.Sprintf("%d 0 R", p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))))
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R >> >> >>",
		strings.Join(kids, " "), len(kids), fontN))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}

// A header or footer without words is named as such, not as its dots.
func TestPDFRemovedFooterWithoutWords(t *testing.T) {
	t.Parallel()
	var pages []string
	for p := 1; p <= 6; p++ {
		pages = append(pages, textOps(append(bodyLines(p, 4), "...")...))
	}
	d := extract(t, buildPDF(t, nil, helv, true, pages...))
	for _, r := range d.Removed {
		if strings.HasSuffix(r, ": ...") {
			t.Errorf("removed %q", d.Removed)
		}
	}
}
