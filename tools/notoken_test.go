// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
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

// keyringSession is a session whose token store fails, with an error
// text that must stay out of answers and logs.
type keyringSession struct{ *tools.StaticSession }

func (keyringSession) Token(context.Context) (string, error) {
	return "", errors.New("keyring locked: secret-store-detail-must-not-leak")
}

// A session that cannot give its token fails the call with the fixed
// no-token text, before any request: the store's own error text (which
// may name paths or key material) reaches neither the answer nor the
// debug log, which names only its type.
func TestFailingTokenStoreFailsWithoutDetail(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var buf bytes.Buffer
	reg, err := tools.New(clientFor(), tools.Options{Log: slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	before := e.f.Count(moodle.SiteInfoFunction)
	a, err := reg.Call(t.Context(), keyringSession{e.sess}, e.pol, tools.ToolListFunctions, nil, tools.Confirm{})
	if err != nil || !strings.Contains(a.Err, "no Moodle token") {
		t.Fatalf("failing token store: %v %+v", err, a)
	}
	if strings.Contains(a.Err+buf.String(), "secret-store-detail-must-not-leak") {
		t.Errorf("the store's error text leaked: %q / %s", a.Err, buf.String())
	}
	if !strings.Contains(buf.String(), "the session gave no token") {
		t.Errorf("no debug line: %s", buf.String())
	}
	if e.f.Count(moodle.SiteInfoFunction) != before {
		t.Error("a request went out without a token")
	}
}
