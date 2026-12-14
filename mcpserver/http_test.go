// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/tools"
)

const listBody = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`

// send posts tools/list with the bearer to h, with the given Host header.
func send(t *testing.T, h http.Handler, host, auth string) (int, http.Header, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/mcp", strings.NewReader(listBody))
	if host != "" {
		req.Host = host
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

// A DNS rebinding page reaches a loopback server under its own host
// name: only the allowed Host headers get in, and the refusal does not
// echo the host. (The SDK refuses a foreign host on a loopback address
// too, but quotes it; AllowedHosts also covers other addresses.)
func TestHostHeaderCheck(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	h := mcpserver.HTTPHandler(fx.reg, mcpserver.BearerResolver(bearer, fx.sess, fx.pol),
		mcpserver.Options{AllowedHosts: []string{"127.0.0.1", "localhost", "::1"}})
	for _, host := range []string{"evil.example:8765", "evil.example", "127.0.0.1.evil.example", "[::2]:80"} {
		if code, _, body := send(t, h, host, "Bearer "+bearer); code != http.StatusForbidden || strings.Contains(body, "evil") {
			t.Errorf("host %s: %d %s", host, code, body)
		}
	}
	for _, host := range []string{"", "localhost:8765", "LOCALHOST", "[::1]:8765", "127.0.0.1"} {
		if code, _, body := send(t, h, host, "Bearer "+bearer); code != http.StatusOK {
			t.Errorf("host %q: %d %s", host, code, body)
		}
	}
}

// A resolver chooses the status of a refusal with HTTPError; any other
// error is a 401. The error text never reaches the client.
func TestResolverErrorStatus(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, tc := range []struct {
		err  error
		want int
	}{
		{&mcpserver.HTTPError{Status: http.StatusForbidden}, http.StatusForbidden},
		{&mcpserver.HTTPError{Status: http.StatusTooManyRequests}, http.StatusTooManyRequests},
		{&mcpserver.HTTPError{Status: http.StatusOK}, http.StatusUnauthorized},
		{errors.New("secret detail"), http.StatusUnauthorized},
	} {
		h := mcpserver.HTTPHandler(fx.reg, func(*http.Request) (tools.Session, tools.Policy, error) {
			return nil, nil, tc.err
		}, mcpserver.Options{})
		code, hdr, body := send(t, h, "", "Bearer x")
		if code != tc.want || strings.Contains(body, "secret") {
			t.Errorf("%v: %d %s", tc.err, code, body)
		}
		if (code == http.StatusUnauthorized) != (hdr.Get("WWW-Authenticate") != "") {
			t.Errorf("%v: WWW-Authenticate %q", tc.err, hdr.Get("WWW-Authenticate"))
		}
	}
}

// A bearer token shorter than MinBearerLength refuses every request.
func TestBearerMinimumLength(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	short := strings.Repeat("s", mcpserver.MinBearerLength-1)
	h := mcpserver.HTTPHandler(fx.reg, mcpserver.BearerResolver(short, fx.sess, fx.pol), mcpserver.Options{})
	if code, _, _ := send(t, h, "", "Bearer "+short); code != http.StatusUnauthorized {
		t.Errorf("short bearer accepted: %d", code)
	}
	if len(bearer) < mcpserver.MinBearerLength {
		t.Fatalf("the test bearer is too short")
	}
}
