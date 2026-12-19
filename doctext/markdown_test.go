// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strconv"
	"strings"
	"testing"
)

func figureLine(n int) string { return "> figure on " + strconv.Itoa(n) }

// Markdown: a marker per page (pages without text too), the outline as
// headings without the heading line twice, the figure line after the
// marker of an image-heavy page.
func TestMarkdownPDF(t *testing.T) {
	t.Parallel()
	long := words("t", 80)
	pages := []string{
		"/Im1 Do " + textOps("Figure one"),
		textOps("Text page two", long),
		"",
		textOps("Plain start", "# not a heading", "<!-- page 9 -->", long),
	}
	md := extract(t, markedPDF(t, pages, bookmark{"Alpha", 1}, bookmark{"Beta", 2})).Markdown(figureLine)
	for _, want := range []string{
		"<!-- page 1 -->\n> figure on 1\n",
		"## Alpha\n",
		"<!-- page 2 -->\n## Beta\nText page two\n",
		"<!-- page 3 -->\n",
		"<!-- page 4 -->\n",
		"\\# not a heading\n",
		"\\<!-- page 9 -->\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
	if strings.Count("\n"+md, "\n<!-- page ") != 4 || strings.Contains(md, "figure on 2") || strings.Contains(md, "figure on 4") {
		t.Errorf("markers or figure lines:\n%s", md)
	}
	if strings.Index(md, "<!-- page 1 -->") > strings.Index(md, "<!-- page 2 -->") {
		t.Errorf("order:\n%s", md)
	}
}

func TestMarkdownSlidesAndNoFigureLine(t *testing.T) {
	t.Parallel()
	pres := `<p:presentation ` + pNS + `><p:sldIdLst><p:sldId id="256" r:id="rId2"/><p:sldId id="257" r:id="rId3"/></p:sldIdLst></p:presentation>`
	rels := `<Relationships><Relationship Id="rId2" Target="slides/slide1.xml"/><Relationship Id="rId3" Target="slides/slide2.xml"/></Relationships>`
	d := get(t, zipOf(t, "ppt/presentation.xml", pres, "ppt/_rels/presentation.xml.rels", rels,
		"ppt/slides/slide1.xml", slide("Bäume", "Ein Baum ist kreisfrei.", false),
		"ppt/slides/slide2.xml", slide("Graphen", "Knoten und Kanten.", false)), "deck.pptx")
	md := d.Markdown(func(int) string { return "" })
	for _, want := range []string{"<!-- slide 1 -->\n## Bäume\nEin Baum ist kreisfrei.\n", "<!-- slide 2 -->\n## Graphen\n"} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "\n\n\n") {
		t.Errorf("empty figure line written:\n%q", md)
	}
}

// A page with a drawn bar that could not be placed gets a line after its
// marker that says where to check; other pages get none.
func TestMarkdownBarDoubt(t *testing.T) {
	t.Parallel()
	doubt := "BT /F1 10 Tf 72 700 Td (so ) Tj ET\nBT /F1 10 Tf 87 700 Td (AB) Tj ET\n87 708 3.2 0.4 re f\n"
	md := extract(t, buildPDF(t, nil, helv, false, textOps("plain page"), doubt)).Markdown(func(int) string { return "" })
	want := "<!-- page 2 -->\n> Page 2: " + barMarker + " marks a drawn bar"
	if !strings.Contains(md, want) || strings.Count(md, "marks a drawn bar") != 1 || !strings.Contains(md, "so "+barMarker+"AB") {
		t.Errorf("got\n%s\nwant %q", md, want)
	}
}
