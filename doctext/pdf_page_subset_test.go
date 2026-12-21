// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// PDFPages hands a student a few pages of a long script as a PDF of
// their own. The pages must read as they did in the original.

// Word and LibreOffice exports embed their fonts as Type0 subsets whose
// text reads only through the ToUnicode; the font sits in the page
// tree's shared resources, so every copied page refers to the same
// font object. Each page of the subset keeps it, the second page too
// (it reaches the already copied font by its new number).
func TestPDFPagesKeepFontOfEveryPage(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	font, enc := cidFont(p, "Calibri", "GKDraphentoisg ", nil)
	page := func(s string) string { return "BT /F1 12 Tf 72 700 Td " + enc(s) + " Tj ET\n" }
	data := buildPDF(t, p, font, true, page("Graphentheorie"), page("Kreise"), page("Digraph"))
	ps, d := mustSubset(t, data, PageRange{From: 2, To: 3})
	got := readAll(t, d)
	for _, want := range []string{"Kreise", "Digraph"} {
		if !strings.Contains(got, want) {
			t.Errorf("subset reads %q, want %q", got, want)
		}
	}
	// Each copied page names the font and points at the one copy.
	if n := bytes.Count(ps.Data, []byte("/Type0")); n != 1 {
		t.Errorf("%d copies of the font", n)
	}
	if n := bytes.Count(ps.Data, []byte("/F1 null")); n != 0 {
		t.Errorf("%d pages lost their font", n)
	}
}

// The page limit counts the pages asked for: a range of exactly the
// limit is fine, a range of the last pages too; one page more is
// refused as too many even when the range also runs past the end.
func TestPDFPagesRangeAtTheLimit(t *testing.T) {
	t.Parallel()
	four := buildPDF(t, nil, helv, true, textOps("One"), textOps("Two"), textOps("Three"), textOps("Four"))
	three := buildPDF(t, nil, helv, true, textOps("One"), textOps("Two"), textOps("Three"))
	for _, tc := range []struct {
		name   string
		data   []byte
		ranges []PageRange
		pages  string
		err    error
	}{
		{"the first two of four", four, []PageRange{{From: 1, To: 2}}, "[1 2]", nil},
		{"the last two of four", four, []PageRange{{From: 3, To: 4}}, "[3 4]", nil},
		{"to the end", four, []PageRange{{From: 3}}, "[3 4]", nil},
		{"two ranges of one", four, []PageRange{{From: 1, To: 1}, {From: 4, To: 4}}, "[1 4]", nil},
		{"three of four", four, []PageRange{{From: 2, To: 4}}, "", ErrManyPages},
		{"four of three", three, []PageRange{{From: 1, To: 4}}, "", ErrManyPages},
		{"past the end", three, []PageRange{{From: 3, To: 4}}, "", ErrRange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ps, err := PDFPages(t.Context(), tc.data, tc.ranges, 2, 5<<20, DefaultLimits())
			if !errors.Is(err, tc.err) {
				t.Fatalf("err %v, want %v", err, tc.err)
			}
			if err == nil && fmt.Sprint(ps.Pages) != tc.pages {
				t.Errorf("pages %v, want %s", ps.Pages, tc.pages)
			}
		})
	}
}

// LaTeX's ocg packages and InDesign mark layers, such as the solutions
// of an exercise sheet a reader can show or hide, with "/OC /MC0 BDC";
// /MC0 is in the page's /Properties. The subset keeps that resource.
// A content stream may also end in a name, the operator following in
// the next stream of the page's array (PDF allows the split at any
// token).
func TestPDFPagesKeepMarkedContentProperties(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat, pagesN := p.add(""), p.add("")
	fontN := p.add(helv)
	ocg := p.add("<< /Type /OCG /Name (Solutions) >>")
	c1 := p.stream("", []byte("/OC /MC0 BDC BT /F1 12 Tf 72 700 Td (Solution: 42) Tj ET EMC\n"), true)
	c2a := p.stream("", []byte("BT /F1"), false)
	c2b := p.stream("", []byte(" 12 Tf 72 700 Td (Exercise 2) Tj ET\n"), false)
	res := fmt.Sprintf("/Resources << /Font << /F1 %d 0 R >> /Properties << /MC0 %d 0 R >> >>", fontN, ocg)
	pg1 := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R %s >>", pagesN, c1, res))
	pg2 := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents [%d 0 R %d 0 R] %s >>", pagesN, c2a, c2b, res))
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R %d 0 R] /Count 2 /MediaBox [0 0 612 792] >>", pg1, pg2))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	ps, d := mustSubset(t, p.bytes(cat), PageRange{From: 1, To: 2})
	if !bytes.Contains(ps.Data, []byte("/MC0")) || !bytes.Contains(ps.Data, []byte("/OCG")) {
		t.Errorf("the layer is gone from the subset:\n%s", ps.Data)
	}
	got := readAll(t, d)
	for _, want := range []string{"Solution: 42", "Exercise 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("subset reads %q, want %q", got, want)
		}
	}
}
