// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import "testing"

// An image in a description leaves a mark with its alt text, else its
// file name, so a schedule set as a picture does not vanish.
func TestHTMLTextImages(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{`<h5>Übungstermine:</h5><p><img src="https://m.example/webservice/pluginfile.php/1/mod_label/intro/image%20%281%29.png?token=x"></p>`,
			"Übungstermine:\n[image: image (1).png]"},
		{`<p>Plan <img alt="Stundenplan &amp; Räume" src="plan.png"> unten</p>`, "Plan [image: Stundenplan & Räume] unten"},
		{`<img src='@@PLUGINFILE@@/Folie%203.jpg' alt=''>`, "[image: Folie 3.jpg]"},
		{`<IMG SRC="data:image/png;base64,AAAA">`, "[image]"},
		{`<img>`, "[image]"},
		{`<img src="https://m.example/">`, "[image]"},
	} {
		if got := HTMLText(tc.in); got != tc.want {
			t.Errorf("HTMLText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
