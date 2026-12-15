// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"strings"
	"testing"
)

// unquote decodes batch data as encoding/json does, without falling back
// to it, for everything PHP's json_encode writes: escapes, emoji as
// surrogate pairs, lone surrogates and invalid UTF-8. In the corpus, U+
// stands for a backslash and "u" (a JSON \u escape), so no editor or
// tool turns the escapes into the characters they stand for.
func TestUnquoteMatchesEncodingJSON(t *testing.T) {
	t.Parallel()
	esc := strings.NewReplacer("U+", `\`+"u")
	for _, lit := range []string{
		`""`,
		`"ab"`,
		`"a\\b"`,
		`"\"\\\/\b\f\n\r\t"`,
		`"U+00e9U+00E9 cafU+00e9"`,
		`"U+d83dU+de00"`,                // an emoji as PHP writes it
		`"xU+d83dU+de00yU+d83cU+df89z"`, // two emoji between letters
		`"U+d83d"`,                      // a lone high surrogate
		`"U+d83dx"`,                     // a high surrogate before a letter
		`"U+d83dU+0041"`,                // a high surrogate before a non-surrogate escape
		`"U+de00"`,                      // a lone low surrogate
		"\"\x80\"",                      // a lone continuation byte
		"\"a\xffb\"",                    // a byte never valid in UTF-8
		"\"\xc3\xa9\"",                  // an e with acute accent, unescaped
		"\"\xf0\x9f\x98\x80\"",          // an emoji unescaped
		`"{\"id\":7,\"name\":\"A U+00fc B\"}"`,
	} {
		lit = esc.Replace(lit)
		var want string
		if err := json.Unmarshal([]byte(lit), &want); err != nil {
			t.Fatalf("corpus %q: %v", lit, err)
		}
		got, ok := unquote([]byte(lit))
		if !ok || string(got) != want {
			t.Errorf("unquote(%q) = %q, %v; encoding/json gives %q", lit, got, ok, want)
		}
	}
}
