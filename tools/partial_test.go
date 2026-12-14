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
}
