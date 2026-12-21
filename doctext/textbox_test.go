// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// A Word exercise sheet with a text box ("Hint" box): Word writes the box
// twice, as a DrawingML shape in mc:Choice and as a VML copy in
// mc:Fallback for old readers, each with the box's paragraphs. The hint
// is read once; the copy stays hidden to the end of the fallback, past
// its nested elements, and the text after the box is read again.
func TestWordTextBoxReadOnce(t *testing.T) {
	t.Parallel()
	box := wp("Hint: start with the base case.") + wp("Then assume the claim for n.")
	body := wp("Exercise 1. Prove the formula by induction.") +
		`<w:p><w:r><mc:AlternateContent xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006">` +
		`<mc:Choice Requires="wps"><w:drawing><wp:anchor xmlns:wp="wp"><a:graphic xmlns:a="a"><a:graphicData><wps:wsp xmlns:wps="wps"><wps:txbx><w:txbxContent>` +
		box + `</w:txbxContent></wps:txbx></wps:wsp></a:graphicData></a:graphic></wp:anchor></w:drawing></mc:Choice>` +
		`<mc:Fallback><w:pict><v:shape xmlns:v="v"><v:textbox><w:txbxContent>` + box + `</w:txbxContent></v:textbox></v:shape></w:pict></mc:Fallback>` +
		`</mc:AlternateContent></w:r></w:p>` + wp("Exercise 2. Count the edges.")
	text := readAll(t, get(t, docxOf(t, body), "sheet.docx"))
	for _, want := range []string{"Hint: start with the base case.", "Then assume the claim for n.", "Exercise 1.", "Exercise 2. Count the edges."} {
		if n := strings.Count(text, want); n != 1 {
			t.Errorf("%q %d times:\n%s", want, n, text)
		}
	}
}
