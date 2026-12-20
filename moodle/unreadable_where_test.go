// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// An answer of the wrong type names where it broke: the field when there
// is one, "the answer" when the whole answer has the wrong type. An agent
// or a bug report can then point at the field that changed, and no value
// from the answer is repeated.
func TestUnreadableAnswerNamesWhereItBroke(t *testing.T) {
	t.Parallel()
	var item struct {
		ID int64 `json:"id"`
	}
	err := moodle.Decode(moodle.Res{Function: "core_f", Raw: json.RawMessage(`{"id":"secret-value"}`)}, &item)
	if err == nil || !strings.Contains(err.Error(), "(id: string instead of int64)") || strings.Contains(err.Error(), "secret-value") {
		t.Errorf("a field of the wrong type: %v", err)
	}
	var n int64
	err = moodle.Decode(moodle.Res{Function: "core_f", Raw: json.RawMessage(`"secret-value"`)}, &n)
	if err == nil || !strings.Contains(err.Error(), "(the answer: string instead of int64)") {
		t.Errorf("an answer of the wrong type: %v", err)
	}
}
