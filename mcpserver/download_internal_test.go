// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Only a local file:// root is a folder.
func TestRootPath(t *testing.T) {
	t.Parallel()
	for uri, want := range map[string]string{
		"file:///home/me/project":          filepath.FromSlash("/home/me/project"),
		"file://localhost/home/me/project": filepath.FromSlash("/home/me/project"),
		"file://server/share":              "",
		"https://example.org/x":            "",
		"file://":                          "",
		"%zz":                              "",
	} {
		got, ok := rootPath(uri)
		if got != want || ok != (want != "") {
			t.Errorf("%s: %q %v", uri, got, ok)
		}
	}
}

// withToken adds confirm to the arguments; numbers keep their form.
func TestWithToken(t *testing.T) {
	t.Parallel()
	got, err := withToken(json.RawMessage(`{"courseId":12345678901234567}`), "mc_x")
	if err != nil || string(got) != `{"confirm":"mc_x","courseId":12345678901234567}` {
		t.Errorf("%s %v", got, err)
	}
	if got, err = withToken(nil, "mc_x"); err != nil || string(got) != `{"confirm":"mc_x"}` {
		t.Errorf("no arguments: %s %v", got, err)
	}
	if _, err = withToken(json.RawMessage(`[1]`), "mc_x"); err == nil {
		t.Error("arguments that are not an object")
	}
	// No session: nothing to ask, no roots.
	if res, asked := elicitFolder(t.Context(), &mcp.CallToolRequest{}, nil, nil); res != nil || asked {
		t.Error("asked without a session")
	}
	if roots(&mcp.CallToolRequest{}) != nil {
		t.Error("roots without a session")
	}
}
