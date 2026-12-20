// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"testing"
)

// What unquote does not handle (a raw control character, a cut-off or
// unknown escape, a \u without four hex digits) it hands to encoding/json,
// so jsonText refuses exactly what encoding/json refuses: a broken batch
// answer is an error, never data read in part.
func TestUnquoteRefusesWhatJSONRefuses(t *testing.T) {
	t.Parallel()
	for _, lit := range []string{
		"\"a\x01b\"", // a raw control character
		`"a\"`,       // an escape cut off by the closing quote
		`"a\x41"`,    // an escape JSON does not know
		`"\u12g4"`,   // a \u escape with a non-hex digit
		`"\u12"`,     // a \u escape too short
		"\"a\"b\"",   // a quote inside
	} {
		if out, ok := unquote([]byte(lit)); ok {
			t.Errorf("unquote(%q) = %q, want refused", lit, out)
		}
		var s string
		jsonErr := json.Unmarshal([]byte(lit), &s)
		var jt jsonText
		if err := jt.UnmarshalJSON([]byte(lit)); (err == nil) != (jsonErr == nil) {
			t.Errorf("jsonText(%q): %v; encoding/json: %v", lit, err, jsonErr)
		}
	}
}
