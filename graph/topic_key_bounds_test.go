// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"testing"
	"unicode/utf8"
)

// TestTopicKeyLimitsAreInclusive pins the edges of the topic filter, each
// on the side that keeps a real topic: a name of exactly maxTopicRunes
// (80) runes or maxTopicWords (7) words, a key of three letters, a short
// name with a year in it, and units without a number ("Bits und Bytes"
// is a topic, not a measurement). Off by one, each would drop a topic a
// course names.
func TestTopicKeyLimitsAreInclusive(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	long := "Spektralzerlegung selbstadjungierter Operatoren in unendlichdimensionalen Räumen"
	if n := utf8.RuneCountInString(long); n != 80 {
		t.Fatalf("the long name has %d runes, want 80", n)
	}
	for _, tc := range []struct{ in, key string }{
		{long, fold(long)},
		{"Satz von Cayley Hamilton für lineare Abbildungen", "satz von cayley hamilton fuer lineare abbildungen"},
		{"SQL", "sql"},
		{"Turing Maschinen 1936 Beweis", "turing maschinen 1936 beweis"},
		{"Bits und Bytes", "bits und bytes"},
	} {
		if key, _, ok := s.TopicKey(ctx, tc.in); !ok || key != tc.key {
			t.Errorf("TopicKey(%q) = %q, %v; want %q", tc.in, key, ok, tc.key)
		}
	}
}

// TestTopicKeyDropsFourWordFragments pins where a lower-case start turns
// into a sentence fragment: at four words. "lineare abbildungen zwischen
// räumen" is a piece of running text, not a heading, and must not become
// a topic.
func TestTopicKeyDropsFourWordFragments(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	if key, _, ok := s.TopicKey(t.Context(), "lineare abbildungen zwischen räumen"); ok {
		t.Errorf("a four-word fragment is topic %q", key)
	}
}
