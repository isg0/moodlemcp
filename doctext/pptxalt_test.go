// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// FI8-5: alt text that a tool filled in by itself (Google Slides' shape
// names, PowerPoint's numbered picture names) is left out, and so does
// not become the slide's title either; a shape after a picture keeps its
// own alt text out of the text. A described picture keeps its alt text,
// and every picture counts.
func TestPptxGenericAltText(t *testing.T) {
	t.Parallel()
	pic := func(id, descr string) string {
		return `<p:pic><p:nvPicPr><p:cNvPr id="` + id + `" name="` + descr + `" descr="` + descr + `"/></p:nvPicPr></p:pic>`
	}
	s := `<p:sld ` + pNS + `><p:cSld><p:spTree>` +
		pic("2", "Google Shape;56;p13") +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" descr="Google Shape;57;p13"/></p:nvSpPr><p:txBody><a:p><a:r><a:t>Dijkstra's algorithm</a:t></a:r></a:p></p:txBody></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="4" descr="A described shape"/></p:nvSpPr><p:txBody><a:p><a:r><a:t>Relax every edge.</a:t></a:r></a:p></p:txBody></p:sp>` +
		pic("5", "Picture 3") + pic("6", "Grafik 2") + pic("7", "Bild 1") + pic("8", "image 4") + pic("9", "Graph with 5 nodes") +
		`</p:spTree></p:cSld></p:sld>`
	d := get(t, deck(t, s, slide("Next", "Second slide.", false)), "g.pptx")
	if got := outlineOf(d); !strings.HasPrefix(got, "1:Dijkstra's algorithm@1-1") {
		t.Errorf("outline %q", got)
	}
	text := readAll(t, d)
	for _, bad := range []string{"Google Shape", "Picture 3", "Grafik 2", "Bild 1", "image 4", "A described shape"} {
		if strings.Contains(text, bad) {
			t.Errorf("text has %q:\n%s", bad, text)
		}
	}
	if !strings.Contains(text, "[image: Graph with 5 nodes]") || !strings.Contains(text, "[image: Graph mit 5 Knoten]") {
		t.Errorf("described pictures lack their alt text:\n%s", text)
	}
	if n := d.units[0].images; n != 6 {
		t.Errorf("slide 1 counts %d pictures, want 6", n)
	}
}
