// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/tools"
)

func TestSupportedVersionsIsACopy(t *testing.T) {
	t.Parallel()
	v := mcpserver.SupportedVersions()
	if len(v) == 0 || v[0] != mcpserver.Version20260728 {
		t.Fatalf("versions: %v", v)
	}
	v[0] = "1999-01-01"
	if mcpserver.SupportedVersions()[0] != mcpserver.Version20260728 {
		t.Error("a caller changed the served versions")
	}
}

// Read-only tools carry no destructiveHint, and the title lives in the
// tool's title only.
func TestToolAnnotations(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	r := fx.post(v2("tools/list", ""), "tools/list", 1, map[string]any{"_meta": meta(false)})
	list, _ := r.Result["tools"].([]any)
	if len(list) == 0 {
		t.Fatalf("tools/list: %s", r.Raw)
	}
	seenWrite := false
	for _, raw := range list {
		tool, _ := raw.(map[string]any)
		ann, _ := tool["annotations"].(map[string]any)
		name, _ := tool["name"].(string)
		if tool["title"] == nil || tool["title"] == "" {
			t.Errorf("%s: no title", name)
		}
		if _, ok := ann["title"]; ok {
			t.Errorf("%s: title repeated in the annotations", name)
		}
		_, hasDestructive := ann["destructiveHint"]
		if ann["readOnlyHint"] == true && hasDestructive {
			t.Errorf("%s: read-only tool with destructiveHint", name)
		}
		if ann["readOnlyHint"] != true {
			seenWrite = true
			if !hasDestructive {
				t.Errorf("%s: write tool without destructiveHint", name)
			}
		}
	}
	if !seenWrite {
		t.Error("no write tool listed")
	}
}

// An answer whose confirm field is not a boolean is not a yes, and it is
// logged for debugging.
func TestMRTRNonBoolConfirm(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	args := map[string]any{"cmid": 502}
	r := fx.callV2(tools.ToolMarkDone, args, nil)
	state, _ := r.Result["requestState"].(string)
	r = fx.callV2(tools.ToolMarkDone, args, map[string]any{"requestState": state,
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": "yes"}}}})
	if len(fx.f.Writes) != 0 {
		t.Fatalf("a non-boolean confirm wrote: %s", r.Raw)
	}
	if !strings.Contains(fx.logs.String(), "confirmation answer is not a boolean") {
		t.Errorf("not logged: %s", fx.logs.String())
	}
}

func TestInstructionsCarryTheSharedRules(t *testing.T) {
	t.Parallel()
	instructions := mcpserver.DefaultInstructions
	for _, want := range []string{
		"Every tool reads live from Moodle and stores nothing (the download and graph tools write only into the user's data folder); only the write tools change anything in Moodle.",
		`Term: "current" (the default) means courses that have started and not ended, and that started at most 210 days ago unless the teacher set an end date of their own (Moodle's default end date, a year after the start, does not count); use term "all" or termFrom/termTo (YYYY-MM-DD) for older courses or an exact semester. A courseId bypasses the term.`,
		"detail: concise (the default) gives counts and the fields needed to act; full gives every field and list.",
		"call again with it only after the user agreed to that preview",
		"The overview shows the user's role per course; use the teacher tools for courses where the user is a tutor or teacher, not where the role is student; with unknown, try them.",
	} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
}
