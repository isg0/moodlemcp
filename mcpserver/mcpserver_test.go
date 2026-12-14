// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

const bearer = "test-bearer-0123456789abcdef-0123456789"

type fixture struct {
	t    *testing.T
	f    *testmoodle.Fake
	reg  *tools.Registry
	sess *tools.StaticSession
	pol  *tools.StaticPolicy
	logs *bytes.Buffer
	srv  *httptest.Server
}

func newFixture(t *testing.T, write bool) *fixture {
	t.Helper()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{Log: log, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	fx := &fixture{t: t, f: f, reg: reg, logs: logs,
		sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token},
		pol:  &tools.StaticPolicy{Write: write, Log: log}}
	h := mcpserver.HTTPHandler(reg, mcpserver.BearerResolver(bearer, fx.sess, fx.pol), mcpserver.Options{Log: log})
	fx.srv = httptest.NewServer(h)
	t.Cleanup(fx.srv.Close)
	t.Cleanup(func() {
		if strings.Contains(logs.String(), testmoodle.Token) {
			t.Error("the logs hold the Moodle token")
		}
	})
	return fx
}

// meta is the per-request _meta of MCP 2026-07-28.
func meta(elicit bool) map[string]any {
	caps := map[string]any{}
	if elicit {
		caps["elicitation"] = map[string]any{"form": map[string]any{}}
	}
	return map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": caps,
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "test", "version": "1"},
	}
}

type rpcResp struct {
	Status int
	Header http.Header
	Raw    string
	Result map[string]any
	Error  map[string]any
}

// post sends one JSON-RPC request with the given MCP headers.
func (fx *fixture) post(headers map[string]string, method string, id int, params map[string]any) rpcResp {
	fx.t.Helper()
	body := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if id != 0 {
		body["id"] = id
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(fx.t.Context(), http.MethodPost, fx.srv.URL, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+bearer)
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fx.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	out := rpcResp{Status: res.StatusCode, Header: res.Header, Raw: string(b)}
	if strings.Contains(out.Raw, testmoodle.Token) {
		fx.t.Fatalf("HTTP answer holds the token: %s", out.Raw)
	}
	var env struct {
		Result map[string]any `json:"result"`
		Error  map[string]any `json:"error"`
	}
	_ = json.Unmarshal(b, &env)
	out.Result, out.Error = env.Result, env.Error
	return out
}

func v2(method, name string) map[string]string {
	h := map[string]string{"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": method}
	if name != "" {
		h["Mcp-Name"] = name
	}
	return h
}

func (fx *fixture) callV2(name string, args map[string]any, extra map[string]any) rpcResp {
	fx.t.Helper()
	p := map[string]any{"name": name, "arguments": args, "_meta": meta(true)}
	for k, v := range extra {
		p[k] = v
	}
	return fx.post(v2("tools/call", name), "tools/call", 7, p)
}

func toolText(t *testing.T, r rpcResp) string {
	t.Helper()
	c, _ := r.Result["content"].([]any)
	if len(c) == 0 {
		t.Fatalf("no content: %s", r.Raw)
	}
	s, _ := c[0].(map[string]any)["text"].(string)
	return s
}

func TestV2StatelessOverHTTP(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	r := fx.post(v2("server/discover", ""), "server/discover", 1, map[string]any{"_meta": meta(false)})
	if r.Status != 200 || r.Result["resultType"] != "complete" {
		t.Fatalf("discover: %d %s", r.Status, r.Raw)
	}
	vs, _ := r.Result["supportedVersions"].([]any)
	if len(vs) != 4 || vs[0] != "2026-07-28" || vs[3] != "2025-03-26" {
		t.Errorf("versions: %v", vs)
	}
	if r.Result["instructions"] == nil || r.Result["capabilities"] == nil {
		t.Errorf("discover: %s", r.Raw)
	}
	r = fx.post(v2("tools/list", ""), "tools/list", 2, map[string]any{"_meta": meta(false)})
	if r.Result["ttlMs"] == nil || r.Result["cacheScope"] != "private" {
		t.Errorf("list cache hints: %s", r.Raw[:200])
	}
	list, _ := r.Result["tools"].([]any)
	readOnly := fx.reg.Allowed(&tools.StaticPolicy{})
	if len(list) != len(readOnly) {
		t.Errorf("read-only server lists %d of %d tools", len(list), len(readOnly))
	}
	declared := 0
	for _, tl := range readOnly {
		if tl.OutputSchema != nil {
			declared++
		}
	}
	withOutput := 0
	for _, x := range list {
		tl := x.(map[string]any)
		ann := tl["annotations"].(map[string]any)
		if ann["readOnlyHint"] != true {
			t.Errorf("%v is not read-only", tl["name"])
		}
		if os, ok := tl["outputSchema"].(map[string]any); ok && os["type"] == "object" {
			withOutput++
		}
	}
	if withOutput != declared || declared == 0 {
		t.Errorf("%d of %d tools list their output schema", withOutput, declared)
	}
	r = fx.callV2(tools.ToolDue, map[string]any{"days": 30}, nil)
	if sc, _ := r.Result["structuredContent"].(map[string]any); sc == nil || sc["counts"] == nil || r.Result["isError"] == true {
		t.Fatalf("due: %s", r.Raw)
	}
	r = fx.callV2(tools.ToolMyCourses, map[string]any{}, nil)
	if r.Result["resultType"] != "complete" || r.Result["isError"] == true || !strings.Contains(toolText(t, r), "Algorithms") {
		t.Fatalf("call: %s", r.Raw)
	}
	if r.Result["structuredContent"] == nil {
		t.Error("no structured content")
	}
	// A tool error is a tool result, not a protocol error.
	r = fx.callV2(tools.ToolCourseContents, map[string]any{"courseId": 0}, nil)
	if r.Result["isError"] != true {
		t.Errorf("tool error: %s", r.Raw)
	}
	// Write tools do not exist on a read-only server.
	r = fx.callV2(tools.ToolMarkDone, map[string]any{"cmid": 502}, nil)
	if r.Error == nil && r.Result["isError"] != true {
		t.Errorf("write tool on a read-only server: %s", r.Raw)
	}
	if len(fx.f.Writes) != 0 {
		t.Error("written")
	}
}

func TestV2HeaderRules(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	call := map[string]any{"name": tools.ToolListFunctions, "arguments": map[string]any{}, "_meta": meta(false)}
	// Control: matching headers on the same fixture are answered.
	if r := fx.post(v2("tools/call", tools.ToolListFunctions), "tools/call", 1, call); r.Status != http.StatusOK || r.Result == nil {
		t.Fatalf("matching headers: %d %s", r.Status, r.Raw)
	}
	code := func(r rpcResp) float64 { c, _ := r.Error["code"].(float64); return c }
	// Mcp-Name must match the tool name.
	r := fx.post(v2("tools/call", "moodle_other"), "tools/call", 1, call)
	if r.Status != http.StatusBadRequest || code(r) != -32020 {
		t.Errorf("Mcp-Name mismatch: %d %s", r.Status, r.Raw)
	}
	// Mcp-Method must match the method.
	r = fx.post(v2("tools/list", ""), "server/discover", 1, map[string]any{"_meta": meta(false)})
	if r.Status != http.StatusBadRequest || code(r) != -32020 {
		t.Errorf("Mcp-Method mismatch: %d %s", r.Status, r.Raw)
	}
	// An unknown protocol version is refused and the supported ones named.
	h := v2("tools/list", "")
	h["MCP-Protocol-Version"] = "2099-01-01"
	m := meta(false)
	m["io.modelcontextprotocol/protocolVersion"] = "2099-01-01"
	r = fx.post(h, "tools/list", 1, map[string]any{"_meta": m})
	if r.Status != http.StatusBadRequest || code(r) != -32022 || !strings.Contains(r.Raw, `"supported":["2026-07-28"`) {
		t.Errorf("unknown version: %d %s", r.Status, r.Raw)
	}
}

func TestHTTPAuth(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, auth := range []string{"", "Bearer wrong", "Basic " + bearer, bearer} {
		r := fx.post(map[string]string{"Authorization": auth, "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list"}, "tools/list", 1, map[string]any{"_meta": meta(false)})
		if r.Status != http.StatusUnauthorized || r.Header.Get("WWW-Authenticate") == "" {
			t.Errorf("auth %q: %d", auth, r.Status)
		}
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, fx.srv.URL+"?access_token="+bearer, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+bearer)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("token in URL: %d", res.StatusCode)
	}
	// A cross-origin browser request is refused.
	req, _ = http.NewRequestWithContext(t.Context(), http.MethodPost, fx.srv.URL, strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: %d", res.StatusCode)
	}
}

func TestV1HandshakeOverHTTP(t *testing.T) {
	t.Parallel()
	for _, ver := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		t.Run(ver, func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t, true)
			r := fx.post(map[string]string{"MCP-Protocol-Version": ""}, "initialize", 1, map[string]any{
				"protocolVersion": ver, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "old", "version": "1"}})
			if r.Result["protocolVersion"] != ver {
				t.Fatalf("initialize %s: %s", ver, r.Raw)
			}
			if r.Result["serverInfo"].(map[string]any)["name"] != "moodlemcp" {
				t.Errorf("serverInfo: %v", r.Result["serverInfo"])
			}
			h := map[string]string{"MCP-Protocol-Version": ver}
			fx.post(h, "notifications/initialized", 0, map[string]any{})
			r = fx.post(h, "tools/list", 2, map[string]any{})
			if l, _ := r.Result["tools"].([]any); len(l) != len(fx.reg.Allowed(&tools.StaticPolicy{Write: true})) {
				t.Errorf("tools on %s: %d %s", ver, len(l), r.Raw)
			}
			// Writes on an older revision: preview plus confirm token.
			r = fx.post(h, "tools/call", 3, map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502}})
			prev, _ := r.Result["structuredContent"].(map[string]any)
			if prev["status"] != "confirmation_required" || !strings.Contains(toolText(t, r), "Slides week 1") {
				t.Fatalf("preview: %s", r.Raw)
			}
			if r.Result["resultType"] == "input_required" || len(fx.f.Writes) != 0 {
				t.Fatal("MRTR on an older revision, or written")
			}
			token, _ := prev["confirm"].(string)
			r = fx.post(h, "tools/call", 4, map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502, "confirm": token}})
			if r.Result["isError"] == true || len(fx.f.Writes) != 1 {
				t.Fatalf("confirmed: %s", r.Raw)
			}
		})
	}
}

// initialize negotiates down to the newest handshake revision: an older
// unsupported revision and 2026-07-28 (which needs no handshake) both get
// 2025-11-25.
func TestVersionNegotiation(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, asked := range []string{"2024-11-05", "2026-07-28"} {
		r := fx.post(map[string]string{"MCP-Protocol-Version": ""}, "initialize", 1, map[string]any{
			"protocolVersion": asked, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "c", "version": "1"}})
		if r.Error != nil || r.Result["protocolVersion"] != "2025-11-25" {
			t.Errorf("initialize %s: %s", asked, r.Raw)
		}
	}
}

func TestMRTROverHTTP(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	args := map[string]any{"cmid": 502}
	r := fx.callV2(tools.ToolMarkDone, args, nil)
	if r.Result["resultType"] != "input_required" {
		t.Fatalf("first call: %s", r.Raw)
	}
	state, _ := r.Result["requestState"].(string)
	ir, _ := r.Result["inputRequests"].(map[string]any)
	conf, _ := ir["confirm"].(map[string]any)
	if state == "" || conf["method"] != "elicitation/create" || len(fx.f.Writes) != 0 {
		t.Fatalf("input request: %s", r.Raw)
	}
	params, _ := conf["params"].(map[string]any)
	if msg, _ := params["message"].(string); !strings.Contains(msg, "Slides week 1") {
		t.Errorf("message: %v", params["message"])
	}
	// Declined.
	r = fx.callV2(tools.ToolMarkDone, args, map[string]any{"requestState": state,
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "decline"}}})
	if !strings.Contains(toolText(t, r), "declined") || len(fx.f.Writes) != 0 {
		t.Fatalf("decline: %s", r.Raw)
	}
	// Accepted with a fresh state.
	r = fx.callV2(tools.ToolMarkDone, args, nil)
	state, _ = r.Result["requestState"].(string)
	r = fx.callV2(tools.ToolMarkDone, args, map[string]any{"requestState": state,
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true}}}})
	if r.Result["isError"] == true || len(fx.f.Writes) != 1 || !strings.Contains(toolText(t, r), `"sent":true`) {
		t.Fatalf("accept: %s", r.Raw)
	}
	// Replay of the used state.
	r = fx.callV2(tools.ToolMarkDone, args, map[string]any{"requestState": state,
		"inputResponses": map[string]any{"confirm": map[string]any{"action": "accept", "content": map[string]any{"confirm": true}}}})
	if r.Result["isError"] != true || len(fx.f.Writes) != 1 {
		t.Fatalf("replay: %s", r.Raw)
	}
}

func TestV2WithoutElicitationUsesTokens(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	p := map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502}, "_meta": meta(false)}
	r := fx.post(v2("tools/call", tools.ToolMarkDone), "tools/call", 1, p)
	if r.Result["resultType"] == "input_required" || !strings.Contains(toolText(t, r), "confirmation_required") {
		t.Fatalf("no elicitation: %s", r.Raw)
	}
	if n := len(fx.f.Writes); n != 0 {
		t.Errorf("%d writes before the confirmation", n)
	}
}

// stdio runs the server over in-memory pipes and talks line by line.
type stdio struct {
	t   *testing.T
	in  *io.PipeWriter
	out *bufio.Reader
}

func newStdio(t *testing.T, fx *fixture) *stdio {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(t.Context())
	srv := mcpserver.NewServer(fx.reg, fx.sess, fx.pol, mcpserver.Options{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Run(ctx, &mcp.IOTransport{Reader: inR, Writer: outW})
	}()
	t.Cleanup(func() { cancel(); _ = inW.Close(); _ = outR.Close(); <-done })
	return &stdio{t: t, in: inW, out: bufio.NewReader(outR)}
}

func (s *stdio) send(id int, method string, params map[string]any) map[string]any {
	s.t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
	if id != 0 {
		msg["id"] = id
	}
	b, _ := json.Marshal(msg)
	if _, err := s.in.Write(append(b, '\n')); err != nil {
		s.t.Fatal(err)
	}
	if id == 0 {
		return nil
	}
	for {
		line, err := s.out.ReadString('\n')
		if err != nil {
			s.t.Fatal(err)
		}
		if strings.Contains(line, testmoodle.Token) {
			s.t.Fatalf("stdio output holds the token: %s", line)
		}
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["id"] == float64(id) {
			return m
		}
	}
}

func TestStdioV2AndV1(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	s := newStdio(t, fx)
	r := s.send(1, "server/discover", map[string]any{"_meta": meta(true)})
	if res, _ := r["result"].(map[string]any); res["supportedVersions"] == nil {
		t.Fatalf("stdio discover: %v", r)
	}
	r = s.send(2, "tools/call", map[string]any{"name": tools.ToolListFunctions, "arguments": map[string]any{}, "_meta": meta(true)})
	if !strings.Contains(asJSON(r), "Fake Moodle") {
		t.Fatalf("stdio v2 call: %v", r)
	}
	r = s.send(3, "tools/call", map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502}, "_meta": meta(true)})
	if res, _ := r["result"].(map[string]any); res["resultType"] != "input_required" {
		t.Fatalf("stdio MRTR: %v", r)
	}

	s = newStdio(t, fx)
	r = s.send(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "old", "version": "1"}})
	if res, _ := r["result"].(map[string]any); res["protocolVersion"] != "2025-06-18" {
		t.Fatalf("stdio initialize: %v", r)
	}
	s.send(0, "notifications/initialized", map[string]any{})
	r = s.send(2, "tools/call", map[string]any{"name": tools.ToolMyCourses, "arguments": map[string]any{}})
	if !strings.Contains(asJSON(r), "Databases") {
		t.Fatalf("stdio v1 call: %v", r)
	}
	r = s.send(3, "tools/call", map[string]any{"name": tools.ToolMarkDone, "arguments": map[string]any{"cmid": 502}})
	if !strings.Contains(asJSON(r), "confirmation_required") {
		t.Fatalf("stdio v1 write: %v", r)
	}
}

func asJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
