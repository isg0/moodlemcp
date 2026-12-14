// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A nested validation error names the JSON path of the rule (from the
// schema) and, for an enum, the allowed values; never the value sent.
func TestNestedArgumentErrorsNameThePath(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	probe(t, e, map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"roles": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"student", "tutor", "teacher"}}},
			"rows": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []string{"kind"}, "additionalProperties": false,
				"properties": map[string]any{
					"kind": map[string]any{"type": "string", "enum": []string{"a", "b"}},
					"n":    map[string]any{"type": "integer", "minimum": 1, "maximum": 9},
				},
			}},
		},
	}, map[string]any{})
	cases := map[string]string{
		`{"roles":["MARKEDVALUE"]}`:                 "roles[] must be one of: student, tutor, teacher",
		`{"rows":[{"kind":"MARKEDVALUE"}]}`:         "rows[].kind must be one of: a, b",
		`{"rows":[{"kind":"a","n":"MARKEDVALUE"}]}`: "rows[].n has the wrong type",
		`{"rows":[{"kind":"a","n":99}]}`:            "rows[].n must be between 1 and 9",
		`{"rows":[{}]}`:                             "rows[] needs kind",
		`{"rows":[{"kind":"a","MARKEDVALUE":1}]}`:   "rows[] has an unknown field",
		`{"rows":["MARKEDVALUE"]}`:                  "rows[] has the wrong type",
	}
	for args, want := range cases {
		a := e.call("probe", args, tools.Confirm{})
		if !strings.Contains(a.Err, want) || strings.Contains(a.Err, "MARKED") {
			t.Errorf("%s: %q, want %q", args, a.Err, want)
		}
	}
}
