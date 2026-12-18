// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// RTF control symbols: a nonbreaking space and hyphen, escaped braces
// and backslashes, an escaped line break ends a paragraph; binary
// data and a negative \u (the upper half) read right; an outline level
// makes a heading.
func TestRTFSymbolsAndOutlineLevel(t *testing.T) {
	t.Parallel()
	rtf := "{\\rtf1\\ansi{\\pard\\outlinelevel0 Kapitel\\par}" +
		"{\\pard a\\~b\\_c \\{x\\} \\\\y\\\n z\\par}" +
		"{\\pard bin\\bin3 XYZ rest \\u-200? \\'e4\\'zz\\par}}"
	d := get(t, []byte(rtf), "a.rtf")
	text := readAll(t, d)
	for _, want := range []string{"Kapitel", "a b-c {x} \\y", "z", "bin rest \uFF38 äzz"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lacks %q", text, want)
		}
	}
	if strings.Contains(text, "XYZ") {
		t.Errorf("binary data read as text: %q", text)
	}
	if got := outlineOf(d); !strings.HasPrefix(got, "1:Kapitel@") {
		t.Errorf("outline %q", got)
	}
}

// HTML: an unclosed comment or tag ends the text, a script without its
// end tag drops the rest, and a closing tag in another case still ends
// a skipped element.
func TestHTMLUnclosedParts(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ in, want, not string }{
		"comment":   {"<p>kept</p><!-- never closed <p>gone</p>", "kept", "gone"},
		"tag":       {"<p>kept</p><p class=\"x", "kept", "class"},
		"script":    {"<p>kept</p><script>var x = 1; <p>gone</p>", "kept", "gone"},
		"case":      {"<p>one</p><STYLE>p{}</style ><p>two</p>", "two", "p{}"},
		"lookalike": {"<p>one</p><script>a</scr b</script><p>two</p>", "two", "</scr"},
	} {
		got := readAll(t, get(t, []byte(c.in), "a.html"))
		if !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s: text %q", name, got)
		}
	}
}

// Find matches decomposed accents: a combining mark is ignored, a
// combining diaeresis on a, o or u matches the umlaut written out.
func TestFindDecomposedAccents(t *testing.T) {
	t.Parallel()
	d := get(t, []byte("cafe\u0301 au lait\nsie wu\u0308rde gehen\n"), "a.txt")
	if _, n := d.Find("cafe au", 5); n != 1 {
		t.Errorf("cafe: %d hits", n)
	}
	if _, n := d.Find("wuerde", 5); n != 1 {
		t.Errorf("wuerde: %d hits", n)
	}
}
