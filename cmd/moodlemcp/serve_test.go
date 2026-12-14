// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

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
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token,
		"MOODLEMCP_HTTP_TOKEN": "http-bearer-0123456789abcdef-0123456789"}
	srv := startHTTP(t, e, func(port string) []string {
		return []string{"--allow-private-site", "--allow-remote", "--http", "0.0.0.0:" + port}
	})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://127.0.0.1:"+srv.port+"/mcp", strings.NewReader(listBodyForCmd))
	req.Header.Set("Authorization", "Bearer "+e["MOODLEMCP_HTTP_TOKEN"])
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/list")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("tools/list on a wildcard bind: %v", err)
	}
	_ = res.Body.Close()
	if code := srv.stop(); code != 0 {
		t.Errorf("exit %d: %s", code, srv.log.String())
	}
	if res.StatusCode != http.StatusOK {
		t.Errorf("tools/list on a wildcard bind: %d", res.StatusCode)
	}
	if !strings.Contains(srv.log.String(), "listening beyond this computer") {
		t.Errorf("no warning: %s", srv.log.String())
	}
}

const listBodyForCmd = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`
