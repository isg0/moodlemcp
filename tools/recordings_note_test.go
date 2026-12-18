// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// No rooms at all: a note says so.
func TestRecordingsNoneNote(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Override["mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses"] = map[string]any{"bigbluebuttonbns": []any{}, "warnings": []any{}}
	v := e.ok(tools.ToolRecordings, `{}`)
	if rooms, _ := v["rooms"].([]any); len(rooms) != 0 || !strings.HasPrefix(fmt.Sprint(v["note"]), "no BigBlueButton rooms in the ") {
		t.Errorf("answer %v", v)
	}
}
