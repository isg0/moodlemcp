// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/tools"
)

// Bearers of the two-caller host.
const (
	bearerA = "caller-a-0123456789abcdef-0123456789"
	bearerB = "caller-b-0123456789abcdef-0123456789"
	bearerC = "caller-c-0123456789abcdef-0123456789"
)

// twoCallers serves A (the fake's user, writes on), B (another user of
// the same site: the same session ID, a token the fake refuses, writes
// on) and C (the fake's user, read-only), told apart by bearer.
func twoCallers(t *testing.T) *fixture {
	t.Helper()
	fx := newFixture(t, false)
	callers := map[string]struct {
		s tools.Session
		p tools.Policy
	}{
		bearerA: {fx.sess, &tools.StaticPolicy{Write: true}},
		bearerB: {&tools.StaticSession{SiteURL: fx.sess.SiteURL, TokenValue: "user-b-token-0123456789abcdef"}, &tools.StaticPolicy{Write: true}}, //nolint:gosec // a fake token the fake Moodle refuses
		bearerC: {fx.sess, &tools.StaticPolicy{}},
	}
	resolve := func(r *http.Request) (tools.Session, tools.Policy, error) {
		c, ok := callers[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
		if !ok {
			return nil, nil, &mcpserver.HTTPError{Status: http.StatusUnauthorized}
		}
		return c.s, c.p, nil
	}
	fx.srv = httptest.NewServer(mcpserver.HTTPHandler(fx.reg, resolve, mcpserver.Options{}))
	t.Cleanup(fx.srv.Close)
	return fx
}

func as(bearer string, h map[string]string) map[string]string {
	h["Authorization"] = "Bearer " + bearer
	return h
}

func toolNames(r rpcResp) []string {
	var out []string
	l, _ := r.Result["tools"].([]any)
	for _, e := range l {
		m, _ := e.(map[string]any)
		name, _ := m["name"].(string)
		out = append(out, name)
	}
	return out
}

func hasTool(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// Each caller gets its own tool list, its own session and its own
// refusals, and one caller's confirmation never confirms for another.
func TestHTTPHandlerKeepsCallersApart(t *testing.T) {
	t.Parallel()
	fx := twoCallers(t)
	list := func(b string) []string {
		return toolNames(fx.post(as(b, v2("tools/list", "")), "tools/list", 1, map[string]any{"_meta": meta(false)}))
	}
	call := func(b, name string, args map[string]any) rpcResp {
		p := map[string]any{"name": name, "arguments": args, "_meta": meta(false)}
		return fx.post(as(b, v2("tools/call", name)), "tools/call", 2, p)
	}
	for i := range 2 { // twice: the second round may come from the server cache
		if a := list(bearerA); !hasTool(a, tools.ToolMarkDone) {
			t.Fatalf("round %d: A lacks the write tools: %v", i, a)
		}
		if c := list(bearerC); hasTool(c, tools.ToolMarkDone) || !hasTool(c, tools.ToolDue) {
			t.Errorf("round %d: C's list %v", i, c)
		}
		// C is refused the write tool A may call.
		if r := call(bearerC, tools.ToolMarkDone, map[string]any{"cmid": 502}); r.Error == nil && r.Result["isError"] != true {
			t.Errorf("round %d: C called a write tool: %s", i, r.Raw)
		}
		// B shares A's session ID but runs with B's own token.
		if r := call(bearerB, tools.ToolMyCourses, map[string]any{}); r.Result["isError"] != true || !strings.Contains(r.Raw, "refused the token") {
			t.Errorf("round %d: B's call did not use B's token: %s", i, r.Raw)
		}
		if r := call(bearerA, tools.ToolMyCourses, map[string]any{}); r.Result["isError"] == true {
			t.Errorf("round %d: A's call failed: %s", i, r.Raw)
		}
	}
	// A's confirm token does not confirm for B.
	pv := call(bearerA, tools.ToolMarkDone, map[string]any{"cmid": 502})
	sc, _ := pv.Result["structuredContent"].(map[string]any)
	tok, _ := sc["confirm"].(string)
	if tok == "" {
		t.Fatalf("no confirm token: %s", pv.Raw)
	}
	if r := call(bearerB, tools.ToolMarkDone, map[string]any{"cmid": 502, "confirm": tok}); !strings.Contains(r.Raw, "belongs to another call") {
		t.Errorf("B used A's confirmation: %s", r.Raw)
	}
	n := 0
	fx.f.Lock(func() { n = len(fx.f.Writes) })
	if n != 0 {
		t.Errorf("%d writes", n)
	}
}
