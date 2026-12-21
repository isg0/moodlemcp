// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Names of several characters: up to four parts or four code points, one
// more is no name.
func TestLigatureNamesOfFourParts(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"f_f_f_i": "fffi", "f_f_f_f_i": "", "uni0041004200430044": "ABCD", "uni00410042004300440045": "", "t_i": "ti",
	} {
		if got := ligatureName(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// The first and last letters of the math alphabets.
func TestMathAlphabetEnds(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a    alphabet
		want string
	}{{alphaDoubleStruck, "𝔸ℤ𝕒𝕫[`{@"}, {alphaFraktur, "𝔄ℨ𝔞𝔷[`{@"}, {alphaScript, "𝒜𝒵az[`{@"}, {alphaPlain, "AZaz[`{@"}} {
		if got := strings.Map(c.a.letter, "AZaz[`{@"); got != c.want {
			t.Errorf("%v: %s, want %s", c.a, got, c.want)
		}
	}
}

// Only a subset tag (six letters and a plus) is left out of a font's
// name before its family is looked for.
func TestFamilyMetricsSubsetTag(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]*metrics{
		"ABCDEF+Calibri": calibriMetrics, "Calibri": calibriMetrics, "NARROW+Calibri": calibriMetrics, "Calibri+Body": calibriMetrics,
		"BOLDAA+Arial": helveticaMetrics, "ArialNarrow": nil, "ABCDEF+Times": nil,
	} {
		if got := familyMetrics(name); got != want {
			t.Errorf("%s: another table", name)
		}
	}
}

// A spacing accent goes with the letter after it, else with the one
// before it, else it stays.
func TestComposeAccentsBothSides(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"f¨ur": "für", "fu¨r": "für", "xa¨": "xä", "u¨": "ü", "x¨": "x¨", "¨": "¨", "cafe´": "café"} {
		if got := composeAccents(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

// The title of a LaTeX heading ends at its own brace, not at one inside.
func TestTeXTitleWithBraces(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`\section{Sets $\{x\}$ and $a_{ij}$} text {more}`: `Sets $\{x\}$ and $a_{ij}$`,
		`\section{\emph{Trees} and {\bf graphs}}`:         `\emph{Trees} and {\bf graphs}`,
		`\section{Open`: "Open",
	} {
		if got := texTitle(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// A cell name takes the letters A to Z of both cases and rows from 1.
func TestParseCellEnds(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]int{"A1": {1, 1}, "z9": {26, 9}, "a1": {1, 1}, "ZZ12": {702, 12}, "A0": {}, "{1": {}, "A": {}, "1": {}} {
		col, row, ok := parseCell(in)
		if ok != (want != [2]int{}) || ok && (col != want[0] || row != want[1]) {
			t.Errorf("%s: %d %d %v, want %v", in, col, row, ok, want)
		}
	}
}

// A file of an archive as large as the limit is read whole, one a byte
// larger is refused, never cut.
func TestTarEntryAtTheLimit(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	lim.MaxStream = 1000
	for size, want := range map[int]error{999: nil, 1000: nil, 1001: ErrTooLarge} {
		text := strings.Repeat("line of ten\n", size/12) + strings.Repeat("x", size%12) + "end."
		text = text[4:]
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		if err := errors.Join(w.WriteHeader(&tar.Header{Name: "a.txt", Mode: 0o600, Size: int64(size)}), func() error { _, err := w.Write([]byte(text)); return err }(), w.Close()); err != nil {
			t.Fatal(err)
		}
		d, err := ExtractEntry(t.Context(), b.Bytes(), "a.tar", "a.txt", lim)
		if !errors.Is(err, want) {
			t.Errorf("%d bytes: %v, want %v", size, err, want)
			continue
		}
		if err == nil && !strings.HasSuffix(readAll(t, d), "end.\n") {
			t.Errorf("%d bytes: the end is missing", size)
		}
	}
}

// Groups nested past the limit keep the state of the last one kept:
// a skipped group in them stays skipped, the text after them shows.
func TestRTFStateAfterTooManyGroups(t *testing.T) {
	t.Parallel()
	got, _ := rtfText(t, `{\rtf1 `+strings.Repeat("{", maxRTFDepth-1)+`{\*\note secret{deeper} hidden}Visible`+strings.Repeat("}", maxRTFDepth-1)+` Last}`)
	if !strings.Contains(got, "Visible") || !strings.Contains(got, "Last") || strings.Contains(got, "secret") || strings.Contains(got, "hidden") {
		t.Errorf("text %q", got)
	}
}

// Umlauts written out, precomposed or as a letter and its mark find each
// other.
func TestFindUmlautsInEveryForm(t *testing.T) {
	t.Parallel()
	forms := []string{"Prüfung", "Pruefung", "Pru\u0308fung"}
	for _, text := range forms {
		d := get(t, []byte("Eins\nDie "+text+" ist am Montag.\n"), "a.txt")
		for _, q := range forms {
			if hits, _ := d.Find(q, 5); len(hits) != 1 || hits[0].Unit != 2 {
				t.Errorf("%+q in %+q: %+v", q, text, hits)
			}
		}
	}
	for in, want := range map[string]string{"a\u0308o\u0308u\u0308e\u0308": "aeoeuee", "äöüë": "aeoeuee", "x": "x"} {
		if got := foldTranslit(in); got != want {
			t.Errorf("%+q: %q, want %q", in, got, want)
		}
	}
}

// Words on lines of one page are found together, words on two pages are
// not.
func TestFindWordsStaysOnThePage(t *testing.T) {
	t.Parallel()
	d := extract(t, buildPDF(t, nil, helv, false, textOps("Start", "alpha one", "beta two"), textOps("gamma three", "Ende")))
	for q, want := range map[string]int{"beta alpha": 2, "gamma beta": 0} {
		hits, _ := d.Find(q, 5)
		if (len(hits) > 0) != (want > 0) {
			t.Errorf("%s: %+v", q, hits)
		}
	}
}

// The words after a number are a date, not a heading.
func TestIsDateWords(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{
		"März": true, "Mai 2026": true, "December 2026": true, "Dez. 2026": true, "March algorithms": false, "Mai 20b6": false, "Mai 202": false, "Trees": false,
	} {
		if got := isDate(strings.Fields(in)); got != want {
			t.Errorf("%s: %v", in, got)
		}
	}
}

// A header on exactly runningPages pages of a book is a running one; one
// that dropRepeats removes, one on fewer pages and those of slides are
// not.
func TestMarkRunningBounds(t *testing.T) {
	t.Parallel()
	doc := func(landscape int) *Doc {
		return &Doc{Kind: KindPDF, units: make([]unitStat, 10), landscape: landscape}
	}
	count := map[string]int{"chapter": runningPages, "twice": runningPages - 1, "all": 6}
	d := doc(5)
	d.markRunning(count, count, 6)
	if len(d.running) != 1 || !d.running["chapter"] {
		t.Errorf("running %v", d.running)
	}
	d = doc(6)
	d.markRunning(count, count, 6)
	if len(d.running) != 0 {
		t.Errorf("slides: running %v", d.running)
	}
}

// The first and last lines of a page without a known size are its edges.
func TestEdgeKeysNeedARepeat(t *testing.T) {
	t.Parallel()
	d := &Doc{Unit: UnitPage, Kind: KindPDF, units: make([]unitStat, 4)}
	for u := 1; u <= 4; u++ {
		for i := range edgeTop + edgeBottom + 2 {
			text := "Body line of page " + itoa(u) + " no " + itoa(i) + " here"
			if i == edgeTop {
				text = "Repeated remark"
			}
			d.lines = append(d.lines, line{unit: u, text: text})
		}
	}
	d.dropRepeats()
	if n := len(slices.DeleteFunc(slices.Clone(d.lines), func(l line) bool { return l.text != "Repeated remark" })); n != 4 {
		t.Errorf("%d of 4 lines below the top edge kept", n)
	}
}

// Size counts text, cells and formulas, each with what holding it takes;
// the cache that keeps documents is bounded by it.
func TestDocSizeCountsEveryPart(t *testing.T) {
	t.Parallel()
	d := &Doc{units: make([]unitStat, 2), lines: []line{{text: "four"}, {text: "fünf"}}}
	text := int64(2*64 + 4 + 40 + 5 + 40)
	if got := d.Size(); got != text {
		t.Errorf("text: %d, want %d", got, text)
	}
	d.sheets = []grid{{cells: [][]string{{"abc", ""}, {"de"}}, formulas: map[[2]int]string{{0, 0}: "A1+B1"}}}
	if got, want := d.Size(), text+3+2+3*slotCost+5+48; got != want {
		t.Errorf("sheet: %d, want %d", got, want)
	}
}
