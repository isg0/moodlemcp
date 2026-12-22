// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// The audit log names a course only for a call that acts on one: a read
// (course 0) has no course field.
func TestStaticPolicyLogsNoCourseZero(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	pol := &tools.StaticPolicy{Log: slog.New(slog.NewJSONHandler(&buf, nil))}
	pol.AfterCall(t.Context(), tools.Event{Tool: tools.ToolDue, Group: tools.GroupRead, Outcome: tools.OutcomeOK})
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("log line %q: %v", buf.String(), err)
	}
	if _, ok := line["course"]; ok || line["tool"] != tools.ToolDue {
		t.Errorf("log line: %v", line)
	}
}
