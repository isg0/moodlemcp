// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A client that closes the connection at once does not keep the start
// from saving its site: the exit waits for a site that answers a moment
// later.
func TestStdioExitWaitsForTheSitesAnswer(t *testing.T) {
	t.Parallel()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond) // far less than rememberGrace
		_, _ = io.WriteString(w, `[{"error":false,"data":{"wwwroot":"`+srv.URL+`"}}]`)
	}))
	defer srv.Close()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := envOf(map[string]string{"MOODLE_URL": srv.URL})
	args := []string{"--allow-private-site", "--config", cfgPath, "--token-file", tokenFile(t, dir, 0o600)}
	if code := run(t.Context(), args, env, strings.NewReader(""), io.Discard, io.Discard); code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "config.last-site")); err != nil || !strings.Contains(string(raw), srv.URL) { //nolint:gosec // test: a path in the test's own temp dir
		t.Errorf("the last site: %q %v, want the site %s", raw, err, srv.URL)
	}
}
