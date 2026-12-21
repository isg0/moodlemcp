// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// impressSlide is a slide as LibreOffice Impress writes it when the
// author pressed Enter after the last bullet: the text box ends in an
// empty paragraph.
func impressSlide(title, body string) string {
	return `<draw:page><draw:frame presentation:class="title"><draw:text-box><text:p>` + title + `</text:p></draw:text-box></draw:frame>` +
		`<draw:frame><draw:text-box><text:p>` + body + `</text:p><text:p/></draw:text-box></draw:frame></draw:page>`
}

// An Impress lecture deck whose slides each end in an empty paragraph,
// the last slide too: the blank line at the end of every slide is
// dropped, so a slide's text and the next slide's marker sit together,
// and the deck is read in full instead of failing on its very last line.
func TestSlidesEndingInAnEmptyParagraph(t *testing.T) {
	t.Parallel()
	odp := odfDoc(`<office:presentation>` + impressSlide("Sorting", "Insertion sort is stable.") +
		impressSlide("Searching", "Binary search halves the range.") + `</office:presentation>`)
	d := get(t, zipOf(t, "content.xml", odp), "lecture.odp")
	for i, l := range d.lines {
		if strings.TrimSpace(l.text) == "" && (i+1 == len(d.lines) || d.lines[i+1].unit != l.unit) {
			t.Errorf("blank line %d ends slide %d: %+v", i, l.unit, d.lines)
		}
	}
	if d.Units() != 2 {
		t.Errorf("units %d", d.Units())
	}
	text := readAll(t, d)
	for _, want := range []string{"Insertion sort is stable.", "Binary search halves the range."} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.HasSuffix(text, "\n\n") {
		t.Errorf("text ends in a blank line: %q", text)
	}
}
