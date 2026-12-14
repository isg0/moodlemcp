// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/tools"
)

// idempotentHint means something only for a tool that changes data: read
// tools do not claim it (the SDK always sends the field, so it is false).
func TestIdempotentHintOnlyOnWriteTools(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	r := fx.post(v2("tools/list", ""), "tools/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := r.Result["tools"].([]any)
	for _, raw := range list {
		tool, _ := raw.(map[string]any)
		ann, _ := tool["annotations"].(map[string]any)
		if ann["idempotentHint"] == true && ann["readOnlyHint"] == true {
			t.Errorf("%v: read-only tool with idempotentHint", tool["name"])
		}
	}
}

// The token preview's expiry is a minute stamp.
func TestTokenPreviewExpiresIsAMinuteStamp(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	p := map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502}, "_meta": meta(false)}
	r := fx.post(v2("tools/call", tools.ToolMarkDone), "tools/call", 1, p)
	sc, _ := r.Result["structuredContent"].(map[string]any)
	exp, _ := sc["expires"].(string)
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(Z|[+-]\d{2}:\d{2})$`).MatchString(exp) {
		t.Errorf("expires %q is not a minute stamp", exp)
	}
	if !strings.Contains(toolText(t, r), exp) {
		t.Errorf("the text tail lacks the same expiry %q", exp)
	}
}

// The confirmation form says what will be sent.
func TestElicitationNamesWhatIsSent(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	r := fx.callV2(tools.ToolMarkDone, map[string]any{"cmid": 502}, nil)
	if !strings.Contains(r.Raw, "This will be sent:") || strings.Contains(r.Raw, "Exactly this will be sent") {
		t.Errorf("elicitation text: %s", r.Raw)
	}
}

func TestInstructionsTeacherToolsByRole(t *testing.T) {
	t.Parallel()
	const sentence = "use the teacher tools for courses where the user is a tutor or teacher, not where the role is student; with unknown, try them."
	if instructions := mcpserver.DefaultInstructions; !strings.Contains(instructions, sentence) {
		t.Errorf("instructions lack %q", sentence)
	}
}
