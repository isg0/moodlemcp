// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The batch function is denied to callers, but the server itself uses
// it: the reason says so instead of "area tool is never reached".
func TestBatchFunctionReasonNamesBatching(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	v := e.ok(tools.ToolDescribe, `{"function":"`+moodle.BatchFunction+`"}`)
	if why := fmt.Sprint(v["reason"]); !strings.Contains(why, "batching") || strings.Contains(why, "never reached") {
		t.Errorf("describe: %q", why)
	}
	v = e.ok(tools.ToolListFunctions, `{"filter":"call_external_functions","access":"denied"}`)
	fns := list(v["functions"])
	if len(fns) != 1 {
		t.Fatalf("list: %v", v["functions"])
	}
	if why := fmt.Sprint(fns[0].(map[string]any)["reason"]); !strings.Contains(why, "batching") {
		t.Errorf("list: %q", why)
	}
	e.fails(tools.ToolCallReadOnly, `{"function":"`+moodle.BatchFunction+`"}`, "batching")
}
