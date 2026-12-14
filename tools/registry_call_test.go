// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// probe is a host tool that counts its calls and answers value.
func probe(t *testing.T, e *env, schema map[string]any, value any) *int {
	t.Helper()
	calls := new(int)
	err := e.reg.Add(&tools.Tool{Name: "probe", Group: tools.GroupRead, InputSchema: schema,
		Annotations: tools.Annotations{ReadOnly: true},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			*calls++
			return &tools.Result{Value: value}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	return calls
}

func TestArgumentsCheckedAgainstTheSchema(t *testing.T) {
	e := newEnv(t)
	calls := probe(t, e, map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"n"},
		"properties": map[string]any{
			"n":    map[string]any{"type": "integer", "minimum": 1, "maximum": 5},
			"pos":  map[string]any{"type": "integer", "minimum": 1},
			"s":    map[string]any{"type": "string", "maxLength": 3},
			"p":    map[string]any{"type": "string", "pattern": "^[a-z]+$"},
			"e":    map[string]any{"type": "string", "enum": []string{"all", "open"}},
			"list": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"a", "b"}}},
		},
	}, map[string]any{"ok": true})
	cases := map[string]string{
		`{"n":7}`:                          "n must be between 1 and 5",
		`{"n":1,"pos":0}`:                  "pos must be a positive number",
		`{"n":"SECRETVALUE"}`:              "n has the wrong type",
		`{"n":1,"s":"SECRETVALUE"}`:        "s is too long",
		`{"n":1,"p":"SECRET VALUE"}`:       "p has the wrong form",
		`{"n":1,"e":"SECRETVALUE"}`:        "e must be one of: all, open",
		`{"n":1,"list":["SECRETVALUE"]}`:   "list has a value that is not allowed",
		`{}`:                               "n is required",
		`{"n":1,"extra":1}`:                "unknown argument extra",
		`{"n":1,"SECRET VALUE":1}`:         "an unknown argument",
		`[1]`:                              "must be a JSON object",
		`{"n":1} {"n":2}`:                  "trailing data",
		`{"n":1`:                           "must be a JSON object",
		`{"n":1,"s":"<b>SECRETVALUE</b>"}`: "s is too long",
	}
	for args, want := range cases {
		a := e.call("probe", args, tools.Confirm{})
		if !strings.Contains(a.Err, want) {
			t.Errorf("%s: %q, want %q", args, a.Err, want)
		}
		if strings.Contains(a.Err, "SECRET") {
			t.Errorf("%s: the error quotes the value: %q", args, a.Err)
		}
	}
	if *calls != 0 {
		t.Errorf("the handler ran %d times on invalid arguments", *calls)
	}
	for _, args := range []string{`{"n":3}`, `{"n":3,"e":"open","list":["a"]}`, ` {"n":5} `} {
		if a := e.call("probe", args, tools.Confirm{}); a.Err != "" {
			t.Errorf("%s: %q", args, a.Err)
		}
	}
	// A broken schema is refused when the tool is added.
	if err := e.reg.Add(&tools.Tool{Name: "broken", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": 7}}},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return nil, nil
		}}); err == nil {
		t.Error("a broken schema was accepted")
	}
}

func TestBuiltinArgumentsCheckedAgainstTheirSchemas(t *testing.T) {
	e := newEnv(t)
	before := e.f.Requests
	e.fails(tools.ToolMyCourses, `{"includeHidden":"yes"}`, "includeHidden has the wrong type")
	e.fails(tools.ToolListFunctions, `{"filter":"`+strings.Repeat("x", 101)+`"}`, "filter is too long")
	if e.f.Requests != before {
		t.Error("invalid arguments reached Moodle")
	}
}

func TestOversizeAnswerIsTrimmed(t *testing.T) {
	e := newEnv(t)
	reg, err := tools.New(clientFor(), tools.Options{MaxOutputBytes: 2000, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	big := make([]any, 100)
	for i := range big {
		big[i] = map[string]any{"i": i, "text": strings.Repeat("y", 50)}
	}
	probe(t, e, map[string]any{"type": "object"}, map[string]any{
		"items": big, "small": []any{1, 2, 3}, "note": "<b>bold</b> & more", "stored": false,
	})
	a := e.call("probe", `{}`, tools.Confirm{})
	if a.Err != "" || len(a.Value) > 2000 {
		t.Fatalf("trim: %q, %d bytes", a.Err, len(a.Value))
	}
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	items := list(v["items"])
	if v["truncated"] != true || len(items) == 0 || len(items) >= 100 || obj(items[0])["i"] != float64(0) || len(list(v["small"])) != 3 {
		t.Errorf("trimmed answer: %s", a.Value)
	}
	if !strings.Contains(string(a.Value), "<b>bold</b> & more") {
		t.Errorf("HTML escaped: %s", a.Value)
	}
	// What has no list to trim still fails.
	e = newEnv(t)
	e.reg = reg
	reg2, _ := tools.New(clientFor(), tools.Options{MaxOutputBytes: 100})
	e.reg = reg2
	probe(t, e, map[string]any{"type": "object"}, map[string]any{"text": strings.Repeat("z", 500), "list": []any{1}})
	if a := e.call("probe", `{}`, tools.Confirm{}); !strings.Contains(a.Err, "too large") {
		t.Errorf("no list to trim: %q %s", a.Err, a.Value)
	}
}

func TestAnswersAreNotHTMLEscaped(t *testing.T) {
	e := newEnv(t)
	probe(t, e, map[string]any{"type": "object"}, map[string]any{"note": "a < b && c > d"})
	if a := e.call("probe", `{}`, tools.Confirm{}); !strings.Contains(string(a.Value), "a < b && c > d") {
		t.Errorf("escaped: %s", a.Value)
	}
}
