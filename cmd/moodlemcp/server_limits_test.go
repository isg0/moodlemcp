// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// Every limit of the server and its clients is set: a limit of zero means
// none in net/http, and netguard's own default for a client.
func TestServerAndClientLimits(t *testing.T) {
	t.Parallel()
	srv := newHTTPServer("127.0.0.1:1", http.NotFoundHandler())
	api, file := apiLimits(netguard.Options{}), fileLimits(netguard.Options{}, 0)
	for name, c := range map[string]struct{ got, want time.Duration }{
		"ReadHeaderTimeout": {srv.ReadHeaderTimeout, 10 * time.Second},
		"ReadTimeout":       {srv.ReadTimeout, 30 * time.Second},
		"WriteTimeout":      {srv.WriteTimeout, time.Minute},
		"IdleTimeout":       {srv.IdleTimeout, 2 * time.Minute},
		"web service":       {api.Timeout, 20 * time.Second},
		"download":          {file.Timeout, tools.DefaultDownloadTimeout},
		"longer download":   {fileLimits(netguard.Options{}, time.Hour).Timeout, time.Hour},
	} {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
	if api.MaxBytes != 10<<20 {
		t.Errorf("a web service answer may have %d bytes", api.MaxBytes)
	}
	// The tools refuse a file over their limit with its size; the client
	// must not cut it off before.
	if file.MaxBytes <= tools.DefaultDownloadFileBytes {
		t.Errorf("a file may have %d bytes, the tools allow %d", file.MaxBytes, tools.DefaultDownloadFileBytes)
	}
}

// A server told to stop lets a running request finish and answers it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeHTTPFinishesARunningRequest(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	target, err := url.Parse(f.URL())
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var hold atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hold.CompareAndSwap(true, false) {
			close(entered)
			<-release
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(site.Close)
	e := map[string]string{"MOODLE_URL": site.URL, "MOODLE_TOKEN": testmoodle.Token, "MOODLEMCP_HTTP_TOKEN": "http-bearer-0123456789abcdef-0123456789"}
	srv := startHTTP(t, e, func(port string) []string {
		return []string{"--allow-private-site", "--http", "127.0.0.1:" + port}
	})
	hold.Store(true)
	type reply struct {
		status int
		body   string
		err    error
	}
	got := make(chan reply, 1)
	go func() {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"moodle_my_courses","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:"+srv.port+"/mcp", strings.NewReader(body))
		for k, v := range map[string]string{"Authorization": "Bearer " + e["MOODLEMCP_HTTP_TOKEN"], "Content-Type": "application/json",
			"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "moodle_my_courses"} {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			got <- reply{err: err}
			return
		}
		b, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		got <- reply{res.StatusCode, string(b), err}
	}()
	select {
	case <-entered:
	case r := <-got:
		close(release)
		t.Fatalf("answered without asking Moodle: %+v", r)
	}
	srv.cancel()
	select {
	case code := <-srv.done:
		srv.done <- code // for stop
		t.Errorf("the server ended (exit %d) while a request ran", code)
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if r := <-got; r.err != nil || r.status != http.StatusOK || !strings.Contains(r.body, "Algorithms and Data Structures") {
		t.Errorf("the running request: %+v", r)
	}
	if code := srv.stop(); code != 0 {
		t.Errorf("exit %d", code)
	}
}
