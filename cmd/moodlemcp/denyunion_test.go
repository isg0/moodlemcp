// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A deny list never replaces another: the config file's, the
// environment's and the flag's denied tools all stay denied, so a plugin
// setting or a flag cannot bring back a tool the config file denies.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDenyListsAddUp(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "c.json")
	if err := os.WriteFile(path, []byte(`{"site":"https://moodle.example.org","denyTools":["moodle_call_readonly"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_TOKEN": "token-12345678", "MOODLEMCP_DENY_TOOLS": "moodle_overview"}
	got := offered(t, []string{"--config", path, "--deny-tools", "moodle_due"}, e)
	for _, denied := range []string{tools.ToolCallReadOnly, tools.ToolOverview, tools.ToolDue} {
		if slices.Contains(got, denied) {
			t.Errorf("%s is denied by one of the lists but offered: %v", denied, got)
		}
	}
	if !slices.Contains(got, tools.ToolMyCourses) {
		t.Errorf("a tool no list denies is gone: %v", got)
	}
	// A wrong name is reported with the setting it came from.
	e["MOODLEMCP_DENY_TOOLS"] = "moodle_nope"
	c, err := loadConfig(t.Context(), []string{"--config", path, "--deny-tools", "moodle_due"}, envOf(e), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newApp(t.Context(), c, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "MOODLEMCP_DENY_TOOLS") {
		t.Errorf("wrong env deny name: %v", err)
	}
}
