// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"strings"
	"testing"
)

// clipped keeps Clip's result in the allocation tests.
var clipped string

// Clip counts the runes of a text without copying it, and cuts it where
// the n-th rune ends.
//
//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestClipDoesNotCopyAShortText(t *testing.T) {
	long := strings.Repeat("äb", 50_000)
	if n := testing.AllocsPerRun(5, func() { clipped = Clip(long, 200_000) }); n != 0 {
		t.Errorf("%.0f allocations for a text under the limit", n)
	}
	if n := testing.AllocsPerRun(5, func() { clipped = Clip(long, 3) }); n != 0 {
		t.Errorf("%.0f allocations to cut a text", n)
	}
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"äöü", 2, "äö"}, {"ab", 5, "ab"}, {"ab", 2, "ab"}, {"ab", 0, ""}, {"", 3, ""}, {"a😀b", 2, "a😀"},
	} {
		if got := Clip(c.s, c.n); got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}

// A text with name=value pairs is matched once: the credential values go,
// the other pairs stay as they were.
func TestRedactPairsOnce(t *testing.T) {
	t.Parallel()
	//nolint:gosec // fake credentials, the test data of redaction
	for in, want := range map[string]string{
		"a=1 token=abc&x=2 key=k9": "a=1 token=[redacted]&x=2 key=[redacted]",
		"(wstoken=zz) page=3":      "(wstoken=[redacted]) page=3",
		"no pairs here":            "no pairs here",
		"x=1 y=2":                  "x=1 y=2",
	} {
		if got := RedactString(in); got != want {
			t.Errorf("RedactString(%q) = %q, want %q", in, got, want)
		}
	}
}

// Text with many plain pairs and no credential is returned as it is.
//
//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestRedactPairsWithoutCredentialAllocatesLittle(t *testing.T) {
	if raceOn {
		t.Skip("allocation counts need the race detector off")
	}
	text := strings.Repeat("page=3 sort=name ", 200)
	// The result buffer grows a few times; nothing per pair (a second
	// regex pass per pair costs two allocations each).
	if n := testing.AllocsPerRun(5, func() { RedactString(text) }); n > 40 {
		t.Errorf("%.0f allocations for %d pairs", n, 400)
	}
}

// The character before a pair may be "=" or a letter of several bytes.
func TestRedactPairAfterAnyCharacter(t *testing.T) {
	t.Parallel()
	//nolint:gosec // fake credentials, the test data of redaction
	for in, want := range map[string]string{
		"+=token=abc": "+=token=[redacted]",
		"étoken=abc":  "étoken=[redacted]",
		"ä=1 b=2":     "ä=1 b=2",
	} {
		if got := RedactString(in); got != want {
			t.Errorf("RedactString(%q) = %q, want %q", in, got, want)
		}
	}
}
