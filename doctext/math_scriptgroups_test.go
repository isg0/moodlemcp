// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"slices"
	"testing"
)

// The script groups the extractor writes after a big operator
// ("∑_{i=1}^{n}", "∫_{x_{0}}^{∞}") are read back when its limits are
// placed: which groups belong to the operator, where they end, and the
// braces around a limit the line first took as a script of the text
// before it. The strings are what lines of a pdfTeX lecture script read
// as before the limits are placed. A wrong split here drops or doubles a
// limit, so a student reads "∑_{i=1}" without its upper bound or with a
// stray brace.
func TestScriptGroupsOfOperators(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		// \sum_{i=1}^{n} a_i: both limits, then the summand.
		{"sub and sup", "_{i=1}^{n} a_{i}", []string{"_{i=1}", "^{n}"}},
		// \int^{b}: only an upper bound, then the integrand.
		{"sup only", "^{b} f(x) dx", []string{"^{b}"}},
		// \int_{x_0}^{\infty}: a script inside the lower bound.
		{"nested braces", "_{x_{0}}^{∞} g", []string{"_{x_{0}}", "^{∞}"}},
		// \sum_{k} x^{k}: the summand's own script is not the operator's.
		{"script after text", "_{k} x^{k}", []string{"_{k}"}},
		// A line broken inside a limit (a long \substack cut by the page
		// edge): the open group is no group.
		{"unclosed group", "^{n", nil},
		{"closed then unclosed", "_{a}^{n", []string{"_{a}"}},
		// A lone mark at the end of a line (a caret typed in text).
		{"lone mark", "^", nil},
		{"group then lone mark", "_{a}^", []string{"_{a}"}},
		// A mark followed by text, not a brace: "x^2" typed in plain text.
		{"mark without brace", "^2 holds", nil},
		{"no scripts", " holds", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := scriptGroups(tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("scriptGroups(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

// attached is where the operator's groups end in its line: the text after
// it is the summand. closeBrace finds the brace that closes a group, -1
// when the line ends first.
func TestOperatorGroupEnds(t *testing.T) {
	t.Parallel()
	line := "so ∑_{i=1}^{n} a_{i} holds"
	from := len("so ∑")
	if got, want := attached(line, from), len("so ∑_{i=1}^{n}"); got != want {
		t.Errorf("attached = %d (%q), want %d (%q)", got, line[from:got], want, line[from:want])
	}
	if got := attached(line, len("so ")); got != len("so ") {
		t.Errorf("attached before the operator = %d, want %d", got, len("so "))
	}
	for _, tc := range []struct {
		text       string
		open, want int
	}{
		{"_{x_{0}} g", 1, 7},
		{"^{a}", 1, 3},
		{"^{a", 1, -1},
		{"^{{a}", 1, -1},
		{"x", 0, -1},
	} {
		if got := closeBrace(tc.text, tc.open); got != tc.want {
			t.Errorf("closeBrace(%q, %d) = %d, want %d", tc.text, tc.open, got, tc.want)
		}
	}
}

// A limit the line read as a script of the text before it ("x = a^{n}"
// for the upper limit n set above a ∑ right after "a") takes its braces
// with it when it moves to the operator; the span [s, e) of the limit
// widens over "^{" and "}" only when both stand right around it.
func TestLimitSpanTakesScriptBraces(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		text         string
		s, e         int
		wantS, wantE int
	}{
		{"superscript of the text before", "a^{n}", 3, 4, 1, 5},
		{"subscript of the text before", "a_{n}", 3, 4, 1, 5},
		{"script at the line start", "^{n}", 2, 3, 0, 4},
		{"script before more text", "a^{n} b", 3, 4, 1, 5},
		{"brace not closed", "a^{n", 3, 4, 3, 4},
		{"other bracket after", "a^{n)", 3, 4, 3, 4},
		{"plain text", "ab", 1, 2, 1, 2},
		{"at the line start", "n", 0, 1, 0, 1},
		{"open brace without mark", "a{n}", 2, 3, 2, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, e := scriptBraces(tc.text, tc.s, tc.e)
			if s != tc.wantS || e != tc.wantE {
				t.Errorf("scriptBraces(%q, %d, %d) = (%d, %d) %q, want (%d, %d) %q", tc.text, tc.s, tc.e,
					s, e, tc.text[s:e], tc.wantS, tc.wantE, tc.text[tc.wantS:tc.wantE])
			}
		})
	}
}
