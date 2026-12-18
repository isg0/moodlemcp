// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/admission"
)

// Output schemas (JSON Schema 2020-12, the MCP default) are generated from
// the Go type each tool answers with, so a schema cannot drift from its
// answer; the tests validate every answer against its schema. A few
// adjustments the Go types cannot carry are made here: a stamp is a
// string, the echoed admission rule is a plain object, stored is always
// false, and fields with a fixed set of values get an enum.

// outTypes are the schemas of types that marshal themselves.
var outTypes = map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[stamp]():          {Type: "string"},
	reflect.TypeFor[admission.Rule](): {Type: "object"},
}

// outSchema is the output schema of T, with enums for the named
// properties wherever they appear.
func outSchema[T any](enums ...map[string][]string) map[string]any {
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: outTypes})
	if err != nil {
		panic(err) // a static type: the tests catch it
	}
	raw, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		panic(err)
	}
	if p, ok := m["properties"].(map[string]any); ok {
		if st, ok := p["stored"].(map[string]any); ok {
			st["const"] = false
		}
	}
	lean(m, true)
	for _, e := range enums {
		withEnums(m, e)
	}
	return m
}

// lean trims what the generated schema says twice: an optional property
// (omitempty) is never null, and a nested object needs no
// additionalProperties (the root keeps it). tools/list carries every
// schema in every session.
func lean(s map[string]any, root bool) {
	if !root && s["additionalProperties"] == false {
		delete(s, "additionalProperties")
	}
	req := map[string]bool{}
	if r, ok := s["required"].([]any); ok {
		for _, n := range r {
			if name, ok := n.(string); ok {
				req[name] = true
			}
		}
	}
	if props, ok := s["properties"].(map[string]any); ok {
		for name, p := range props {
			ps, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if types, ok := ps["type"].([]any); ok && !req[name] && len(types) == 2 && types[0] == "null" {
				ps["type"] = types[1]
			}
			lean(ps, false)
		}
	}
	if items, ok := s["items"].(map[string]any); ok {
		lean(items, false)
	}
}

// withEnums sets the enum of every property named in e, at any depth.
func withEnums(s map[string]any, e map[string][]string) {
	if props, ok := s["properties"].(map[string]any); ok {
		for name, p := range props {
			ps, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if vals, ok := e[name]; ok && ps["type"] == "string" {
				ps["enum"] = vals
			}
			withEnums(ps, e)
		}
	}
	if items, ok := s["items"].(map[string]any); ok {
		withEnums(items, e)
	}
}

var (
	dueEnums = map[string][]string{
		"kind": {"assignment", "quiz", "other"},
		"status": {"not_submitted", "draft", "submitted", "graded", "reopened", "closed", "teaching", "unknown",
			"not_attempted", "in_progress", "attempted", "open"},
	}
	admissionEnums = map[string][]string{
		"state":      {"reached", "reachable", "missed", "unknown", "no_rule"},
		"ruleSource": {"input", "host", "none"},
		"result":     {"pass", "fail", "open", "bonus", "hidden", "unknown", "not_handed_in"},
	}
)
