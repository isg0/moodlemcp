// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

// odsBomb is an OpenDocument spreadsheet of tables whose rows and cells
// repeat 1000 times each.
func odsBomb(t testing.TB, tables int) []byte {
	t.Helper()
	var c strings.Builder
	c.WriteString(`<office:document-content><office:body><office:spreadsheet>`)
	for i := range tables {
		fmt.Fprintf(&c, `<table:table table:name="T%d"><table:table-row table:number-rows-repeated="1000">`+
			`<table:table-cell table:number-columns-repeated="1000"><text:p>xx</text:p></table:table-cell>`+
			`</table:table-row></table:table>`, i)
	}
	c.WriteString(`</office:spreadsheet></office:body></office:document-content>`)
	return zipOf(t, "content.xml", c.String())
}

// Repeated rows and columns of an ODS spread out within one text budget:
// the sheets past it are left out with a note.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestODSRepeatsStayWithinTheTextBudget(t *testing.T) {
	data := odsBomb(t, 40)
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.ods", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("err %v, doc %v", err, d)
			return
		}
		if c, err := d.Cells(1, "A1:B2", 1000); err != nil || !strings.Contains(c.Text, "R1: xx | xx") {
			t.Errorf("first sheet cells %q, %v", c.Text, err)
		}
	})
}

// xlsxOf is a workbook of one sheet with the given sheet XML and shared
// strings, packed with method.
func xlsxOf(t testing.TB, method uint16, sheet, shared string) []byte {
	t.Helper()
	files := [][2]string{
		{"[Content_Types].xml", `<Types/>`},
		{"xl/workbook.xml", `<workbook xmlns:r="r"><sheets><sheet name="S" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", sheet},
	}
	if shared != "" {
		files = append(files, [2]string{"xl/sharedStrings.xml", shared})
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range files {
		fw, err := w.CreateHeader(&zip.FileHeader{Name: f[0], Method: method})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(f[1]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// One long shared string named by every cell is charged per cell.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestXlsxSharedStringsStayWithinTheTextBudget(t *testing.T) {
	shared := `<sst><si><t>` + strings.Repeat("word ", 6000) + `</t></si></sst>`
	var s strings.Builder
	s.WriteString(`<worksheet><sheetData>`)
	for r := 1; r <= 100; r++ {
		fmt.Fprintf(&s, `<row r="%d">`, r)
		for range 100 {
			s.WriteString(`<c t="s"><v>0</v></c>`)
		}
		s.WriteString(`</row>`)
	}
	s.WriteString(`</sheetData></worksheet>`)
	data := xlsxOf(t, zip.Deflate, s.String(), shared)
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.xlsx", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("err %v, doc %v", err, d)
			return
		}
		if c, err := d.Cells(1, "A1:A1", 100); err != nil || !strings.HasPrefix(c.Text, "R1: word word") {
			t.Errorf("first cell %q, %v", c.Text, err)
		}
	})
}

// colName is the column name of a 1-based column number.
func colName(c int) string { return strings.TrimSuffix(cellName(c, 1), "1") }

// Cells far to the right are not padded past column 16384 (XFD, the last
// column of Excel), and the padding counts toward the budget.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestXlsxColumnPaddingIsCapped(t *testing.T) {
	var s strings.Builder
	s.WriteString(`<worksheet><sheetData>`)
	for r := 1; r <= 1000; r++ {
		fmt.Fprintf(&s, `<row r="%d">`, r)
		for k := 1; k <= 17; k++ {
			fmt.Fprintf(&s, `<c r="%s%d"><v>1</v></c>`, colName(k*999), r)
		}
		s.WriteString(`</row>`)
	}
	s.WriteString(`</sheetData></worksheet>`)
	data := xlsxOf(t, zip.Store, s.String(), "")
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.xlsx", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("err %v, doc %v", err, d)
			return
		}
		if g := d.sheets[0]; g.cols > maxSheetCols {
			t.Errorf("columns %d", g.cols)
		}
	})
	// A cell past a gap of more than 1000 columns keeps its column.
	far := xlsxOf(t, zip.Store, `<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="BAA1"><v>2</v></c></row></sheetData></worksheet>`, "")
	d := get(t, far, "far.xlsx")
	if c, err := d.Cells(1, "BAA1:BAA1", 100); err != nil || c.Text != "R1: 2\n" {
		t.Errorf("BAA1 %q, %v", c.Text, err)
	}
}

// collapseSpace and wrap, made cheaper for long cells and lines, keep
// their results: compared with the plain forms.
func TestCollapseSpaceAndWrapKeepTheirResults(t *testing.T) {
	t.Parallel()
	oldWrap := func(s string) []string {
		if len([]rune(s)) <= maxLineRunes {
			return []string{s}
		}
		var out []string
		rs := []rune(s)
		for len(rs) > maxLineRunes {
			cut := maxLineRunes
			for i := maxLineRunes; i > maxLineRunes*3/4; i-- {
				if rs[i] == ' ' {
					cut = i
					break
				}
			}
			out = append(out, string(rs[:cut]))
			rs = rs[cut:]
			for len(rs) > 0 && rs[0] == ' ' {
				rs = rs[1:]
			}
		}
		if len(rs) > 0 {
			out = append(out, string(rs))
		}
		return out
	}
	for _, s := range []string{"", " ", "a", "a b", " a", "a ", "a  b", "a\tb", "a b", "ä ö", "x\n",
		strings.Repeat("ab ", 2000), strings.Repeat("ä", 2500), strings.Repeat("wörter ", 400) + strings.Repeat(" ", 900) + "x",
		strings.Repeat("a", 1000), strings.Repeat("a", 1001), strings.Repeat("é", 999) + " " + strings.Repeat("b", 5)} {
		if got, want := collapseSpace(s), strings.Join(strings.Fields(s), " "); got != want {
			t.Errorf("collapseSpace(%.20q) = %.20q, want %.20q", s, got, want)
		}
		if got, want := wrap(s), oldWrap(s); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("wrap(%.20q): %d parts, want %d", s, len(got), len(want))
		}
	}
}
