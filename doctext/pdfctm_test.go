// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// Text placed with cm (each piece in its own q ... Q with a translation,
// the text matrix left at the origin) is laid out by the current
// transformation matrix: each piece is its own line, the same as when
// the text matrix places it.
func TestPDFTextPlacedByTheTransformationMatrix(t *testing.T) {
	t.Parallel()
	want := []string{"Slide Title", "First bullet", "Second bullet", "Footer 1"}
	cases := map[string]string{
		"cm": "q 1 0 0 1 72 480 cm BT /F1 24 Tf 0 0 Td (Slide Title) Tj ET Q\n" +
			"q 1 0 0 1 72 400 cm BT /F1 18 Tf 0 0 Td (First bullet) Tj ET Q\n" +
			"q 1 0 0 1 72 360 cm BT /F1 18 Tf 0 0 Td (Second bullet) Tj ET Q\n" +
			"q 1 0 0 1 72 30 cm BT /F1 10 Tf 0 0 Td (Footer 1) Tj ET Q\n",
		// Nested q: the inner cm adds to the outer one and Q restores it.
		"nested": "q 1 0 0 1 72 0 cm q 1 0 0 1 0 480 cm BT /F1 24 Tf (Slide Title) Tj ET Q\n" +
			"q 1 0 0 1 0 400 cm BT /F1 18 Tf (First bullet) Tj ET Q\n" +
			"q 0.5 0 0 0.5 0 360 cm BT /F1 36 Tf (Second bullet) Tj ET Q Q\n" +
			"BT /F1 10 Tf 72 30 Td (Footer 1) Tj ET\n",
		// One BT with pieces that cm moves in between (text matrix unchanged).
		"one text object": "BT /F1 18 Tf ET q 1 0 0 1 72 480 cm BT (Slide Title) Tj ET Q " +
			"q 1 0 0 1 72 400 cm BT (First bullet) Tj ET Q q 1 0 0 1 72 360 cm BT (Second bullet) Tj ET Q " +
			"q 1 0 0 1 72 30 cm BT (Footer 1) Tj ET Q\n",
		"text matrix": "BT /F1 24 Tf 1 0 0 1 72 480 Tm (Slide Title) Tj ET\nBT /F1 18 Tf 1 0 0 1 72 400 Tm (First bullet) Tj ET\n" +
			"BT /F1 18 Tf 1 0 0 1 72 360 Tm (Second bullet) Tj ET\nBT /F1 10 Tf 1 0 0 1 72 30 Tm (Footer 1) Tj ET\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := pageLines(t, buildPDF(t, nil, helv, false, content))
			if !slices.Equal(got, want) {
				t.Errorf("lines %q, want %q", got, want)
			}
		})
	}
}

// Words a scaled cm places next to each other stay on one line with one
// space: the gap is measured on the page, not in text space.
func TestPDFScaledMatrixKeepsWordGaps(t *testing.T) {
	t.Parallel()
	content := "q 0.1 0 0 0.1 72 700 cm BT /F1 120 Tf (Graph) Tj 1000 0 Td (theory) Tj ET Q\n" +
		"q 0.1 0 0 0.1 72 680 cm BT /F1 120 Tf (next) Tj ET Q\n"
	got := pageLines(t, buildPDF(t, nil, helv, false, content))
	if want := []string{"Graph theory", "next"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// A form's /Matrix places its text, and a cm inside the form ends with
// it. Saves deeper than the kept stack still pair with their Q, so the
// matrix after them is the one before them.
func TestPDFFormMatrixAndDeepSaves(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cat := p.add("")
	pages := p.add("")
	font := p.add(helv)
	form := p.stream(fmt.Sprintf("/Type /XObject /Subtype /Form /Matrix [1 0 0 1 72 400] /Resources << /Font << /F1 %d 0 R >> >>", font),
		[]byte("BT /F1 18 Tf (First bullet) Tj ET 1 0 0 1 0 -400 cm"), false)
	deep := maxSaveDepth + 6
	content := "BT /F1 18 Tf (Slide Title) Tj ET /Fm Do\n" +
		"BT /F1 10 Tf 72 30 Td (Footer) Tj ET\n" +
		"q q q 1 0 0 1 0 -500 cm " + strings.Repeat("q ", deep) + "1 0 0 1 0 900 cm " + strings.Repeat("Q ", deep) +
		"BT /F1 10 Tf 110 530 Td (1) Tj ET Q Q Q\n"
	cs := p.stream("", []byte(content), false)
	pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> "+
		"/XObject << /Fm %d 0 R >> >> >>", pages, cs, font, form))
	p.set(pages, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", pg))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pages))
	got := pageLines(t, p.bytes(cat))
	if want := []string{"Slide Title", "First bullet", "Footer 1"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}
