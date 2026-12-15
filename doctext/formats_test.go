// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

// zipOf packs files (name, content pairs) into a zip.
func zipOf(t testing.TB, files ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i+1 < len(files); i += 2 {
		f, err := w.Create(files[i])
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(files[i+1]))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func get(t *testing.T, data []byte, name string) *Doc {
	t.Helper()
	d, err := Extract(t.Context(), data, name, "", DefaultLimits())
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d
}

func outlineOf(d *Doc) string {
	secs, _ := d.Outline(0)
	var out []string
	for _, s := range secs {
		out = append(out, fmt.Sprintf("%d:%s@%d-%d", s.Level, s.Title, s.From, s.To))
	}
	return strings.Join(out, " | ")
}

const wNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

func TestDocx(t *testing.T) {
	t.Parallel()
	doc := `<w:document ` + wNS + `><w:body>
<w:p><w:pPr><w:pStyle w:val="berschrift1"/></w:pPr><w:r><w:t>Einführung</w:t></w:r></w:p>
<w:p><w:r><w:t xml:space="preserve">Die Prüfung ist </w:t></w:r><w:r><w:t>schriftlich.</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Woche</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Thema</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>1</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Graphen</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>Details</w:t></w:r></w:p>
<w:p><w:r><w:drawing><wp:docPr xmlns:wp="x" descr="Ein Baumdiagramm"/></w:drawing></w:r></w:p>
</w:body></w:document>`
	styles := `<w:styles ` + wNS + `><w:style w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style></w:styles>`
	notes := `<w:footnotes ` + wNS + `><w:footnote><w:p><w:r><w:t>Siehe Skript.</w:t></w:r></w:p></w:footnote></w:footnotes>`
	d := get(t, zipOf(t, "word/document.xml", doc, "word/styles.xml", styles, "word/footnotes.xml", notes), "a.docx")
	text := readAll(t, d)
	for _, want := range []string{"Die Prüfung ist schriftlich.", "| Woche | Thema |\n| --- | --- |\n| 1 | Graphen |", "[image: Ein Baumdiagramm]",
		"Footnote: Siehe Skript."} {
		if !strings.Contains(text, want) {
			t.Errorf("docx text lacks %q:\n%s", want, text)
		}
	}
	if got := outlineOf(d); got != "1:Einführung@1-8 | 2:Details@6-8" {
		t.Errorf("outline %q", got)
	}
}

const pNS = `xmlns:p="p" xmlns:a="a" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

func slide(title, body string, footer bool) string {
	s := `<p:sld ` + pNS + `><p:cSld><p:spTree>` +
		`<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>` + title + `</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:txBody><a:p><a:r><a:t>` + body + `</a:t></a:r></a:p></p:txBody></p:sp>`
	if footer {
		s += `<p:sp><p:nvSpPr><p:nvPr><p:ph type="sldNum"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>7</a:t></a:r></a:p></p:txBody></p:sp>`
	}
	return s + `<p:pic><p:nvPicPr><p:cNvPr id="4" descr="Graph mit 5 Knoten"/></p:nvPicPr></p:pic></p:spTree></p:cSld></p:sld>`
}

func TestPptx(t *testing.T) {
	t.Parallel()
	pres := `<p:presentation ` + pNS + `><p:sldIdLst><p:sldId id="257" r:id="rId3"/><p:sldId id="256" r:id="rId2"/></p:sldIdLst></p:presentation>`
	rels := `<Relationships><Relationship Id="rId2" Target="slides/slide1.xml"/><Relationship Id="rId3" Target="slides/slide2.xml"/></Relationships>`
	notesRel := `<Relationships><Relationship Id="rId1" Target="../notesSlides/notesSlide1.xml"/></Relationships>`
	notes := `<p:notes ` + pNS + `><p:cSld><p:spTree><p:sp><p:txBody><a:p><a:r><a:t>Hier erklären, warum Bäume kreisfrei sind.</a:t></a:r></a:p></p:txBody></p:sp></p:spTree></p:cSld></p:notes>`
	d := get(t, zipOf(t, "ppt/presentation.xml", pres, "ppt/_rels/presentation.xml.rels", rels,
		"ppt/slides/slide1.xml", slide("Bäume", "Ein Baum ist kreisfrei.", true), "ppt/slides/slide2.xml", slide("Graphen", "Knoten und Kanten.", true),
		"ppt/slides/_rels/slide1.xml.rels", notesRel, "ppt/notesSlides/notesSlide1.xml", notes), "deck.pptx")
	if d.Unit != UnitSlide || d.Units() != 2 {
		t.Fatalf("units %d", d.Units())
	}
	if got := outlineOf(d); got != "1:Graphen@1-1 | 1:Bäume@2-2" {
		t.Errorf("outline (presentation order) %q", got)
	}
	text := readAll(t, d)
	for _, want := range []string{"[slide 2: Bäume]\nBäume\nEin Baum ist kreisfrei.", "Notes: Hier erklären", "[image: Graph mit 5 Knoten]"} {
		if !strings.Contains(text, want) {
			t.Errorf("pptx lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "\n7\n") || !strings.Contains(strings.Join(d.Removed, ";"), "slide dates, footers and numbers") {
		t.Errorf("slide number kept or not named: %v\n%s", d.Removed, text)
	}
	if us := d.UnitInfos(); !us[0].ImageHeavy {
		t.Errorf("image heavy %+v", us)
	}
}

func TestXlsxAndCells(t *testing.T) {
	t.Parallel()
	wb := `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Punkte" r:id="rId1"/></sheets></workbook>`
	rels := `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`
	shared := `<sst><si><t>Name</t></si><si><t>Punkte</t></si><si><r><t>An</t></r><r><t>na</t></r></si></sst>`
	sheet := `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
		`<row r="2"><c r="A2" t="s"><v>2</v></c><c r="C2"><f>SUM(1,2)</f><v>3</v></c></row>` +
		`<row r="5"><c r="B5" t="inlineStr"><is><t>spät</t></is></c></row></sheetData></worksheet>`
	d := get(t, zipOf(t, "xl/workbook.xml", wb, "xl/_rels/workbook.xml.rels", rels, "xl/sharedStrings.xml", shared,
		"xl/worksheets/sheet1.xml", sheet), "p.xlsx")
	if got := outlineOf(d); got != "1:Punkte (3 rows × 3 columns, A1:C5)@1-1" {
		t.Errorf("outline %q", got)
	}
	if text := readAll(t, d); !strings.Contains(text, "R2: Anna |  | 3\nR5:  | spät") {
		t.Errorf("rows %q", text)
	}
	c, err := d.Cells(1, "B1:C2", 0)
	if err != nil || c.Text != "R1: Punkte\nR2:  | 3\n" {
		t.Errorf("cells %q %v", c.Text, err)
	}
	if c, _ := d.Cells(1, "5:5", 0); c.Text != "R5:  | spät\n" {
		t.Errorf("row %q", c.Text)
	}
	if c, _ := d.Cells(1, "A:A", 6); c.Continue == "" || c.To != 1 {
		t.Errorf("capped %+v", c)
	}
	if _, err := d.Cells(2, "A1", 0); !errors.Is(err, ErrNoSheet) {
		t.Errorf("sheet 2: %v", err)
	}
	if _, err := d.Cells(1, "1A:", 0); !errors.Is(err, ErrCells) {
		t.Errorf("bad range: %v", err)
	}
}

func TestODF(t *testing.T) {
	t.Parallel()
	odt := `<office:document-content xmlns:office="o" xmlns:text="t"><office:body><office:text>
<text:h text:outline-level="1">Kapitel 1</text:h><text:p>Ein<text:s text:c="2"/>Text<text:tab/>mit <text:span>Spanne</text:span>.</text:p>
<text:h text:outline-level="2">Abschnitt</text:h><text:p>Mehr.</text:p></office:text></office:body></office:document-content>`
	d := get(t, zipOf(t, "content.xml", odt), "a.odt")
	if got := outlineOf(d); got != "1:Kapitel 1@1-4 | 2:Abschnitt@3-4" {
		t.Errorf("odt outline %q", got)
	}
	if text := readAll(t, d); !strings.Contains(text, "Ein  Text\tmit Spanne.") {
		t.Errorf("odt %q", text)
	}
	odp := `<office:document-content xmlns:office="o" xmlns:text="t" xmlns:draw="d" xmlns:presentation="p"><office:body><office:presentation>
<draw:page draw:name="page1"><draw:frame presentation:class="title"><draw:text-box><text:p>Titel A</text:p></draw:text-box></draw:frame>
<draw:frame><draw:text-box><text:p>Inhalt A</text:p></draw:text-box></draw:frame><draw:frame><draw:image/></draw:frame>
<presentation:notes><draw:frame><draw:text-box><text:p>Sprechernotiz</text:p></draw:text-box></draw:frame></presentation:notes></draw:page>
<draw:page draw:name="page2"><draw:frame><draw:text-box><text:p>Nur Text</text:p></draw:text-box></draw:frame></draw:page>
</office:presentation></office:body></office:document-content>`
	d = get(t, zipOf(t, "content.xml", odp), "a.odp")
	if d.Units() != 2 || outlineOf(d) != "1:Titel A@1-1 | 1:Nur Text@2-2" {
		t.Errorf("odp %d %q", d.Units(), outlineOf(d))
	}
	if text := readAll(t, d); !strings.Contains(text, "Notes: Sprechernotiz") {
		t.Errorf("odp notes %q", text)
	}
}

func TestZipLimits(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("a", 3<<20)
	data := zipOf(t, "word/document.xml", "<w:document><w:body><w:p><w:r><w:t>"+big+"</w:t></w:r></w:p></w:body></w:document>")
	if _, err := Extract(t.Context(), data, "bomb.docx", "", DefaultLimits()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("ratio: %v", err)
	}
	lim := DefaultLimits()
	lim.MaxEntries = 1
	if _, err := Extract(t.Context(), zipOf(t, "a", "1", "b", "2"), "x.docx", "", lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entries: %v", err)
	}
	if _, err := Extract(t.Context(), []byte("PK broken"), "x.pptx", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("broken: %v", err)
	}
	if _, err := Extract(t.Context(), zipOf(t, "other.xml", "<a/>"), "x.xlsx", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("missing part: %v", err)
	}
}

func TestHTMLMarkdownText(t *testing.T) {
	t.Parallel()
	d := get(t, []byte(`<html><head><style>p{}</style><script>var x="<p>";</script></head><body><h1>Kurs</h1>`+
		`<p>Die <b>Klausur</b> &amp; das Projekt.</p><!-- hidden --><table><tr><td>A</td><td>B</td></tr></table><h2>Termine</h2>`+
		`<pre>  code   kept</pre><p>Ende<br/>neu</p></body></html>`), "a.html")
	text := readAll(t, d)
	for _, want := range []string{"Kurs\nDie Klausur & das Projekt.", "code   kept", "Ende\nneu"} {
		if !strings.Contains(text, want) {
			t.Errorf("html lacks %q: %q", want, text)
		}
	}
	if strings.Contains(text, "var x") || strings.Contains(text, "hidden") || outlineOf(d) != "1:Kurs@1-7 | 2:Termine@4-7" {
		t.Errorf("html %q outline %q", text, outlineOf(d))
	}
	if got := HTMLText("<p>a</p><p>b &lt; c</p>"); got != "a\nb < c" {
		t.Errorf("HTMLText %q", got)
	}
	md := "# Titel\nText\n```\n# kein Titel\n```\nUnter\n---\n## Zwei ##\n"
	if got := outlineOf(get(t, []byte(md), "r.md")); got != "1:Titel@1-8 | 2:Unter@6-7 | 2:Zwei@8-8" {
		t.Errorf("md outline %q", got)
	}
	txt := "Skript\n\n1 Einleitung\nText hier.\n1.1 Motivation\nMehr Text.\n2 Grundlagen\nNoch mehr."
	if got := outlineOf(get(t, []byte(txt), "s.txt")); got != "1:1 Einleitung@3-6 | 2:1.1 Motivation@5-6 | 1:2 Grundlagen@7-8" {
		t.Errorf("txt outline %q", got)
	}
	// Latin-1 and UTF-16 text.
	if got := readAll(t, get(t, []byte("Gr\xf6\xdfe"), "a.txt")); got != "Größe\n" {
		t.Errorf("latin1 %q", got)
	}
	if got := readAll(t, get(t, []byte{0xff, 0xfe, 'h', 0, 'i', 0}, "a.txt")); got != "hi\n" {
		t.Errorf("utf16 %q", got)
	}
	// Plain text without headings: blocks of lines.
	long := strings.Repeat("zeile\n", 450)
	if got := outlineOf(get(t, []byte(long), "a.log")); got != "1:zeile@1-200 | 1:zeile@201-400 | 1:zeile@401-450" {
		t.Errorf("blocks %q", got)
	}
}

func TestCodeOutlineMarkersLicense(t *testing.T) {
	t.Parallel()
	src := "// Copyright 2026 Example\n// Licensed under the MIT license.\n// See LICENSE.\n\npackage main\n\ntype Tree struct{}\n\n" +
		"func (t *Tree) Insert(v int) {\n\t// TODO: your code here\n}\n\nfunc main() {\n\tif x() {\n\t}\n}\n"
	d := get(t, []byte(src), "tree.go")
	if got := outlineOf(d); got != "1:(start)@1-6 | 1:type Tree struct{}@7-8 | 1:func (t *Tree) Insert(v int) {@9-12 | 1:func main() {@13-16" {
		t.Errorf("go outline %q", got)
	}
	if ms := d.Markers(0); len(ms) != 1 || ms[0].Line != 10 || !strings.Contains(ms[0].Text, "TODO") {
		t.Errorf("markers %+v", ms)
	}
	if !strings.HasPrefix(readAll(t, d), "[license header, lines 1-3]\n\npackage main") || d.Removed[0] != "license header" {
		t.Errorf("license %q %v", readAll(t, d), d.Removed)
	}
	py := "class Graph:\n    def add(self):\n        raise NotImplementedError\n\ndef main():\n    pass\n"
	if got := outlineOf(get(t, []byte(py), "g.py")); got != "1:class Graph:@1-4 | 2:def add(self):@2-4 | 1:def main():@5-6" {
		t.Errorf("py outline %q", got)
	}
	for name, want := range map[string]string{
		"A.java": "public class A {", "a.c": "int main(void) {", "a.js": "export function f() {", "a.hs": "f :: Int",
		"a.r": "f <- function(x) {", "a.m": "function y = f(x)", "a.rs": "fn main() {", "a.sh": "build() {",
		"a.sql": "CREATE TABLE t (", "a.rb": "class A", "a.php": "function f() {", "a.kt": "fun main() {", "a.cs": "public class A {",
		"a.cpp": "class A {",
	} {
		if got := outlineOf(get(t, []byte("\n"+want+"\n  x\n"), name)); !strings.Contains(got, want) {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, want := range map[string]bool{"x_test.go": true, "test_a.py": true, "ATest.java": true, "a.spec.ts": true, "main.go": false} {
		if IsTestFile("dir/"+name) != want {
			t.Errorf("IsTestFile(%s)", name)
		}
	}
}

func TestLaTeXBibNotebookDataSVG(t *testing.T) {
	t.Parallel()
	tex := "\\documentclass{article}\n\\section{Graphen $G=(V,E)$}\nText $\\sum_i x_i$.\n\\subsection*{Bäume}\n" +
		"\\begin{frame}{Beispiel}\nx\n\\end{frame}\n"
	d := get(t, []byte(tex), "s.tex")
	if got := outlineOf(d); got != "1:Graphen $G=(V,E)$@2-7 | 2:Bäume@4-7 | 3:Beispiel@5-7" {
		t.Errorf("tex outline %q", got)
	}
	if !strings.Contains(readAll(t, d), "$\\sum_i x_i$") {
		t.Error("math not kept")
	}
	if got := outlineOf(get(t, []byte("@book{knuth,\n title={TAOCP}}\n@article{a1, x}\n"), "r.bib")); got != "1:@book{knuth,@1-2 | 1:@article{a1, x}@3-3" {
		t.Errorf("bib %q", got)
	}
	nb := `{"metadata":{"kernelspec":{"language":"python"}},"cells":[{"cell_type":"markdown","source":["# Blatt 2\n","Aufgabe"]},` +
		`{"cell_type":"code","source":"print(1)\n# TODO","outputs":[{"output_type":"stream","text":["1\n"]},` +
		`{"output_type":"display_data","data":{"image/png":"AAAA","text/html":"<b>x</b>"}},{"output_type":"error","ename":"ValueError","evalue":"bad"}]}]}`
	d = get(t, []byte(nb), "b.ipynb")
	text := readAll(t, d)
	for _, want := range []string{"Blatt 2", "```python [cell 2]\nprint(1)\n# TODO\n```", "Output: 1", "[output image: image/png]", "Error: ValueError: bad"} {
		if !strings.Contains(text, want) {
			t.Errorf("notebook lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "AAAA") || len(d.Removed) != 1 || len(d.Markers(0)) != 1 {
		t.Errorf("notebook kept output data or misses notes: %v %v", d.Removed, d.Markers(0))
	}
	if _, err := Extract(t.Context(), []byte("{"), "b.ipynb", "", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("bad notebook %v", err)
	}
	if got := outlineOf(get(t, []byte(`{"name":"x","items":[1,2]}`), "a.json")); got != `1:"name": "x",@2-2 | 1:"items": [@3-7` {
		t.Errorf("json %q", got)
	}
	if got := outlineOf(get(t, []byte("name: x\nlist:\n  - a\n"), "a.yaml")); got != "1:name: x@1-1 | 1:list:@2-3" {
		t.Errorf("yaml %q", got)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><title>Zustandsautomat</title><desc>Zwei Zustände</desc>` +
		`<path d="M0 0 L10 10"/><text x="1">q<tspan>0</tspan></text><g aria-label="Start"/></svg>`
	d = get(t, []byte(svg), "a.svg")
	if text := readAll(t, d); text != "Zustandsautomat\nZwei Zustände\nq 0\nStart\n" || strings.Contains(text, "M0") {
		t.Errorf("svg %q", text)
	}
}

func TestArchives(t *testing.T) {
	t.Parallel()
	z := zipOf(t, "blatt/Main.java", "public class Main {\n  // TODO\n}\n", "blatt/data.bin", "\x00\x01", "blatt/README.md", "# Hinweise\n")
	d := get(t, z, "vorlage.zip")
	if text := readAll(t, d); !strings.Contains(text, "blatt/Main.java\t32 bytes\tcode") || !strings.Contains(text, "blatt/data.bin\t2 bytes\tbinary") {
		t.Errorf("listing %q", text)
	}
	es, err := Entries(z, "vorlage.zip", DefaultLimits())
	if err != nil || len(es) != 3 {
		t.Fatalf("entries %v %v", es, err)
	}
	e, err := ExtractEntry(t.Context(), z, "vorlage.zip", "blatt/Main.java", DefaultLimits())
	if err != nil || len(e.Markers(0)) != 1 || e.Kind != KindCode {
		t.Errorf("entry %v %v", e, err)
	}
	if _, err := ExtractEntry(t.Context(), z, "vorlage.zip", "nope", DefaultLimits()); !errors.Is(err, ErrNoEntry) {
		t.Errorf("missing entry %v", err)
	}
	// tar.gz
	var b bytes.Buffer
	gw := gzip.NewWriter(&b)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "a/notes.txt", Mode: 0o600, Size: 5, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("hallo"))
	_ = tw.WriteHeader(&tar.Header{Name: "a/", Mode: 0o700, Typeflag: tar.TypeDir})
	_ = tw.Close()
	_ = gw.Close()
	e, err = ExtractEntry(t.Context(), b.Bytes(), "v.tar.gz", "a/notes.txt", DefaultLimits())
	if err != nil || readAll(t, e) != "hallo\n" {
		t.Errorf("tgz entry %v", err)
	}
	if _, err := Entries([]byte("nope"), "v.tgz", DefaultLimits()); !errors.Is(err, ErrBroken) {
		t.Errorf("bad tgz %v", err)
	}
	inner := zipOf(t, "x.zip", string(z))
	if _, err := ExtractEntry(t.Context(), inner, "o.zip", "x.zip", DefaultLimits()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("nested %v", err)
	}
}

func TestImages(t *testing.T) {
	t.Parallel()
	img := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
	for x := range 2000 {
		img.SetNRGBA(x, 0, color.NRGBA{R: 255, A: 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	info, err := ImageInfo(b.Bytes())
	if err != nil || info != (Image{Format: "png", Width: 2000, Height: 1000}) {
		t.Errorf("info %+v %v", info, err)
	}
	out, mime, w, h, err := Downscale(b.Bytes(), 1024)
	if err != nil || mime != "image/png" || w != 1024 || h != 512 {
		t.Fatalf("downscale %s %d %d %v", mime, w, h, err)
	}
	if got, _ := ImageInfo(out); got.Width != 1024 {
		t.Errorf("out %+v", got)
	}
	if ImageTokens(1024, 512) != 700 {
		t.Errorf("tokens %d", ImageTokens(1024, 512))
	}
	if _, err := Extract(t.Context(), b.Bytes(), "a.png", "", DefaultLimits()); !errors.Is(err, ErrImage) {
		t.Errorf("extract image %v", err)
	}
	webp := []byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00\xff\x03\x00\xff\x01\x00")
	if got, err := ImageInfo(webp); err != nil || got != (Image{Format: "webp", Width: 1024, Height: 512}) {
		t.Errorf("webp %+v %v", got, err)
	}
	if _, _, _, _, err := Downscale(webp, 100); !errors.Is(err, ErrUnsupported) {
		t.Errorf("webp downscale %v", err)
	}
	if _, err := ImageInfo([]byte("nope")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("not an image %v", err)
	}
}

func TestDetectAndUnsupported(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, mime, want string }{
		{"a.PDF", "", KindPDF}, {"x", "application/pdf", KindPDF}, {"a.docx", "", KindDocx}, {"a", "text/html; charset=utf-8", KindHTML},
		{"a.mp4", "video/mp4", ""}, {"a.heic", "image/heic", "image"}, {"a.weird", "text/x-foo", KindText}, {"a.cc", "", KindCode},
		{"a.tar.gz", "", KindArchive},
	} {
		if got := Detect(c.name, c.mime, nil); got != c.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", c.name, c.mime, got, c.want)
		}
	}
	if _, err := Extract(t.Context(), []byte("x"), "a.mp4", "", DefaultLimits()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("mp4 %v", err)
	}
}

func TestOutlineFindRead(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&src, "# Kapitel %d\n## Teil %d.1\nText über Prüfungen %d.\n", i, i, i)
	}
	d := get(t, []byte(src.String()), "a.md")
	secs, cut := d.Outline(40)
	if !cut || len(secs) != 30 || secs[0].Level != 1 {
		t.Errorf("cut outline %d %v", len(secs), cut)
	}
	if secs, cut := d.Outline(10); !cut || len(secs) != 10 {
		t.Errorf("hard cut %d", len(secs))
	}
	hits, total := d.Find("PRUFUNGEN 7", 3)
	if total != 1 || hits[0].Title != "Teil 7.1" || hits[0].Unit != 21 {
		t.Errorf("find %+v %d", hits, total)
	}
	hits, total = d.Find("Text 12 über", 0)
	if total != 1 || hits[0].Unit != 36 {
		t.Errorf("words %+v %d", hits, total)
	}
	if _, total := d.Find("   ", 0); total != 0 {
		t.Error("empty query")
	}
	c, err := d.Read(Selection{From: 1, To: 0}, 100)
	if err != nil || c.Continue == "" || c.From != 1 {
		t.Fatalf("capped read %+v %v", c, err)
	}
	next, err := d.Read(Selection{Cursor: c.Continue}, 0)
	if err != nil || next.From != c.To+1 || next.To != 90 {
		t.Errorf("continue %+v %v", next, err)
	}
	for _, sel := range []Selection{{Cursor: "L5"}, {Cursor: "X1-2"}, {Cursor: "L9-1"}, {Cursor: "L0-999"}} {
		if _, err := d.Read(sel, 0); !errors.Is(err, ErrCursor) {
			t.Errorf("%+v: %v", sel, err)
		}
	}
	if _, err := d.Read(Selection{Section: 999}, 0); !errors.Is(err, ErrNoSection) {
		t.Errorf("section %v", err)
	}
	if _, err := d.Read(Selection{From: 500}, 0); !errors.Is(err, ErrRange) {
		t.Errorf("range %v", err)
	}
	// A long line has its snippet around the match.
	long := strings.Repeat("x ", 200) + "Treffer" + strings.Repeat(" y", 200)
	hits, _ = get(t, []byte(long), "l.txt").Find("treffer", 1)
	if len(hits) != 1 || !strings.Contains(hits[0].Snippet, "Treffer") || len([]rune(hits[0].Snippet)) > 162 {
		t.Errorf("snippet %q", hits[0].Snippet)
	}
	if d.Tokens() <= 0 || d.Chars() <= 0 {
		t.Error("sizes")
	}
}

func TestRepeatedHeadersAndHyphens(t *testing.T) {
	t.Parallel()
	var pages []string
	for i := 1; i <= 4; i++ {
		pages = append(pages, textOps("Prof. Muster - Algorithmen", fmt.Sprintf("Thema %d", i), fmt.Sprintf("Die Berech- %d", i),
			"Die Berech-", fmt.Sprintf("nung von %c ist leicht.", 'a'+i), fmt.Sprintf("Beispiel %c.", 'p'+i), fmt.Sprintf("Seite %d von 4", i)))
	}
	d := extract(t, buildPDF(t, nil, helv, false, pages...))
	text := readAll(t, d)
	if strings.Contains(text, "Prof. Muster") || strings.Contains(text, "Seite") || !strings.Contains(text, "Thema 2\n") || !strings.Contains(text, "Die Berechnung\nvon c ist leicht.") {
		t.Errorf("text %q", text)
	}
	if got := strings.Join(d.Removed, "; "); got != "repeated header or footer: Prof. Muster - Algorithmen; page numbers" {
		t.Errorf("removed %q", got)
	}
}

func FuzzZip(f *testing.F) {
	f.Add(zipOf(f, "word/document.xml", `<w:document><w:body><w:p><w:r><w:t>x</w:t></w:r></w:p></w:body></w:document>`), "a.docx")
	f.Add(zipOf(f, "content.xml", `<a><text:h>t</text:h></a>`), "a.odp")
	f.Add(zipOf(f, "ppt/presentation.xml", `<p><sldId r:id="1"/></p>`), "a.pptx")
	f.Add(zipOf(f, "xl/workbook.xml", `<w><sheet r:id="1"/></w>`), "a.xlsx")
	f.Add(zipOf(f, "a.txt", "hello"), "a.zip")
	f.Fuzz(func(t *testing.T, data []byte, name string) {
		inTime(t, func(ctx context.Context) {
			d, err := Extract(ctx, data, name, "", DefaultLimits())
			if err == nil {
				_, _ = d.Outline(20)
				_, _ = d.Read(Selection{}, 1000)
				_, _ = d.Cells(1, "A1:B2", 100)
			}
		})
	})
}
