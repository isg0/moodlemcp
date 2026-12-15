// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// docxNest is a Word document with one table cell opened n times inside
// itself around one paragraph of size letters (a 1.4 KB file of this
// shape once took the whole server down).
func docxNest(t testing.TB, n, size int) []byte {
	t.Helper()
	doc := `<w:document xmlns:w="w"><w:body><w:tbl><w:tr>` + strings.Repeat(`<w:tc>`, n) +
		`<w:p><w:r><w:t>` + strings.Repeat("D", size) + `</w:t></w:r></w:p>` + strings.Repeat(`</w:tc>`, n) +
		`</w:tr></w:tbl></w:body></w:document>`
	return zipOf(t, "word/document.xml", doc)
}

// A cell nested in itself is one cell: its text is kept once, not once
// per closing tag.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestDocxNestedCellsKeepTheirTextOnce(t *testing.T) {
	data := docxNest(t, 2000, 60_000)
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.docx", "", DefaultLimits())
		if err != nil {
			t.Fatalf("err %v", err)
		}
		if c := d.Chars(); c < 60_000 || c > 61_000 {
			t.Errorf("%d characters, want the cell's 60000 once", c)
		}
	})
}

// A table inside a cell belongs to that cell: the outer row keeps its
// cells before and after it, and the inner rows add no rows of their own.
func TestDocxTableInACellStaysInItsCell(t *testing.T) {
	t.Parallel()
	doc := `<w:document xmlns:w="w"><w:body><w:tbl>` +
		`<w:tr><w:tc><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc>` +
		`<w:tc><w:p><w:r><w:t>b</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>in</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:tc>` +
		`<w:tc><w:p><w:r><w:t>c</w:t></w:r></w:p></w:tc></w:tr>` +
		`<w:tr><w:tc><w:p><w:r><w:t>d</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>x</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:tc></w:tr>` +
		`</w:tbl></w:body></w:document>`
	d := get(t, zipOf(t, "word/document.xml", doc), "a.docx")
	c, err := d.Read(Selection{}, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	want := "| a | b in | c |\n| --- | --- | --- |\n| d x |\n"
	if !strings.Contains(c.Text, want) || strings.Count(c.Text, "---") != 3 {
		t.Errorf("text %q, want %q", c.Text, want)
	}
}

// odsOverflow is a spreadsheet whose first sheet has a row, repeated
// 1000 times, of a cell "a", then column repeats that add up past the
// largest int (the column turns negative), then groups of 1000 repeated
// cells; its second sheet holds a cell "b".
func odsOverflow(t testing.TB, groups int) []byte {
	t.Helper()
	cells := `<table:table-cell><text:p>a</text:p></table:table-cell>` +
		`<table:table-cell table:number-columns-repeated="9223372036854775807"/>` +
		`<table:table-cell table:number-columns-repeated="9223372036853775808"/>` +
		strings.Repeat(`<table:table-cell table:number-columns-repeated="1000"><text:p>yyyyyyyyyyyyyyyy</text:p></table:table-cell>`, groups)
	return zipOf(t, "content.xml", `<office:document-content xmlns:office="o" xmlns:table="t" xmlns:text="x"><office:body>`+
		`<office:spreadsheet><table:table table:name="A"><table:table-row table:number-rows-repeated="1000">`+cells+
		`</table:table-row></table:table><table:table table:name="B"><table:table-row><table:table-cell><text:p>b</text:p>`+
		`</table:table-cell></table:table-row></table:table></office:spreadsheet></office:body></office:document-content>`)
}

// Repeat counts past the sheet's size cannot turn the column negative
// and so pay the text budget back: the cells past column XFD are left
// out, the text stays within its budget and the rest is read.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestODSRepeatOverflowStaysWithinTheBudget(t *testing.T) {
	data := odsOverflow(t, 100)
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.ods", "", DefaultLimits())
		if err != nil {
			t.Fatalf("err %v", err)
		}
		if c := d.Chars(); c > 1<<20 || hasNote(d, NoteBroken) {
			t.Errorf("%d characters, notes %v, want none past column XFD", c, d.Notes)
		}
		for sheet, want := range map[int]string{1: "R1: a", 2: "R1: b"} {
			if c, err := d.Cells(sheet, "A1:A1", 100); err != nil || !strings.Contains(c.Text, want) {
				t.Errorf("sheet %d: %q, %v, want %q", sheet, c.Text, err, want)
			}
		}
	})
}

// The text budget takes no negative charges.
func TestCellsRefusesANegativeCharge(t *testing.T) {
	t.Parallel()
	b := newBuilder(t.Context(), KindOds, UnitSheet, DefaultLimits())
	if b.cells(-1) || !b.stop() {
		t.Error("a negative charge was taken")
	}
	if b.text != 0 {
		t.Errorf("text budget used %d, want 0", b.text)
	}
}

// Sheets past MaxUnits are left out with a note, in a workbook and in
// an OpenDocument spreadsheet.
func TestSheetsPastTheUnitCapAreNoted(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	lim.MaxUnits = 2
	var ws, ods strings.Builder
	for i := range 3 {
		fmt.Fprintf(&ws, `<sheet name="S%d" r:id="rId1"/>`, i)
		fmt.Fprintf(&ods, `<table:table table:name="T%d"><table:table-row><table:table-cell><text:p>v</text:p>`+
			`</table:table-cell></table:table-row></table:table>`, i)
	}
	files := map[string][]byte{
		"a.xlsx": zipOf(t, "xl/workbook.xml", `<workbook xmlns:r="r"><sheets>`+ws.String()+`</sheets></workbook>`,
			"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
			"xl/worksheets/sheet1.xml", `<worksheet><sheetData><row r="1"><c><v>1</v></c></row></sheetData></worksheet>`),
		"a.ods": zipOf(t, "content.xml", `<office:document-content><office:body><office:spreadsheet>`+ods.String()+
			`</office:spreadsheet></office:body></office:document-content>`),
	}
	for name, data := range files {
		d, err := Extract(t.Context(), data, name, "", lim)
		if err != nil || len(d.sheets) != 2 || !hasNote(d, NoteCapped) {
			t.Errorf("%s: err %v, %d sheets, notes %v, want 2 sheets and the capped note", name, err, len(d.sheets), d.Notes)
		}
	}
	lim.MaxUnits = 3
	for name, data := range files {
		if d, err := Extract(t.Context(), data, name, "", lim); err != nil || len(d.sheets) != 3 || len(d.Notes) != 0 {
			t.Errorf("%s at the cap: err %v, %d sheets, notes %v", name, err, len(d.sheets), d.Notes)
		}
	}
}

// A sheet past the size of one part is left out as too large, not as
// damaged, and the sheets after it are read.
func TestXlsxSheetPastTheSizeCapIsCapped(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	lim.MaxStream = 400
	data := zipOf(t, "xl/workbook.xml", `<workbook xmlns:r="r"><sheets><sheet name="Big" r:id="rId1"/><sheet name="Small" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/>`+
			`<Relationship Id="rId2" Target="worksheets/sheet2.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml", `<worksheet><sheetData><row r="1"><c t="inlineStr"><is><t>`+strings.Repeat("x", 500)+`</t></is></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml", `<worksheet><sheetData><row r="1"><c><v>7</v></c></row></sheetData></worksheet>`)
	d, err := Extract(t.Context(), data, "a.xlsx", "", lim)
	if err != nil || !hasNote(d, NoteCapped) || hasNote(d, NoteBroken) {
		t.Fatalf("err %v, notes %v, want the capped note only", err, d.Notes)
	}
	if c, err := d.Cells(1, "A1:A1", 100); err != nil || !strings.Contains(c.Text, "R1: 7") {
		t.Errorf("the sheet after: %q, %v", c.Text, err)
	}
}
