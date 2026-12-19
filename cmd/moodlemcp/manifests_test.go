// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every client's manifest has the Claude plugin's version (the launcher
// downloads the release of that version) and starts the launcher that is
// there.
func TestManifestsAgree(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	read := func(name string, v any) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // the repository's own files
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	type manifest struct {
		Name, Version string
		MCPServers    map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	var claude struct{ Name, Version string }
	var agent, gemini, agentMCP manifest
	read(".claude-plugin/plugin.json", &claude)
	read("plugin.json", &agent)
	read("gemini-extension.json", &gemini)
	read("mcp.json", &agentMCP)
	for name, m := range map[string]manifest{"plugin.json": agent, "gemini-extension.json": gemini} {
		if m.Name != claude.Name || m.Version != claude.Version {
			t.Errorf("%s: %s %s, want %s %s", name, m.Name, m.Version, claude.Name, claude.Version)
		}
	}
	for name, m := range map[string]manifest{"mcp.json": agentMCP, "gemini-extension.json": gemini} {
		s, ok := m.MCPServers["moodle"]
		if !ok || s.Command != "sh" || len(s.Args) != 1 {
			t.Errorf("%s: server %+v", name, s)
			continue
		}
		launcher := strings.NewReplacer("${PLUGIN_ROOT}/", "", "${extensionPath}${/}", "", "${/}", "/").Replace(s.Args[0])
		if _, err := os.Stat(filepath.Join(root, launcher)); err != nil {
			t.Errorf("%s: the launcher %s: %v", name, launcher, err)
		}
	}
}
