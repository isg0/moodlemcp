// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// ctxPolicy is a recPolicy that keeps the context error each AfterCall
// saw.
type ctxPolicy struct {
	recPolicy
	mu      sync.Mutex
	ctxErrs []error
}

func (p *ctxPolicy) AfterCall(ctx context.Context, e tools.Event) {
	p.mu.Lock()
	p.ctxErrs = append(p.ctxErrs, ctx.Err())
	p.mu.Unlock()
	p.recPolicy.AfterCall(ctx, e)
}

func lastEvent(t *testing.T, p *recPolicy) tools.Event {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.events) == 0 {
		t.Fatal("no event")
	}
	return p.events[len(p.events)-1]
}

func hostTool(name string, group tools.Group, h tools.Handler) *tools.Tool {
	ann := tools.Annotations{ReadOnly: true}
	if group == tools.GroupWrite {
		ann = tools.Annotations{Destructive: true}
	}
	return &tools.Tool{Name: name, Group: group, InputSchema: map[string]any{"type": "object"}, Annotations: ann, Handler: h}
}

// A panicking handler answers the fixed internal error, and the audit
// event is still written.
func TestPanickingToolAnswersInternalError(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if err := e.reg.Add(hostTool("boom", tools.GroupRead, func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
		panic("boom with " + testmoodle.Token)
	})); err != nil {
		t.Fatal(err)
	}
	a := e.call("boom", `{}`, tools.Confirm{})
	if a.Err != "internal error" {
		t.Errorf("error %q", a.Err)
	}
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeError || ev.Tool != "boom" {
		t.Errorf("event %+v", ev)
	}
}

// AfterCall gets a context that is not canceled when the call ran out of
// time: an audit log writing to a database still can.
func TestAfterCallContextOutlivesTheTimeout(t *testing.T) {
	t.Parallel()
	e := shortEnv(t, 30*time.Millisecond)
	pol := &ctxPolicy{}
	if err := e.reg.Add(hostTool("slow", tools.GroupRead, func(ctx context.Context, _ tools.Session, _ tools.Policy, _ tools.Request) (*tools.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reg.Call(t.Context(), e.sess, pol, "slow", json.RawMessage(`{}`), tools.Confirm{}); err != nil {
		t.Fatal(err)
	}
	pol.mu.Lock()
	defer pol.mu.Unlock()
	if len(pol.ctxErrs) != 1 || pol.ctxErrs[0] != nil {
		t.Errorf("AfterCall context errors %v, want one nil", pol.ctxErrs)
	}
}

// A call of a tool the policy refuses, or of no tool at all, is audited
// as refused, without the name the caller sent for an unknown one.
func TestRefusedCallsAreAudited(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, tools.ToolMarkDone, json.RawMessage(`{"cmid":502}`), tools.Confirm{}); err == nil {
		t.Fatal("a write tool ran without the write policy")
	}
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeRefused || ev.Tool != tools.ToolMarkDone || ev.Group != tools.GroupWrite {
		t.Errorf("refused event %+v", ev)
	}
	if _, err := e.reg.Call(t.Context(), e.sess, e.pol, "no_such_tool_MARK", nil, tools.Confirm{}); err == nil {
		t.Fatal("an unknown tool ran")
	}
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeRefused || ev.Tool != "" {
		t.Errorf("unknown tool event %+v", ev)
	}
}

// mutatingPolicy changes the tool it is shown.
type mutatingPolicy struct{ recPolicy }

func (p *mutatingPolicy) ToolAllowed(t *tools.Tool) bool {
	t.Description, t.Functions = "changed", nil
	t.InputSchema["properties"] = nil
	return true
}

func (p *mutatingPolicy) BeforeCall(_ context.Context, t *tools.Tool) error {
	t.Name = "changed"
	return nil
}

// The policy sees a copy: changing it changes nothing in the registry.
func TestPolicyGetsACopyOfTheTool(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	before, _ := e.reg.Lookup(tools.ToolDue)
	if a, err := e.reg.Call(t.Context(), e.sess, &mutatingPolicy{}, tools.ToolDue, json.RawMessage(`{}`), tools.Confirm{}); err != nil || a.Err != "" {
		t.Fatalf("%v %+v", err, a)
	}
	after, _ := e.reg.Lookup(tools.ToolDue)
	if after.Description != before.Description || len(after.Functions) == 0 || after.InputSchema["properties"] == nil {
		t.Error("the policy changed the registry's tool")
	}
	if _, ok := e.reg.Lookup(tools.ToolDue); !ok {
		t.Error("the tool lost its name")
	}
}

// A host write tool: Moodle accepted the write unless refuse.
func refusingWrite(refuse bool) *tools.Tool {
	pv := &tools.Preview{Summary: "Do it", Details: map[string]any{"courseId": 12}}
	return hostTool("host_write", tools.GroupWrite, func(_ context.Context, _ tools.Session, _ tools.Policy, r tools.Request) (*tools.Result, error) {
		if !r.Confirmed {
			return &tools.Result{Preview: pv}, nil
		}
		if !r.Matches(pv) {
			return nil, context.Canceled
		}
		accepted := !refuse
		return &tools.Result{Value: map[string]any{"sent": true, "accepted": accepted}, Preview: pv, Accepted: &accepted}, nil
	})
}

// A confirmed write that Moodle answered but refused (accepted false) is
// audited as refused, not written.
func TestRefusedWriteIsAuditedAsRefused(t *testing.T) {
	t.Parallel()
	for _, refuse := range []bool{true, false} {
		e := writeEnv(t)
		if err := e.reg.Add(refusingWrite(refuse)); err != nil {
			t.Fatal(err)
		}
		p := e.preview("host_write", `{}`, tools.Confirm{})
		if a := e.call("host_write", withConfirm(`{}`, p.Token), tools.Confirm{}); a.Err != "" {
			t.Fatal(a.Err)
		}
		want := tools.OutcomeWritten
		if refuse {
			want = tools.OutcomeRefused
		}
		if ev := lastEvent(t, e.pol); ev.Outcome != want {
			t.Errorf("refuse %v: outcome %s, want %s", refuse, ev.Outcome, want)
		}
	}
}

// A declined MRTR confirmation's event carries the preview hash.
func TestDeclineEventCarriesThePreviewHash(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"cmid":502}`
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR})
	pending := lastEvent(t, e.pol)
	e.call(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: false})
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeDecline || ev.Preview == "" || ev.Preview != pending.Preview {
		t.Errorf("decline event %+v, pending preview %q", ev, pending.Preview)
	}
}

// Tools may be added while calls run.
func TestAddWhileCalling(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 20 {
			_ = e.reg.Add(hostTool("added_"+strings.Repeat("x", i+1), tools.GroupRead,
				func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
					return &tools.Result{Value: map[string]any{}}, nil
				}))
		}
	})
	for range 20 {
		_, _ = e.reg.Call(t.Context(), e.sess, e.pol, "added_x", json.RawMessage(`{}`), tools.Confirm{})
		_ = e.reg.Allowed(e.pol)
	}
	wg.Wait()
}
