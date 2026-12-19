// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A NoToken tool runs without a token; other tools then fail with the
// host's hint. A NoToken tool cannot write.
func TestNoTokenTool(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	reg, err := tools.New(nil, tools.Options{NoTokenHint: "sign in with host_login"}) //nolint:gosec // an instruction, no credential
	if err != nil {
		t.Fatal(err)
	}
	ran := false
	login := &tools.Tool{Name: "host_login", Group: tools.GroupLocal, NoToken: true, InputSchema: map[string]any{"type": "object"},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			ran = true
			return &tools.Result{Value: map[string]any{"status": "waiting"}}, nil
		}}
	if err := reg.Add(login); err != nil {
		t.Fatal(err)
	}
	empty := &tools.StaticSession{SiteURL: e.sess.SiteURL}
	if a, err := reg.Call(t.Context(), empty, e.pol, "host_login", nil, tools.Confirm{}); err != nil || a.Err != "" || !ran {
		t.Errorf("NoToken tool without a token: %v %+v", err, a)
	}
	a, err := reg.Call(t.Context(), empty, e.pol, tools.ToolListFunctions, nil, tools.Confirm{})
	if err != nil || !strings.Contains(a.Err, "no Moodle token") || !strings.Contains(a.Err, "sign in with host_login") {
		t.Errorf("a tool without a token: %v %+v", err, a)
	}
	w := *login
	w.Name, w.Group, w.Annotations = "host_write", tools.GroupWrite, tools.Annotations{Destructive: true}
	if err := reg.Add(&w); err == nil || !strings.Contains(err.Error(), "without a token") {
		t.Errorf("a NoToken write tool: %v", err)
	}
}
