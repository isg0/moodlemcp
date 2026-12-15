// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// docxOf is a docx whose document body is body (paragraphs and tables).
func docxOf(t *testing.T, body string, more ...string) []byte {
	t.Helper()
	return zipOf(t, append([]string{"word/document.xml", `<w:document ` + wNS + `><w:body>` + body + `</w:body></w:document>`}, more...)...)
}

func wp(text string) string { return `<w:p><w:r><w:t>` + text + `</w:t></w:r></w:p>` }

// noise is text that does not compress well (about 1.7:1).
func noise(n int) string {
	var b strings.Builder
	x := uint32(1)
	for b.Len() < n {
		x = x*1664525 + 1013904223
		b.WriteByte("abcdefghijklmnopqrstuvwxyz ,."[x>>24%29])
	}
	return b.String()
}

// The archive limits: 0 is no cap; an archive or entry exactly at a cap
// reads whole, one past it is refused; the total shrinks with what was
// unpacked; a ratio cap applies to large, well-compressed entries only.
func TestZipLimitEdges(t *testing.T) {
	t.Parallel()
	small := docxOf(t, wp("Last word here"))
	doc := `<w:document ` + wNS + `><w:body>` + wp("Last word here") + `</w:body></w:document>`
	read := func(data []byte, lim Limits) (string, error) {
		d, err := Extract(t.Context(), data, "a.docx", "", lim)
		if err != nil {
			return "", err
		}
		return readAll(t, d), nil
	}
	lim := DefaultLimits()
	for _, tc := range []struct {
		name string
		set  func(*Limits)
		ok   bool
	}{
		{"no entry cap", func(l *Limits) { l.MaxEntries = 0 }, true},
		{"entries exact", func(l *Limits) { l.MaxEntries = 1 }, true},
		{"no total cap", func(l *Limits) { l.MaxUncompressed = 0 }, true},
		{"stream exact", func(l *Limits) { l.MaxStream = int64(len(doc)) }, true},
		{"stream one short", func(l *Limits) { l.MaxStream = int64(len(doc) - 1) }, false},
		{"total exact", func(l *Limits) { l.MaxUncompressed = int64(len(doc)) }, true},
	} {
		l := lim
		tc.set(&l)
		got, err := read(small, l)
		if tc.ok && (err != nil || !strings.Contains(got, "Last word here")) {
			t.Errorf("%s: %q %v", tc.name, got, err)
		}
		if !tc.ok && !errors.Is(err, ErrTooLarge) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	l := lim
	l.MaxEntries = 1
	if _, err := read(docxOf(t, wp("x"), "word/styles.xml", "<w:styles/>"), l); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entries over: %v", err)
	}
	// Two parts that fit one by one but not together: the second is not read.
	notes := `<w:footnotes ` + wNS + `><w:footnote>` + wp("A footnote") + `</w:footnote></w:footnotes>`
	two := docxOf(t, wp("Body"), "word/footnotes.xml", notes)
	body := `<w:document ` + wNS + `><w:body>` + wp("Body") + `</w:body></w:document>`
	l = lim
	l.MaxUncompressed = int64(len(body) + len(notes) - 1)
	if got, err := read(two, l); err != nil || strings.Contains(got, "A footnote") {
		t.Errorf("total over: %q %v", got, err)
	}
	l.MaxUncompressed++
	if got, err := read(two, l); err != nil || !strings.Contains(got, "A footnote") {
		t.Errorf("total exact: %q %v", got, err)
	}
	// Large entries: a bomb without a ratio cap reads; poorly compressed
	// text over 1 MiB reads; exactly 1 MiB of a bomb reads.
	bomb := docxOf(t, wp(strings.Repeat("a", 3<<20)))
	l = lim
	l.MaxRatio = 0
	if _, err := read(bomb, l); err != nil {
		t.Errorf("no ratio cap: %v", err)
	}
	if _, err := read(docxOf(t, wp(noise(3<<19))), lim); err != nil {
		t.Errorf("poorly compressed: %v", err)
	}
	pre := `<w:document ` + wNS + `><w:body><w:p><w:r><w:t>`
	post := `</w:t></w:r></w:p></w:body></w:document>`
	mib := zipOf(t, "word/document.xml", pre+strings.Repeat("a", 1<<20-len(pre)-len(post))+post)
	if _, err := read(mib, lim); err != nil {
		t.Errorf("1 MiB bomb: %v", err)
	}
}

// xmlWalk asks stop every 8192 tokens and ends when it says so.
func TestXMLWalkStops(t *testing.T) {
	t.Parallel()
	data := []byte("<r>" + strings.Repeat("<a/>", 20000) + "</r>")
	calls, tokens := 0, 0
	stop := func() bool { calls++; return calls > 1 }
	if err := xmlWalk(data, stop, func(xml.Token) { tokens++ }); err != nil {
		t.Fatal(err)
	}
	if tokens != 8192 {
		t.Errorf("%d tokens after the stop", tokens)
	}
}

// Word styles: a custom style id named "heading N" in styles.xml is a
// heading (other styles are not); outline level 9 is body text.
func TestDocxStylesAndParagraphs(t *testing.T) {
	t.Parallel()
	styles := `<w:styles ` + wNS + `><w:style w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
		`<w:style w:styleId="Custom1"><w:name w:val="heading 2"/></w:style>` +
		`<w:style w:styleId="Deep"><w:name w:val="Deep"/><w:pPr><w:outlineLvl w:val="9"/></w:pPr></w:style></w:styles>`
	body := `<w:p><w:pPr><w:pStyle w:val="Custom1"/></w:pPr><w:r><w:t>Styled heading</w:t></w:r></w:p>` +
		`<w:p><w:pPr><w:pStyle w:val="Normal"/></w:pPr><w:r><w:t>Normal text</w:t></w:r></w:p>` +
		`<w:p><w:pPr><w:outlineLvl w:val="9"/></w:pPr><w:r><w:t>Body level</w:t></w:r></w:p>` +
		`<w:p><w:pPr><w:pStyle w:val="Deep"/></w:pPr><w:r><w:t>Deep style</w:t></w:r></w:p>` +
		`<w:p></w:p>` + wp("After the gap") +
		`<w:tbl><w:tr><w:tc>` + wp("a") + `<w:p></w:p>` + wp("b") + `</w:tc></w:tr></w:tbl>`
	notes := `<w:footnotes ` + wNS + `><w:footnote><w:p></w:p>` + wp("Note") + `</w:footnote></w:footnotes>`
	d := get(t, docxOf(t, body, "word/styles.xml", styles, "word/footnotes.xml", notes), "a.docx")
	if got := outlineOf(d); got != "2:Styled heading@1-9" {
		t.Errorf("outline %q", got)
	}
	if got := readAll(t, d); got != "Styled heading\nNormal text\nBody level\nDeep style\n\nAfter the gap\n| a b |\n| --- |\nFootnote: Note\n" {
		t.Errorf("text %q", got)
	}
}

// deck is a pptx of the slides (slide XML) in order.
func deck(t *testing.T, slides ...string) []byte {
	t.Helper()
	var ids, rels strings.Builder
	files := []string{}
	for i, s := range slides {
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, i+1)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Target="slides/slide%d.xml"/>`, i+1, i+1)
		files = append(files, fmt.Sprintf("ppt/slides/slide%d.xml", i+1), s)
	}
	files = append(files, "ppt/presentation.xml", `<p:presentation `+pNS+`><p:sldIdLst>`+ids.String()+`</p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels", `<Relationships>`+rels.String()+`</Relationships>`)
	return zipOf(t, files...)
}

// Slides: MaxUnits caps them (0 is none) with a note; a centered title is
// a title, a body placeholder is not; an alt text before any picture is
// not shown.
func TestPptxEdges(t *testing.T) {
	t.Parallel()
	data := deck(t, slide("One", "first", false), slide("Two", "second", false))
	for _, tc := range []struct {
		max, units int
		capped     bool
	}{{0, 2, false}, {1, 1, true}, {2, 2, false}} {
		lim := DefaultLimits()
		lim.MaxUnits = tc.max
		d, err := Extract(t.Context(), data, "a.pptx", "", lim)
		if err != nil || d.Units() != tc.units || hasNote(d, NoteCapped) != tc.capped || hasNote(d, NoteBroken) {
			t.Errorf("max %d: %v units %d notes %q", tc.max, err, d.Units(), d.Notes)
		}
	}
	ctr := `<p:sld ` + pNS + `><p:cSld><p:spTree>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="1" descr="Not a picture"/><p:nvPr><p:ph type="ctrTitle"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Centered</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:nvSpPr><p:nvPr><p:ph type="body"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Body text</a:t></a:r></a:p></p:txBody></p:sp>` +
		`</p:spTree></p:cSld></p:sld>`
	d := get(t, deck(t, ctr), "b.pptx")
	if got := outlineOf(d); got != "1:Centered@1-1" {
		t.Errorf("ctrTitle outline %q", got)
	}
	if got := readAll(t, d); strings.Contains(got, "Not a picture") || !strings.Contains(got, "[slide 1: Centered]") {
		t.Errorf("text %q", got)
	}
}

// workbook is an xlsx of named sheets (sheet XML each).
func workbook(t *testing.T, shared string, sheets ...[2]string) []byte {
	t.Helper()
	var list, rels strings.Builder
	var files []string
	for i, s := range sheets {
		fmt.Fprintf(&list, `<sheet name="%s" r:id="rId%d"/>`, s[0], i+1)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		files = append(files, fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), `<worksheet><sheetData>`+s[1]+`</sheetData></worksheet>`)
	}
	files = append(files, "xl/workbook.xml", `<workbook xmlns:r="r"><sheets>`+list.String()+`</sheets></workbook>`,
		"xl/_rels/workbook.xml.rels", `<Relationships>`+rels.String()+`</Relationships>`)
	if shared != "" {
		files = append(files, "xl/sharedStrings.xml", shared)
	}
	return zipOf(t, files...)
}

// Sheets: MaxUnits caps them (0 is none) with a note; rows without numbers count on;
// empty rows are left out; a shared-string index past the table stays as
// it is; cells without references take the next column; the last column
// is XFD; references in lower case and with Z parse.
func TestXlsxEdges(t *testing.T) {
	t.Parallel()
	data := workbook(t, "", [2]string{"First", `<row r="1"><c r="A1"><v>1</v></c></row>`}, [2]string{"Second", `<row r="1"><c r="A1"><v>2</v></c></row>`})
	for _, tc := range []struct{ max, units int }{{0, 2}, {1, 1}, {2, 2}} {
		lim := DefaultLimits()
		lim.MaxUnits = tc.max
		d, err := Extract(t.Context(), data, "a.xlsx", "", lim)
		if err != nil || d.Units() != tc.units || hasNote(d, NoteCapped) != (tc.units < 2) || len(d.Notes) > 1 {
			t.Errorf("max %d: %v units %d notes %q", tc.max, err, d.Units(), d.Notes)
		}
	}
	shared := `<sst><si><t>zero</t></si></sst>`
	rows := `<row><c t="s"><v>0</v></c><c><f>1+1</f><v>2</v></c></row>` +
		`<row r="3"/><row r="4"><c r="A4"><v></v></c></row>` +
		`<row r="5"><c r="A5" t="s"><v>1</v></c><c r="Z5"><v>z</v></c></row>` +
		`<row r="6"><c r="XFD6"><v>last</v></c><c r="XFE6"><v>past</v></c></row>`
	d := get(t, workbook(t, shared, [2]string{"S", rows}), "b.xlsx")
	c, err := d.Cells(1, "A1:B9", 0)
	if err != nil || c.Text != "R1: zero | 2\nR5: 1 | \nR6:  | \n" || c.From != 1 || c.To != 6 {
		t.Errorf("cells %+v %v", c, err)
	}
	if c, _ := d.Formulas(1, "B1", 0); c.Text != "R1: =1+1\n" {
		t.Errorf("formula column %q", c.Text)
	}
	low, _ := d.Cells(1, "z5:z5", 0)
	up, _ := d.Cells(1, "Z5", 0)
	if low.Text != "R5: z\n" || up.Text != low.Text {
		t.Errorf("Z5 %q %q", up.Text, low.Text)
	}
	if c, _ := d.Cells(1, "XFD6", 0); c.Text != "R6: last\n" {
		t.Errorf("XFD6 %q", c.Text)
	}
	if strings.Contains(readAll(t, d), "past") {
		t.Error("a cell past XFD is kept")
	}
	if d.HasFormulas() != true {
		t.Error("formula not seen")
	}
	if get(t, data, "a.xlsx").HasFormulas() {
		t.Error("HasFormulas without formulas")
	}
	// Cells within maxRunes: whole rows, From names the first row.
	var many strings.Builder
	for r := 1; r <= 10; r++ {
		fmt.Fprintf(&many, `<row r="%d"><c r="A%d"><v>value%02d</v></c></row>`, r+10, r+10, r)
	}
	d = get(t, workbook(t, "", [2]string{"S", many.String()}), "c.xlsx")
	c, _ = d.Cells(1, "A:A", 40)
	if c.Text != "R11: value01\nR12: value02\nR13: value03\n" || c.From != 11 || c.To != 13 {
		t.Errorf("capped cells %+v", c)
	}
	// Rows of 12 characters and a line break: 45 fits three, not four.
	if c, _ := d.Cells(1, "A:A", 45); strings.Count(c.Text, "\n") != 3 || c.Tokens != EstimateTokens(39) {
		t.Errorf("cells at 45: %+v", c)
	}
}

// Sheet cells are charged their text and one slot each: a budget of
// exactly N adjacent cells keeps them all.
func TestXlsxCellCharge(t *testing.T) {
	t.Parallel()
	var row strings.Builder
	row.WriteString(`<row r="1">`)
	for c := 1; c <= 10; c++ {
		fmt.Fprintf(&row, `<c r="%s1"><v>vv</v></c>`, colName(c))
	}
	row.WriteString(`</row>`)
	data := workbook(t, "", [2]string{"S", row.String()})
	for _, tc := range []struct {
		text   int64
		capped bool
	}{{2 * 10 * (2 + slotCost), false}, {2*10*(2+slotCost) - 2, true}} {
		lim := DefaultLimits()
		lim.MaxText = tc.text
		d, err := Extract(t.Context(), data, "a.xlsx", "", lim)
		if err != nil || hasNote(d, NoteCapped) != tc.capped {
			t.Errorf("MaxText %d: %v notes %q", tc.text, err, d.Notes)
		}
	}
}

// odfDoc is an OpenDocument content.xml body.
func odfDoc(body string) string {
	return `<office:document-content xmlns:office="o" xmlns:text="t" xmlns:draw="d" xmlns:presentation="p" xmlns:table="tb"><office:body>` +
		body + `</office:body></office:document-content>`
}

// Presentations: slide titles name the slides, images count per slide,
// content before the first slide is left out.
func TestOdpEdges(t *testing.T) {
	t.Parallel()
	odp := odfDoc(`<office:presentation><draw:frame><draw:image/></draw:frame><text:p>Before any slide</text:p>` +
		`<draw:frame presentation:class="title"><draw:text-box><text:p>Early title</text:p></draw:text-box></draw:frame>` +
		`<draw:page><draw:frame presentation:class="title"><draw:text-box><text:p>Titel A</text:p></draw:text-box></draw:frame>` +
		`<draw:frame><draw:image/></draw:frame></draw:page>` +
		`<draw:page><draw:frame><draw:text-box><text:p>` + words("w", 80) + `</text:p></draw:text-box></draw:frame></draw:page></office:presentation>`)
	d := get(t, zipOf(t, "content.xml", odp), "a.odp")
	got := readAll(t, d)
	if !strings.Contains(got, "[slide 1: Titel A]") || strings.Contains(got, "Before any slide") || strings.Contains(got, "Early title") {
		t.Errorf("text %q", got)
	}
	if us := d.UnitInfos(); len(us) != 2 || !us[0].ImageHeavy || us[1].ImageHeavy {
		t.Errorf("units %+v", us)
	}
}

// Spreadsheets: a cell's paragraphs are joined by a space, a value
// without text is the text, MaxUnits caps the sheets (0 is none), a
// formula's namespace is dropped, padding and repeated rows are charged.
func TestOdsEdges(t *testing.T) {
	t.Parallel()
	table := func(name, rows string) string {
		return `<table:table table:name="` + name + `">` + rows + `</table:table>`
	}
	cell := func(s string) string { return `<table:table-cell><text:p>` + s + `</text:p></table:table-cell>` }
	ods := odfDoc(`<office:spreadsheet>` + table("A",
		`<table:table-row><table:table-cell><text:p>a</text:p><text:p>b</text:p></table:table-cell>`+
			`<table:table-cell office:value="42"/>`+
			`<table:table-cell table:formula="of:=A1"><text:p>x</text:p></table:table-cell>`+
			`<table:table-cell table:formula="abcdefgh:=B1"><text:p>y</text:p></table:table-cell>`+
			`<table:table-cell table:formula="abcdefghi:=C1"><text:p>z</text:p></table:table-cell>`+
			`<table:table-cell table:formula=":=D1"><text:p>w</text:p></table:table-cell></table:table-row>`) +
		table("B", `<table:table-row>`+cell("second")+`</table:table-row>`) + `</office:spreadsheet>`)
	data := zipOf(t, "content.xml", ods)
	d := get(t, data, "a.ods")
	if c, _ := d.Cells(1, "A1:F1", 0); c.Text != "R1: a b | 42 | x | y | z | w\n" {
		t.Errorf("cells %q", c.Text)
	}
	if c, _ := d.Formulas(1, "C1:F1", 0); c.Text != "R1: =A1 | =B1 | abcdefghi:=C1 | :=D1\n" {
		t.Errorf("formulas %q", c.Text)
	}
	for _, tc := range []struct{ max, units int }{{0, 2}, {1, 1}, {2, 2}} {
		lim := DefaultLimits()
		lim.MaxUnits = tc.max
		d, err := Extract(t.Context(), data, "a.ods", "", lim)
		if err != nil || d.Units() != tc.units {
			t.Errorf("max %d: %v units %d", tc.max, err, d.Units())
		}
	}
	// A cell after three empty ones costs its text and four slots.
	sparse := zipOf(t, "content.xml", odfDoc(`<office:spreadsheet>`+table("S",
		`<table:table-row><table:table-cell table:number-columns-repeated="3"/>`+cell("vv")+`</table:table-row>`)+`</office:spreadsheet>`))
	for _, tc := range []struct {
		text   int64
		capped bool
	}{{2 * (2 + 4*slotCost), false}, {2*(2+4*slotCost) - 2, true}} {
		lim := DefaultLimits()
		lim.MaxText = tc.text
		d, err := Extract(t.Context(), sparse, "a.ods", "", lim)
		if err != nil || hasNote(d, NoteCapped) != tc.capped {
			t.Errorf("sparse MaxText %d: %v notes %q", tc.text, err, d.Notes)
		}
	}
	// A row repeated 1000 times costs each copy; one row costs its cells.
	rep := func(n int) []byte {
		return zipOf(t, "content.xml", odfDoc(`<office:spreadsheet>`+table("S",
			fmt.Sprintf(`<table:table-row table:number-rows-repeated="%d">`, n)+cell("vv")+cell("ww")+`</table:table-row>`)+`</office:spreadsheet>`))
	}
	lim := DefaultLimits()
	lim.MaxText = 2 * (2*(2+slotCost) + 35) // the cells of one row, and less than twice that
	if d, err := Extract(t.Context(), rep(1), "a.ods", "", lim); err != nil || hasNote(d, NoteCapped) || !strings.Contains(readAll(t, d), "R1: vv | ww") {
		t.Errorf("one row: %v %q", err, d.Notes)
	}
	lim.MaxText = 2 * 10 * 2 * (2 + slotCost) // ten rows
	d, err := Extract(t.Context(), rep(1000), "a.ods", "", lim)
	if err != nil || !hasNote(d, NoteCapped) {
		t.Fatalf("1000 rows: %v %q", err, d.Notes)
	}
	if c, _ := d.Cells(1, "A:B", 0); strings.Count(c.Text, "\n") != 10 {
		t.Errorf("1000 rows keep %d", strings.Count(c.Text, "\n"))
	}
}
