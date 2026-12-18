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
// none), and after the marker of a unit with a drawn bar that could not
// be placed (barMarker) a line that says so. A heading's own line is not written again, also when it is the
// last line of its unit. A line that would read as a heading or a marker
// is escaped. A line document has no markers.
func (d *Doc) Markdown(figure func(unit int) string) string {
	heads := map[int][]Section{}
	for _, s := range d.secs {
		if s.Title != startTitle {
			heads[s.start] = append(heads[s.start], s)
		}
	}
	infos := d.UnitInfos()
	doubt := map[int]bool{}
	for _, l := range d.lines {
		if strings.Contains(l.text, barMarker) {
			doubt[l.unit] = true
		}
	}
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
			if doubt[unit+1] {
				b.WriteString("> " + strings.ToUpper(d.Unit[:1]) + d.Unit[1:] + " " + strconv.Itoa(unit+1) + ": " + barMarker +
					" marks a drawn bar (a fraction bar or an overline) that could not be placed; check the formula on the page.\n")
			}
		}
	}
	// A slide's title that the heading names, while the slide's text
	// has it last (PDF exports put the title placeholder last): that
	// last line is not written again.
	pending := map[string]bool{}
	for i, l := range d.lines {
		if d.Unit != UnitLine {
			markers(min(l.unit, len(infos)))
		}
		if i == 0 || l.unit != d.lines[i-1].unit {
			clear(pending)
		}
		text := strings.TrimSpace(l.text)
		said := false
		for _, s := range heads[i] {
			b.WriteString(strings.Repeat("#", min(s.Level+1, 6)) + " " + s.Title + "\n")
			said = said || s.Title == text
			pending[s.Title] = true
		}
		if said {
			clear(pending)
			continue
		}
		last := d.Unit != UnitLine && (i+1 == len(d.lines) || d.lines[i+1].unit != l.unit)
		if last && pending[text] {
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
