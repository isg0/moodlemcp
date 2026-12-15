// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// Formulas: cells show the cached values; Formulas shows the formula text
// where a cell has one (a shared formula's followers name their master).
func TestXlsxFormulas(t *testing.T) {
	t.Parallel()
	wb := `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="S" r:id="rId1"/></sheets></workbook>`
	rels := `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`
	sheet := `<worksheet><sheetData><row r="1"><c r="A1"><v>1</v></c><c r="B1"><f>A1*2</f><v>2</v></c></row>` +
		`<row r="2"><c r="A2"><v>3</v></c><c r="B2"><f t="shared" ref="B2:B3" si="0">A2&lt;5</f><v>1</v></c></row>` +
		`<row r="3"><c r="A3"><v>7</v></c><c r="B3"><f t="shared" si="0"/><v>0</v></c></row></sheetData></worksheet>`
	d := get(t, zipOf(t, "xl/workbook.xml", wb, "xl/_rels/workbook.xml.rels", rels, "xl/worksheets/sheet1.xml", sheet), "f.xlsx")
	if !d.HasFormulas() {
		t.Error("HasFormulas")
	}
	if c, _ := d.Cells(1, "A1:B3", 0); c.Text != "R1: 1 | 2\nR2: 3 | 1\nR3: 7 | 0\n" {
		t.Errorf("values %q", c.Text)
	}
	c, err := d.Formulas(1, "A1:B3", 0)
	if err != nil || c.Text != "R1: 1 | =A1*2\nR2: 3 | =A2<5\nR3: 7 | =(shared formula of B2)\n" {
		t.Errorf("formulas %q %v", c.Text, err)
	}
	if c, _ := d.Formulas(1, "A:B", 12); !strings.HasPrefix(c.Continue, "formulas ") {
		t.Errorf("continue %+v", c)
	}
	if _, err := d.Formulas(3, "A1", 0); !errors.Is(err, ErrNoSheet) {
		t.Errorf("sheet: %v", err)
	}
}

// ODS: sheets like xlsx (repeated rows and columns, text and values,
// formulas on request).
func TestODS(t *testing.T) {
	t.Parallel()
	ods := `<office:document-content xmlns:office="o" xmlns:table="tb" xmlns:text="t"><office:body><office:spreadsheet>
<table:table table:name="Punkte">
<table:table-row><table:table-cell office:value-type="string"><text:p>Name</text:p></table:table-cell><table:table-cell><text:p>Punkte</text:p></table:table-cell></table:table-row>
<table:table-row table:number-rows-repeated="2"><table:table-cell table:number-columns-repeated="3"/></table:table-row>
<table:table-row><table:table-cell><text:p>Jürgen</text:p></table:table-cell><table:table-cell office:value-type="float" office:value="12.5" table:formula="of:=[.C4]+2"><text:p>12,5</text:p></table:table-cell><table:table-cell table:number-columns-repeated="2" office:value-type="float" office:value="10.5"><text:p>10,5</text:p></table:table-cell><table:table-cell table:number-columns-repeated="1020"/></table:table-row>
<table:table-row table:number-rows-repeated="1048570"><table:table-cell table:number-columns-repeated="1024"/></table:table-row>
</table:table>
<table:table table:name="Leer"></table:table>
</office:spreadsheet></office:body></office:document-content>`
	d := get(t, zipOf(t, "content.xml", ods), "p.ods")
	if d.Kind != KindOds || d.Unit != UnitSheet || d.Units() != 2 {
		t.Fatalf("kind %s unit %s units %d", d.Kind, d.Unit, d.Units())
	}
	if got := outlineOf(d); !strings.HasPrefix(got, "1:Punkte (2 rows × 4 columns, A1:D4)@1-1") {
		t.Errorf("outline %q", got)
	}
	if c, _ := d.Cells(1, "A1:D4", 0); c.Text != "R1: Name | Punkte\nR4: Jürgen | 12,5 | 10,5 | 10,5\n" {
		t.Errorf("cells %q", c.Text)
	}
	if c, _ := d.Formulas(1, "B4", 0); c.Text != "R4: =[.C4]+2\n" || !d.HasFormulas() {
		t.Errorf("formulas %q", c.Text)
	}
	if Detect("x", "application/vnd.oasis.opendocument.spreadsheet", nil) != KindOds {
		t.Error("ods by MIME")
	}
}

// RTF: paragraphs, outline levels as headings, escapes and Unicode; the
// font table, styles, pictures and other destinations left out.
func TestRTF(t *testing.T) {
	t.Parallel()
	rtf := `{\rtf1\ansi\ansicpg1252\deff0{\fonttbl{\f0 Times New Roman;}}{\colortbl;\red0\green0\blue0;}` +
		`{\stylesheet{\s1\outlinelevel0 heading 1;}}{\info{\title Geheim}}` + "\r\n" +
		`\pard\s1\outlinelevel0\b Kapitel 1\b0\par` + "\r\n" +
		`\pard Die Pr\'fcfung ist am 3.\~M\u228?rz.\line Zweite Zeile\tab mit Tab.\par` +
		`{\*\generator Word;}{\pict\pngblip 89504e47}` +
		`\pard\outlinelevel1 Abschnitt \{1\}\par` +
		`\pard\uc2 Stra\u223**e \endash  Ende \u-10179??\u-8704??\par}`
	d := get(t, []byte(rtf), "a.rtf")
	if d.Kind != KindRTF {
		t.Fatalf("kind %s", d.Kind)
	}
	text := readAll(t, d)
	for _, want := range []string{"Kapitel 1", "Die Prüfung ist am 3. März.", "Zweite Zeile\tmit Tab.", "Abschnitt {1}", "Straße – Ende 😀"} {
		if !strings.Contains(text, want) {
			t.Errorf("rtf text lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"Times", "Geheim", "Word", "89504e47", "heading 1"} {
		if strings.Contains(text, not) {
			t.Errorf("rtf text has %q:\n%s", not, text)
		}
	}
	if got := outlineOf(d); !strings.HasPrefix(got, "1:Kapitel 1@1-") || !strings.Contains(got, "2:Abschnitt {1}@") {
		t.Errorf("outline %q", got)
	}
	if Detect("x.rtf", "", nil) != KindRTF || Detect("x", "text/rtf", nil) != KindRTF || Detect("x", "application/rtf", nil) != KindRTF {
		t.Error("rtf detection")
	}
	// Deep nesting and a broken file stay bounded.
	deep := []byte(`{\rtf1 ` + strings.Repeat("{", 100_000) + "x" + strings.Repeat("}", 100_000) + "}")
	if _, err := Extract(t.Context(), deep, "d.rtf", "", DefaultLimits()); err != nil {
		t.Errorf("deep: %v", err)
	}
	if _, err := Extract(t.Context(), []byte("not rtf"), "n.rtf", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("broken: %v", err)
	}
}

// SVGSource: the drawing's markup without its path data, scripts,
// styles, embedded images and editor data.
func TestSVGSource(t *testing.T) {
	t.Parallel()
	svg := `<?xml version="1.0"?><!DOCTYPE svg><svg xmlns="http://www.w3.org/2000/svg" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" viewBox="0 0 10 10">` +
		`<title>Baum</title><style>.a{fill:red}</style><script>alert(1)</script><metadata>m</metadata>` +
		`<g id="n1" inkscape:label="Knoten" onclick="x()"><path class="a" d="M0 0 L10 10 Z"/><polygon points="1,2 3,4"/>` +
		`<text x="1" y="2">Wurzel &amp; Blatt</text></g><image href="data:image/png;base64,AAAA" width="5"/><inkscape:grid/></svg>`
	d, err := SVGSource(t.Context(), []byte(svg), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	text := readAll(t, d)
	for _, want := range []string{`<svg xmlns="http://www.w3.org/2000/svg"`, `viewBox="0 0 10 10"`, "<title>Baum</title>",
		`<path class="a"/>`, `<text x="1" y="2">Wurzel &amp; Blatt</text>`, `<image width="5"/>`, `<polygon/>`} {
		if !strings.Contains(text, want) {
			t.Errorf("source lacks %q:\n%s", want, text)
		}
	}
	for _, not := range []string{"M0 0", "fill:red", "alert", "onclick", "base64", "inkscape", "1,2", "DOCTYPE", "<?xml", "<metadata"} {
		if strings.Contains(text, not) {
			t.Errorf("source keeps %q:\n%s", not, text)
		}
	}
	if len(d.Removed) == 0 {
		t.Error("removed names nothing")
	}
	if _, err := SVGSource(t.Context(), []byte("<svg><g>"), DefaultLimits()); err != nil {
		t.Errorf("unclosed: %v", err)
	}
	if _, err := SVGSource(t.Context(), []byte("no xml"), DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("broken: %v", err)
	}
}

func FuzzRTFODSSVG(f *testing.F) {
	f.Add([]byte(`{\rtf1{\fonttbl x}\pard\outlinelevel0 T\'e4荤?\par}`), "a.rtf")
	f.Add(zipOf(f, "content.xml", `<a><table:table table:name="s"><table:table-row table:number-rows-repeated="3">`+
		`<table:table-cell table:number-columns-repeated="2" table:formula="of:=1"><text:p>x</text:p></table:table-cell>`+
		`</table:table-row></table:table></a>`), "a.ods")
	f.Add([]byte(`<svg><path d="M0"/><text>t</text></svg>`), "a.svg")
	f.Fuzz(func(t *testing.T, data []byte, name string) {
		inTime(t, func(ctx context.Context) {
			if d, err := Extract(ctx, data, name, "", DefaultLimits()); err == nil {
				_, _ = d.Outline(20)
				_, _ = d.Read(Selection{}, 1000)
				_, _ = d.Formulas(1, "A1:B2", 100)
			}
			if d, err := SVGSource(ctx, data, DefaultLimits()); err == nil {
				_, _ = d.Read(Selection{}, 1000)
			}
		})
	})
}
