// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A client that closes the connection gets the server's exit soon, also
// while the site the start asks in the background takes the connection
// and never answers: it must not wait out the request's own limit.
func TestStdioExitDoesNotWaitForAHangingSite(t *testing.T) {
	t.Parallel()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// The kernel accepts the connection; nobody ever answers it.
	defer func() { _ = ln.Close() }()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := envOf(map[string]string{"MOODLE_URL": "http://" + ln.Addr().String()})
	args := []string{"--allow-private-site", "--config", cfgPath, "--token-file", tokenFile(t, dir, 0o600)}
	start := time.Now()
	if code := run(t.Context(), args, env, strings.NewReader(""), io.Discard, io.Discard); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if took := time.Since(start); took >= publicConfigTimeout/2 {
		t.Errorf("the exit took %v; the wait for the site should end after %v", took, rememberGrace)
	}
}
