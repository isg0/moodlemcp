// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// A slide's table is a Markdown table: its first row is followed by the
// separator row, once per table.
func TestPptxTableSeparatorRow(t *testing.T) {
	t.Parallel()
	row := func(cells ...string) string {
		var b strings.Builder
		b.WriteString(`<a:tr>`)
		for _, c := range cells {
			b.WriteString(`<a:tc><a:txBody><a:p><a:r><a:t>` + c + `</a:t></a:r></a:p></a:txBody></a:tc>`)
		}
		return b.String() + `</a:tr>`
	}
	table := func(rows ...string) string {
		return `<p:graphicFrame><a:graphic><a:graphicData><a:tbl>` + strings.Join(rows, "") + `</a:tbl></a:graphicData></a:graphic></p:graphicFrame>`
	}
	s := `<p:sld ` + pNS + `><p:cSld><p:spTree>` +
		`<p:sp><p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr><p:txBody><a:p><a:r><a:t>Plan</a:t></a:r></a:p></p:txBody></p:sp>` +
		table(row("Start", "Ende", "Thema"), row("10:00", "11:30", "Regression"), row("12:00", "13:30", "Tests")) +
		table(row("A", "B"), row("1", "2")) +
		`</p:spTree></p:cSld></p:sld>`
	md := get(t, deck(t, s), "t.pptx").Markdown(func(int) string { return "" })
	for _, want := range []string{
		"| Start | Ende | Thema |\n| --- | --- | --- |\n| 10:00 | 11:30 | Regression |\n| 12:00 | 13:30 | Tests |\n",
		"| A | B |\n| --- | --- |\n| 1 | 2 |\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
	if n := strings.Count(md, "\n| --- |"); n != 2 {
		t.Errorf("%d separator rows, want 2:\n%s", n, md)
	}
}

// A PDF slide puts its title last in text order: the heading says it, so
// the slide's last line is not written again. The same words elsewhere
// on the slide stay.
func TestMarkdownSlideTitleOnce(t *testing.T) {
	t.Parallel()
	data := pdfWith(t, map[string]string{"F1": helv}, "0 0 720 540",
		slidePage("Allgemeines", nil, "Ein Socket pro Prozess.", "Mehr Text."),
		slidePage("Transport", nil, "Transport", "Der Text geht weiter."),
		slidePage("Sockets", nil, "Ende."))
	md := extract(t, data).Markdown(figureLine)
	for _, want := range []string{
		"## Allgemeines\n",
		"## Transport\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("lacks %q:\n%s", want, md)
		}
	}
	for _, title := range []string{"Allgemeines", "Sockets"} {
		if n := strings.Count(md, title); n != 1 {
			t.Errorf("%q %d times, want once:\n%s", title, n, md)
		}
	}
	if n := strings.Count(md, "Transport"); n != 2 {
		t.Errorf("Transport %d times, want the heading and the body line:\n%s", n, md)
	}
}
