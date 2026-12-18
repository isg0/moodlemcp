// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// A raised or lowered run that holds only spaces is no script: the line
// reads on after a space, without empty braces.
func TestPDFEmptyScriptIsASpace(t *testing.T) {
	t.Parallel()
	for _, shift := range []string{"4", "-3"} {
		ops := "BT /F1 12 Tf 72 700 Td (base) Tj /F1 7 Tf 0 " + shift + " Td ( ) Tj /F1 12 Tf 0 " +
			strings.TrimPrefix("-"+shift, "--") + " Td (next) Tj ET\n"
		got := readAll(t, extract(t, buildPDF(t, nil, helv, false, ops, textOps("Second page text"))))
		if !strings.Contains(strings.Join(strings.Fields(got), " "), "base next") || strings.Contains(got, "{") {
			t.Errorf("shift %s: %q", shift, got)
		}
	}
}

// Operators with operands of the wrong kind or too few are skipped; the
// text around them stays.
func TestPDFBadOperandsAreSkipped(t *testing.T) {
	t.Parallel()
	ops := "BT /F1 12 Tf 72 700 Td (first) Tj /A /B Td 5 Td (second) Tj 1 0 0 cm /X 0 0 1 0 0 cm 0 TL T* (third) Tj ET\n" +
		"0 0 m 10 10 l n\n"
	got := readAll(t, extract(t, buildPDF(t, nil, helv, false, ops, textOps("Second page text"))))
	for _, w := range []string{"first", "second", "third"} {
		if !strings.Contains(got, w) {
			t.Errorf("text %q lacks %q", got, w)
		}
	}
}
