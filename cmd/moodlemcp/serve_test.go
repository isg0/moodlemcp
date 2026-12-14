// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

const callLine = `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"moodle_list_functions","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`

// --rate limits the tool calls of a running server: with 2 per minute the
// third call is refused with the wait time, and Moodle sees no third call.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestRateIsEnforced(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	done := make(chan int)
	go func() {
		done <- run(t.Context(), []string{"--allow-private-site", "--rate", "2"}, envOf(e), inR, outW, io.Discard)
		_ = outW.Close()
	}()
	out := bufio.NewReader(outR)
	var answers []string
	for id := 1; id <= 3; id++ {
		if _, err := io.WriteString(inW, fmt.Sprintf(callLine, id)+"\n"); err != nil {
			t.Fatal(err)
		}
		line, err := out.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		answers = append(answers, line)
	}
	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
	for i, a := range answers[:2] {
		if !strings.Contains(a, "Fake Moodle") || strings.Contains(a, `"isError":true`) {
			t.Errorf("call %d: %s", i+1, a)
		}
	}
	if !strings.Contains(answers[2], `"isError":true`) || !strings.Contains(answers[2], "too many Moodle calls; try again in") {
		t.Errorf("third call: %s", answers[2])
	}
}

// --allow-remote lets --http listen on every address, with a warning on
// stderr; the server answers.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAllowRemoteListensWithAWarning(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	_, port, _ := net.SplitHostPort(freePort(t))
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token,
		"MOODLEMCP_HTTP_TOKEN": "http-bearer-0123456789abcdef-0123456789"}
	ctx, cancel := context.WithCancel(t.Context())
	var errb bytes.Buffer // read only after the server stopped
	done := make(chan int)
	go func() {
		done <- run(ctx, []string{"--allow-private-site", "--allow-remote", "--http", "0.0.0.0:" + port}, envOf(e),
			strings.NewReader(""), io.Discard, &errb)
	}()
	status := 0
	for range 50 {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:"+port+"/mcp", strings.NewReader(listBodyForCmd))
		req.Header.Set("Authorization", "Bearer "+e["MOODLEMCP_HTTP_TOKEN"])
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", "tools/list")
		if res, err := http.DefaultClient.Do(req); err == nil {
			status = res.StatusCode
			_ = res.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d: %s", code, errb.String())
	}
	if status != http.StatusOK {
		t.Errorf("tools/list on a wildcard bind: %d", status)
	}
	if !strings.Contains(errb.String(), "listening beyond this computer") {
		t.Errorf("no warning: %s", errb.String())
	}
}

const listBodyForCmd = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`
