// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"testing"
)

// The form keys of a batch are sorted with naturalCompare, and PHP
// answers in body order, so a wrong order misaligns the answers. The
// table pins every branch: letters against digits, equal numbers with
// more leading zeros, equal runs followed by different letters, a key
// that is a prefix of another, and keys that end in a digit (which must
// not read past the end of the string).
func TestNaturalCompareOrdersFormKeys(t *testing.T) {
	t.Parallel()
	sign := func(n int) int {
		switch {
		case n < 0:
			return -1
		case n > 0:
			return 1
		}
		return 0
	}
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"x", "1", 1},
		{"1", "x", -1},
		{"a1b", "a1c", -1},
		{"x1", "x01", -1},
		{"1a", "1b", -1},
		{"a", "ab", -1},
		{"a1", "a2", -1},
		{"r[2]", "r[10]", -1},
		{"r[10]", "r[10]", 0},
		{"", "", 0},
	} {
		if got := sign(naturalCompare(c.a, c.b)); got != c.want {
			t.Errorf("naturalCompare(%q, %q) has sign %d, want %d", c.a, c.b, got, c.want)
		}
		if got := sign(naturalCompare(c.b, c.a)); got != -c.want {
			t.Errorf("naturalCompare(%q, %q) has sign %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

// A form body joins its pairs with "&" and starts with the first pair:
// a leading "&" would hand PHP an empty first key.
func TestEncodeFormJoinsPairs(t *testing.T) {
	t.Parallel()
	if got := encodeForm(url.Values{"b": {"2"}, "a": {"1", "x y"}}); got != "a=1&a=x+y&b=2" {
		t.Errorf("encodeForm = %q", got)
	}
	if got := encodeForm(url.Values{}); got != "" {
		t.Errorf("an empty form = %q", got)
	}
}
