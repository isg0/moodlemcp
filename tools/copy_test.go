// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A host that changes a tool it got from one registry changes nothing in
// that registry or in another one.
func TestHandedOutToolsAreCopies(t *testing.T) {
	t.Parallel()
	a, b := newEnv(t).reg, newEnv(t).reg
	snapshot := func(r *tools.Registry) string {
		var out []any
		for _, tl := range r.Tools() {
			out = append(out, tl.Name, tl.Description, tl.InputSchema, tl.OutputSchema, tl.Functions)
		}
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	beforeA, beforeB := snapshot(a), snapshot(b)
	mutate := func(tl *tools.Tool) {
		tl.Description = "changed"
		if len(tl.Functions) > 0 {
			tl.Functions[0] = "changed"
		}
		for _, s := range []map[string]any{tl.InputSchema, tl.OutputSchema} {
			if s == nil {
				continue
			}
			s["changed"] = true
			if props, ok := s["properties"].(map[string]any); ok {
				for name, p := range props {
					if pm, ok := p.(map[string]any); ok {
						pm["description"] = "changed"
						if e, ok := pm["enum"].([]string); ok && len(e) > 0 {
							e[0] = "changed"
						}
					}
					props[name+"_x"] = true
				}
			}
		}
	}
	for _, tl := range a.Tools() {
		mutate(tl)
	}
	for _, tl := range a.Allowed(&tools.StaticPolicy{Write: true}) {
		mutate(tl)
	}
	if tl, ok := a.Lookup(tools.ToolOverview); ok {
		mutate(tl)
	}
	if snapshot(a) != beforeA {
		t.Error("changing handed-out tools changed their registry")
	}
	if snapshot(b) != beforeB {
		t.Error("changing one registry's tools changed another registry")
	}
}
