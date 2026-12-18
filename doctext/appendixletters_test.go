// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// Appendices numbered by letters ("A Glossary", "B. Tables") after the
// numbered chapters are found by their letters running A, B, ... or by
// their lettered parts ("A.1"), in any language and without a word like
// "Appendix" before them.
func TestPDFAppendicesByLetters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		heads    []string // the appendix headings and parts, in order
		toc      bool
		want     []entryLevel
		notWants []string
	}{
		{"letters", []string{"A Glossary", "A.1 Terms", "B Tables"}, true,
			[]entryLevel{{"A Glossary", 1}, {"A.1 Terms", 2}, {"B Tables", 1}}, nil},
		{"letters with dots, no contents", []string{"A. Glossar", "B. Tabellen", "C. Literatur"}, false,
			[]entryLevel{{"A. Glossar", 1}, {"B. Tabellen", 1}, {"C. Literatur", 1}}, nil},
		{"one appendix with parts", []string{"A Glossaire", "A.1 Termes", "A.2 Mesures"}, false,
			[]entryLevel{{"A Glossaire", 1}, {"A.1 Termes", 2}, {"A.2 Mesures", 2}}, nil},
		{"a lone heading starting with A", []string{"A Study of Networks"}, false, nil, []string{"A Study of Networks"}},
		{"letters out of order", []string{"C Data", "A Notes"}, false, nil, []string{"C Data", "A Notes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			contents := []string{"1 Introduction 3", "2 Setup 4", "3 Operation 5"}
			if tc.toc {
				for i, h := range tc.heads {
					contents = append(contents, fmt.Sprintf("%s %d", h, 6+i))
				}
			}
			pages := []string{
				headed(large, "User Manual", 1, bodyLines(1, 4)...),
				headed(bold, "Contents", 2, contents...),
				headed(large, "1 Introduction", 3, bodyLines(3, 6)...),
				headed(large, "2 Setup", 4, bodyLines(4, 6)...),
				headed(large, "3 Operation", 5, bodyLines(5, 6)...),
			}
			for i, h := range tc.heads {
				font := large
				if strings.Contains(h, ".") && !strings.HasSuffix(strings.Fields(h)[0], ".") {
					font = bold
				}
				pages = append(pages, headed(font, h, 6+i, bodyLines(6+i, 6)...))
			}
			got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
			want := append([]entryLevel{{"1 Introduction", 1}, {"2 Setup", 1}, {"3 Operation", 1}}, tc.want...)
			if tc.want != nil && fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("outline\n got %v\nwant %v", got, want)
			}
			for _, e := range got {
				for _, nw := range tc.notWants {
					if e.title == nw && e.level == 1 {
						t.Errorf("%q is an appendix: %v", nw, got)
					}
				}
			}
		})
	}
}

// Lettered headings before the first chapter (front matter: "A Note to
// Readers", "B Conventions") are no appendices.
func TestPDFLetteredFrontMatterIsNoAppendix(t *testing.T) {
	t.Parallel()
	pages := []string{
		headed(large, "A Note to Readers", 1, bodyLines(1, 6)...),
		headed(large, "B Conventions", 2, bodyLines(2, 6)...),
		headed(large, "1 Introduction", 3, bodyLines(3, 6)...),
		headed(large, "2 Setup", 4, bodyLines(4, 6)...),
	}
	got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
	seen := false
	for _, e := range got {
		seen = seen || e.title == "1 Introduction"
		if seen && (e.title == "A Note to Readers" || e.title == "B Conventions") {
			t.Errorf("front matter %q taken for an appendix: %v", e.title, got)
		}
		if !seen && e.level > 1 {
			t.Errorf("front matter %q below a heading: %v", e.title, got)
		}
	}
	if !seen {
		t.Errorf("no chapters: %v", got)
	}
}

// An appendix whose heading names only its letter ("Appendix A" set over
// "Glossary", as LaTeX sets a chapter) is titled "A Glossary" when the
// title stands out or the table of contents names it; with a body line
// after it and no such entry it keeps "Appendix A".
func TestPDFBareAppendixGetsItsTitle(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, titleFont string
		toc             []string
		want            []entryLevel
	}{
		{"title stands out", large, nil, []entryLevel{{"A Glossary", 1}, {"B Tables of Units", 1}}},
		{"contents name it", plain, []string{"A Glossary 6", "B Tables of Units 7"},
			[]entryLevel{{"A Glossary", 1}, {"B Tables of Units", 1}}},
		{"contents name it with the word", plain, []string{"Appendix A Glossary 6", "Appendix B Tables of Units 7"},
			[]entryLevel{{"A Glossary", 1}, {"B Tables of Units", 1}}},
		{"a body line follows", plain, nil, []entryLevel{{"Appendix A", 1}, {"Appendix B", 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			contents := append([]string{"1 Introduction 3", "2 Setup 4", "3 Operation 5"}, tc.toc...)
			pages := []string{
				headed(large, "User Manual", 1, bodyLines(1, 4)...),
				headed(bold, "Contents", 2, contents...),
				headed(large, "1 Introduction", 3, bodyLines(3, 6)...),
				headed(large, "2 Setup", 4, bodyLines(4, 6)...),
				headed(large, "3 Operation", 5, bodyLines(5, 6)...),
			}
			for i, title := range []string{"Glossary", "Tables of Units"} {
				p := 6 + i
				pages = append(pages, fmt.Sprintf("BT %s 72 720 Td (Appendix %c) Tj ET\nBT %s 72 690 Td (%s) Tj ET\n", large, 'A'+i,
					tc.titleFont, title)+strings.Replace(textOps(bodyLines(p, 6)...), "760", "660", 1)+
					fmt.Sprintf("BT /F1 9 Tf 300 30 Td (%d) Tj ET\n", p))
			}
			got := outlineEntries(extract(t, twoFontPDF(t, pages...)))
			want := append([]entryLevel{{"1 Introduction", 1}, {"2 Setup", 1}, {"3 Operation", 1}}, tc.want...)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("outline\n got %v\nwant %v", got, want)
			}
		})
	}
}
