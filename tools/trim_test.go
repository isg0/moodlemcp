// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// trimOut is a test tool's answer whose schema declares truncated.
var trimOut = map[string]any{
	"type": "object", "additionalProperties": false,
	"properties": map[string]any{
		"alpha":     map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"beta":      map[string]any{"type": "array", "items": map[string]any{"type": "object"}},
		"errors":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"omitted":   map[string]any{"type": "integer"},
		"truncated": map[string]any{"type": "boolean"},
		"stored":    map[string]any{"const": false},
	},
}

// trimValue is a fresh big answer: two top-level lists of equal size (one
// with a nested list), a long errors list and an omitted count.
func trimValue() map[string]any {
	row := func(i int) any {
		return map[string]any{"i": i, "text": strings.Repeat("y", 40), "tags": []any{strings.Repeat("t", 30), "u"}}
	}
	var alpha, beta, errs []any
	for i := range 60 {
		alpha, beta = append(alpha, row(i)), append(beta, row(i))
		errs = append(errs, "course "+strings.Repeat("e", 10))
	}
	return map[string]any{"alpha": alpha, "beta": beta, "errors": errs, "omitted": 3, "stored": false}
}

func trimRegistry(t *testing.T, limit int) *tools.Registry {
	t.Helper()
	reg, err := tools.New(clientFor(), tools.Options{MaxOutputBytes: limit, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	err = reg.Add(&tools.Tool{Name: "trim", Group: tools.GroupRead, InputSchema: map[string]any{"type": "object"},
		OutputSchema: trimOut, Annotations: tools.Annotations{ReadOnly: true},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return &tools.Result{Value: trimValue()}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// Trimming touches only top-level lists, never errors, in a fixed order,
// counts what it dropped in omitted, and the result still fits the
// tool's output schema.
func TestTrimmingIsDeterministicAndFitsTheSchema(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.reg = trimRegistry(t, 6000)
	first := e.call("trim", `{}`, tools.Confirm{})
	if first.Err != "" || len(first.Value) > 6000 {
		t.Fatalf("trim: %q, %d bytes", first.Err, len(first.Value))
	}
	for range 5 {
		if again := e.call("trim", `{}`, tools.Confirm{}); string(again.Value) != string(first.Value) {
			t.Fatalf("trimming is not deterministic:\n%s\n%s", first.Value, again.Value)
		}
	}
	var v map[string]any
	if err := json.Unmarshal(first.Value, &v); err != nil {
		t.Fatal(err)
	}
	alpha, beta := list(v["alpha"]), list(v["beta"])
	if v["truncated"] != true || len(list(v["errors"])) != 60 {
		t.Errorf("truncated %v, errors %d", v["truncated"], len(list(v["errors"])))
	}
	if dropped := 120 - len(alpha) - len(beta); v["omitted"] != float64(3+dropped) {
		t.Errorf("omitted %v, dropped %d", v["omitted"], dropped)
	}
	for _, l := range [][]any{alpha, beta} {
		for i, r := range l {
			if obj(r)["i"] != float64(i) || len(list(obj(r)["tags"])) != 2 {
				t.Fatalf("entry %d changed or a nested list trimmed: %v", i, r)
			}
		}
	}
	raw, _ := json.Marshal(trimOut)
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	var inst any
	_ = json.Unmarshal(first.Value, &inst)
	if err := rs.Validate(inst); err != nil {
		t.Errorf("the trimmed answer does not fit the output schema: %v", err)
	}

	// An answer whose only big list is errors is not trimmed there.
	e.reg = trimRegistry(t, 1000)
	if a := e.call("trim", `{}`, tools.Confirm{}); !strings.Contains(a.Err, "too large") {
		t.Errorf("errors list trimmed: %q %s", a.Err, a.Value)
	}
}

// The default answer cap is a deliberate choice (about 20 000 tokens of
// the model's context, under Claude Code's own limit for one tool answer):
// a change to it must change this test too, on purpose.
func TestDefaultOutputCapFitsClaudeCode(t *testing.T) {
	t.Parallel()
	if tools.DefaultMaxOutputBytes != 80_000 {
		t.Errorf("default output cap %d", tools.DefaultMaxOutputBytes)
	}
}
