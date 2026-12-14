// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// core_course_get_contents returns an external_multiple_structure, which
// Moodle's clean_returnvalue always sends as a JSON list (4.5 and 5.3):
// an object keyed by position is no answer of Moodle's, and decoding
// refuses it as the answer check does.
func TestDecodeSectionsTakesOnlyAList(t *testing.T) {
	t.Parallel()
	keyed := `{"1":{"id":2,"name":"B","section":1},"0":{"id":1,"name":"A","section":0}}`
	if secs, err := moodle.DecodeSections(moodle.Res{Function: moodle.FnContents, Raw: json.RawMessage(keyed)}); err == nil {
		t.Errorf("keyed sections accepted: %v", secs)
	}
	secs, err := moodle.DecodeSections(moodle.Res{Function: moodle.FnContents, Raw: json.RawMessage(`[{"id":1,"name":"A"}]`)})
	if err != nil || len(secs) != 1 || secs[0].Name != "A" {
		t.Errorf("list: %v %v", secs, err)
	}
}
