// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// A deadline in the middle of a large SVG keeps the markup read so far
// (with the timeout note) and stops there.
func TestSVGSourceKeepsTheFirstPartOnDeadline(t *testing.T) {
	t.Parallel()
	svg := "<svg>" + strings.Repeat(`<g id="x"/>`, 3*8192) + `<g id="END"/></svg>`
	d, err := SVGSource(cancelAfter(1), []byte(svg), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(d, NoteTimeout) {
		t.Errorf("notes %q", d.Notes)
	}
	c, err := d.Read(Selection{}, 0)
	if err != nil || !strings.Contains(c.Text, `<g id="x"/>`) || strings.Contains(c.Text, "END") {
		t.Errorf("text %d bytes, %v", len(c.Text), err)
	}
}
