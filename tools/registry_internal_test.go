// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDeepCopy(t *testing.T) {
	t.Parallel()
	in := map[string]any{"l": []any{map[string]any{"x": 1}, "s"}, "e": []string{"a"}, "n": nil}
	out, _ := deepCopy(in).(map[string]any)
	out["l"].([]any)[0].(map[string]any)["x"] = 2
	out["e"].([]string)[0] = "b"
	if in["l"].([]any)[0].(map[string]any)["x"] != 1 || in["e"].([]string)[0] != "a" {
		t.Errorf("not a deep copy: %v", in)
	}
	var none map[string]any
	if m, _ := deepCopy(none).(map[string]any); m != nil {
		t.Error("a nil schema became a map")
	}
}

func TestPreviewCourse(t *testing.T) {
	t.Parallel()
	for v, want := range map[any]int64{int64(7): 7, 8: 8, json.Number("9"): 9, 10.0: 10, "11": 0} {
		if got := previewCourse(Preview{Details: map[string]any{"courseId": v}}); got != want {
			t.Errorf("%T %v: %d", v, v, got)
		}
	}
	if previewCourse(Preview{}) != 0 {
		t.Error("no details")
	}
}

// rulePhrase stays fixed for paths and keywords it does not know.
func TestRulePhraseUnknownParts(t *testing.T) {
	t.Parallel()
	prop := map[string]any{"type": "array", "items": map[string]any{"type": "object",
		"properties": map[string]any{"k": map[string]any{"type": "string"}}}}
	for msg, want := range map[string]string{
		"validating root: validating /anyOf/0: type: x":                        "a has the wrong type",
		"validating root: validating /items/properties/zz: type: x":            "a[] has the wrong type",
		"validating root: validating /items/properties: type: x":               "a[] has the wrong type",
		"validating root: validating /items/items: type: x":                    "a[] has the wrong type",
		"validating root: something else":                                      "a is not valid",
		"no path: exclusiveMaximum: x":                                         "a is out of range",
		"validating root: validating /items/properties/k: maximum: x":          "a[].k is out of range",
		"validating root: validating /items/properties/k: required: missing x": "a[].k has missing fields",
	} {
		if got := rulePhrase("a", prop, errors.New(msg)); got != want {
			t.Errorf("%s: %q, want %q", msg, got, want)
		}
	}
}
