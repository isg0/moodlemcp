// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Block tags, rules and table cells keep the words they separate apart.
func TestHTMLTextBreaks(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a.<hr>B":  "a.\nB",
		"a.<hr/>B": "a.\nB",
		"x<table><tr><td>1</td><td>2</td></tr><tr><th>3</th><td>4</td></tr></table>y": "x\n1 2\n3 4\ny",
		"<ul><li>one</li><li>two</li></ul>":                                           "one\ntwo",
		"one<br>two<br/>three":                                                        "one\ntwo\nthree",
		"a<div>b</div>c":                                                              "a\nb\nc",
		"<h3>Title</h3>Text":                                                          "Title\nText",
		"Q&amp;A <b>bold</b>":                                                         "Q&A bold",
	} {
		if got := moodle.HTMLText(in); got != want {
			t.Errorf("HTMLText(%q) = %q, want %q", in, got, want)
		}
	}
}
