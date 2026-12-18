// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"testing"
)

// Every escape of a JSON string, and the literals unquote leaves to
// encoding/json, decode to what encoding/json makes of them; what
// encoding/json refuses, jsonText refuses too.
func TestJSONTextEscapes(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		`"\"\\\/\b\f\n\r\t"`, `"\u00e4\u20AC"`, `"\uD83D\uDE00"`, `"\ud83d"`, `"\ud83dx"`, `"\ud83d\u0041"`,
		`"\u12"`, `"\u12G4"`, `"\x"`, `"ab\"`, "\"a\x01b\"", `"\xff"`, `"plain"`, `null`, `17`, `"`,
	} {
		var want string
		werr := json.Unmarshal([]byte(in), &want)
		var got jsonText
		gerr := json.Unmarshal([]byte(in), &got)
		if (werr == nil) != (gerr == nil) {
			t.Errorf("%s: encoding/json %v, jsonText %v", in, werr, gerr)
			continue
		}
		if werr == nil && string(got) != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
	if r := hex4([]byte("00e")); r != -1 {
		t.Errorf("hex4 of three digits = %d", r)
	}
}

// A scalar takes a string, a number, a boolean or null as text.
func TestScalarForms(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Scalar{`"7"`: "7", `7`: "7", `true`: "true", `null`: "", "\t2.5\n": "2.5"} {
		var s Scalar
		if err := s.UnmarshalJSON([]byte(in)); err != nil || s != want {
			t.Errorf("%s: %q %v, want %q", in, s, err, want)
		}
	}
}

// An older site names a discussion only by its id.
func TestDiscussionIDFallsBackToID(t *testing.T) {
	t.Parallel()
	if id := (Discussion{ID: 9}).DiscussionID(); id != 9 {
		t.Errorf("id %d", id)
	}
	if id := (Discussion{ID: 9, Discussion: 4}).DiscussionID(); id != 4 {
		t.Errorf("id %d", id)
	}
}
