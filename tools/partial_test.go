// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// partialTool answers what it read so far together with err.
func partialTool(t *testing.T, e *env, name string, group tools.Group, err error) {
	t.Helper()
	ann := tools.Annotations{ReadOnly: true}
	if group == tools.GroupWrite {
		ann = tools.Annotations{Destructive: true}
	}
	if aerr := e.reg.Add(&tools.Tool{Name: name, Group: group, InputSchema: map[string]any{"type": "object"}, Annotations: ann,
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return &tools.Result{Value: map[string]any{"items": []any{"read before the deadline"},
				"errors": []any{"course 12: Moodle refused x"}}, Requests: 3}, err
		}}); aerr != nil {
		t.Fatal(aerr)
	}
}

func TestTimeoutKeepsWhatWasRead(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	partialTool(t, e, "partial", tools.GroupRead, context.DeadlineExceeded)
	a := e.call("partial", `{}`, tools.Confirm{})
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if a.Err != "" || v["incomplete"] != true || len(list(v["items"])) != 1 || len(list(v["errors"])) != 2 ||
		list(v["errors"])[1] != "Moodle did not answer in time; the answer is incomplete" {
		t.Errorf("partial answer: %q %s", a.Err, a.Value)
	}
	ev := e.pol.events[len(e.pol.events)-1]
	if ev.Outcome != tools.OutcomeOK || ev.Requests != 3 {
		t.Errorf("event: %+v", ev)
	}
	// Other errors, and every write, still fail as a whole.
	partialTool(t, e, "broken", tools.GroupRead, errors.New("boom"))
	if a := e.call("broken", `{}`, tools.Confirm{}); a.Err == "" || a.Value != nil {
		t.Errorf("other error: %q %s", a.Err, a.Value)
	}
	// A write that ran out of time never answers a partial value: the
	// handler's value is dropped and the call fails.
	e.pol.Write = true
	if err := e.reg.Add(&tools.Tool{Name: "w", Group: tools.GroupWrite, InputSchema: map[string]any{"type": "object"},
		Annotations: tools.Annotations{Destructive: true},
		Handler: func(_ context.Context, _ tools.Session, _ tools.Policy, r tools.Request) (*tools.Result, error) {
			if !r.Confirmed {
				return &tools.Result{Preview: &tools.Preview{Summary: "write x"}}, nil
			}
			return &tools.Result{Value: map[string]any{"items": []any{"half written"}}, Requests: 1}, context.DeadlineExceeded
		}}); err != nil {
		t.Fatal(err)
	}
	p := e.preview("w", `{}`, tools.Confirm{})
	a = e.call("w", withConfirm(`{}`, p.Token), tools.Confirm{})
	if a.Err == "" || a.Value != nil || a.Pending != nil {
		t.Errorf("write with a timeout: %q %s", a.Err, a.Value)
	}
	if ev := e.pol.events[len(e.pol.events)-1]; ev.Outcome != tools.OutcomeError {
		t.Errorf("write event: %+v", ev)
	}
}
