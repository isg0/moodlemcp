// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The registry's own safety nets: the last redaction of every answer and
// preview, and the binding of a confirmation to its tool. The tools here
// are test-only tools whose code does nothing itself, so only the registry
// can pass these tests.

// fileToken is the per-file token of a tokenpluginfile.php link.
const fileToken = "filetok-0a1b2c3d4e5f6a7b"

// leakyText holds the token in every form a handler could let through.
var leakyText = []string{
	testmoodle.Token,
	"wstoken=" + testmoodle.Token,
	"see https://moodle.example/webservice/pluginfile.php/12/mod_page/content/a.pdf?token=" + testmoodle.Token + " for details",
	"https://moodle.example/tokenpluginfile.php/" + fileToken + "/12/mod_resource/content/0/a.pdf",
}

func leaks(s string) bool {
	return strings.Contains(s, testmoodle.Token) || strings.Contains(s, fileToken)
}

func TestRegistryRedactsEveryAnswer(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := e.reg.Add(&tools.Tool{Name: "leaky", Group: tools.GroupRead, InputSchema: map[string]any{"type": "object"},
		Annotations: tools.Annotations{ReadOnly: true},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return &tools.Result{Value: map[string]any{"texts": leakyText,
				"nested": map[string]any{"url": leakyText[2], "file": leakyText[3]}}}, nil
		}}); err != nil {
		t.Fatal(err)
	}
	a, err := e.reg.Call(t.Context(), e.sess, e.pol, "leaky", json.RawMessage(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %q", err, a.Err)
	}
	if leaks(string(a.Value)) {
		t.Fatalf("the answer kept a token: %s", a.Value)
	}
	var v struct {
		Texts []string `json:"texts"`
	}
	if err := json.Unmarshal(a.Value, &v); err != nil || len(v.Texts) != len(leakyText) {
		t.Fatalf("%v %s", err, a.Value)
	}
	// The text around a token stays readable.
	if !strings.Contains(v.Texts[2], "for details") || !strings.Contains(v.Texts[3], "a.pdf") {
		t.Errorf("redaction took too much: %q", v.Texts)
	}
}

func TestRegistryRedactsWritePreviews(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	if err := e.reg.Add(&tools.Tool{Name: "leaky_write", Group: tools.GroupWrite, InputSchema: map[string]any{"type": "object"},
		Annotations: tools.Annotations{Destructive: true},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return &tools.Result{Preview: &tools.Preview{
				Summary: "post " + leakyText[1] + " and " + leakyText[2],
				Warning: "token " + testmoodle.Token + " and " + leakyText[3],
				Details: map[string]any{"text": leakyText[0], "link": leakyText[3]},
			}}, nil
		}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []tools.Confirm{{}, {Mode: tools.ModeMRTR}} {
		a, err := e.reg.Call(t.Context(), e.sess, e.pol, "leaky_write", json.RawMessage(`{}`), c)
		if err != nil || a.Err != "" || a.Pending == nil {
			t.Fatalf("%v %q", err, a.Err)
		}
		pv := a.Pending.Preview
		all, _ := json.Marshal(pv)
		if leaks(string(all)) {
			t.Fatalf("mode %v: the preview kept a token: %s", c.Mode, all)
		}
		if !strings.HasPrefix(pv.Summary, "post ") || !strings.HasPrefix(pv.Warning, "token ") || len(pv.Details) != 2 {
			t.Errorf("mode %v: redaction took too much: %+v", c.Mode, pv)
		}
	}
}

// twinWrites registers two write tools that take the same arguments and
// show the same preview; it returns the count of confirmed writes per tool.
func twinWrites(t *testing.T, e *env) map[string]*atomic.Int32 {
	t.Helper()
	sent := map[string]*atomic.Int32{"twin_a": {}, "twin_b": {}}
	for name, n := range sent {
		if err := e.reg.Add(&tools.Tool{Name: name, Group: tools.GroupWrite, InputSchema: map[string]any{"type": "object"},
			Annotations: tools.Annotations{Destructive: true},
			Handler: func(_ context.Context, _ tools.Session, _ tools.Policy, r tools.Request) (*tools.Result, error) {
				pv := &tools.Preview{Summary: "delete item 7", Details: map[string]any{"item": 7}}
				if !r.Confirmed {
					return &tools.Result{Preview: pv}, nil
				}
				if !r.Matches(pv) {
					t.Errorf("%s: confirmed with another preview", name)
				}
				n.Add(1)
				return &tools.Result{Value: map[string]any{"sent": true}}, nil
			}}); err != nil {
			t.Fatal(err)
		}
	}
	return sent
}

// A confirmation is bound to its tool: the same arguments and the same
// preview on another tool are refused.
func TestConfirmationIsBoundToItsTool(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	sent := twinWrites(t, e)
	args := `{"item":7}`

	p := e.preview("twin_a", args, tools.Confirm{})
	a := e.call("twin_b", withConfirm(args, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "another call") || a.Value != nil {
		t.Errorf("token on another tool: %q %s", a.Err, a.Value)
	}
	// The token was seen: it is used up for its own tool too.
	if a := e.call("twin_a", withConfirm(args, p.Token), tools.Confirm{}); a.Err == "" {
		t.Error("a token offered to another tool still works")
	}

	p = e.preview("twin_a", args, tools.Confirm{Mode: tools.ModeMRTR})
	a = e.call("twin_b", args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
	if !strings.Contains(a.Err, "another call") || a.Value != nil {
		t.Errorf("state on another tool: %q %s", a.Err, a.Value)
	}
	if sent["twin_a"].Load() != 0 || sent["twin_b"].Load() != 0 {
		t.Fatalf("written: a %d, b %d", sent["twin_a"].Load(), sent["twin_b"].Load())
	}

	// Control: on its own tool the confirmation works.
	p = e.preview("twin_a", args, tools.Confirm{})
	if a := e.call("twin_a", withConfirm(args, p.Token), tools.Confirm{}); a.Err != "" || sent["twin_a"].Load() != 1 {
		t.Errorf("own tool: %q, %d writes", a.Err, sent["twin_a"].Load())
	}
}
