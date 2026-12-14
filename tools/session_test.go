// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A handler gets the registry's per-call session; Unwrap hands back the
// host's own, so a host tool can reach its extensions.
func TestHandlerSessionUnwrapsToTheHostSession(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var got tools.Session
	err := e.reg.Add(&tools.Tool{Name: "unwrap", InputSchema: map[string]any{"type": "object"},
		Handler: func(_ context.Context, s tools.Session, _ tools.Policy, _ tools.Request) (*tools.Result, error) {
			if u, ok := s.(interface{ Unwrap() tools.Session }); ok {
				got = u.Unwrap()
			}
			return &tools.Result{Value: map[string]any{}}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	e.call("unwrap", `{}`, tools.Confirm{})
	if got != tools.Session(e.sess) {
		t.Errorf("unwrapped %v, want the host session", got)
	}
}
