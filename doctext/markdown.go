// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strconv"
	"strings"
)

// Markdown is the text as Markdown: before each page, slide or sheet a
// marker line "<!-- page 4 -->" (also for one without text), the outline
// entries as headings ("##" for level 1, down to "######"), and after the
// marker of an image-heavy unit the line figure returns for it ("" adds
// none). A line that would read as a heading or a marker is escaped. A
// line document has no markers.
func (d *Doc) Markdown(figure func(unit int) string) string {
	heads := map[int][]Section{}
	for _, s := range d.secs {
		if s.Title != startTitle {
			heads[s.start] = append(heads[s.start], s)
		}
	}
	infos := d.UnitInfos()
	var b strings.Builder
	unit := 0
	markers := func(to int) {
		for ; unit < to; unit++ {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString("<!-- " + d.Unit + " " + strconv.Itoa(unit+1) + " -->\n")
			if infos[unit].ImageHeavy {
				if f := figure(unit + 1); f != "" {
					b.WriteString(f + "\n")
				}
			}
		}
	}
	for i, l := range d.lines {
		if d.Unit != UnitLine {
			markers(min(l.unit, len(infos)))
		}
		text := strings.TrimSpace(l.text)
		said := false
		for _, s := range heads[i] {
			b.WriteString(strings.Repeat("#", min(s.Level+1, 6)) + " " + s.Title + "\n")
			said = said || s.Title == text
		}
		if said {
			continue
		}
		if strings.HasPrefix(text, "#") || strings.HasPrefix(text, "<!--") {
			b.WriteByte('\\')
		}
		b.WriteString(l.text + "\n")
	}
	if d.Unit != UnitLine {
		markers(len(infos))
	}
	return b.String()
}
