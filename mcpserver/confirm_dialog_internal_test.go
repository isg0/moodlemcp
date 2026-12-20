// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/tools"
)

// The confirmation form names what the user approves: a folder approval
// says it saves into the folder, a write says it sends to Moodle.
// Swapped titles would have the user approve something else than what
// happens.
func TestConfirmSchemaNamesWhatIsApproved(t *testing.T) {
	t.Parallel()
	title := func(g tools.Group) string {
		props, _ := confirmSchema(g)["properties"].(map[string]any)
		field, _ := props[confirmID].(map[string]any)
		s, _ := field["title"].(string)
		return s
	}
	if got := title(tools.GroupLocal); got != "Save into this folder" {
		t.Errorf("folder approval titled %q", got)
	}
	for _, g := range []tools.Group{tools.GroupWrite, tools.GroupTeach} {
		if got := title(g); got != "Send this to Moodle" {
			t.Errorf("%s titled %q", g, got)
		}
	}
}

// Revision 2026-07-28 itself is no legacy revision: from it on the
// server must not send requests to the client (it asks through the
// result instead). Older revisions keep their session.
func TestLegacySessionEndsAt20260728(t *testing.T) {
	t.Parallel()
	req := func(version string) *mcp.CallToolRequest {
		return &mcp.CallToolRequest{Session: &mcp.ServerSession{}, Params: &mcp.CallToolParamsRaw{Name: "x", Meta: mcp.Meta{
			mcp.MetaKeyProtocolVersion: version}}}
	}
	if legacySession(req(Version20260728)) != nil {
		t.Errorf("revision %s counts as legacy", Version20260728)
	}
	if legacySession(req("2025-11-25")) == nil {
		t.Error("revision 2025-11-25 lost its session")
	}
}

// An attachment is WebP as soon as its 12-byte header says so: the
// shortest WebP header still gets the image type, not
// application/octet-stream.
func TestSniffWebPHeaderOfTwelveBytes(t *testing.T) {
	t.Parallel()
	if got := sniffMIME([]byte("RIFF\x00\x00\x00\x00WEBP")); got != "image/webp" {
		t.Errorf("a 12-byte WebP header: %s", got)
	}
	if got := sniffMIME([]byte("RIFF\x00\x00\x00\x00WEB")); got != "application/octet-stream" {
		t.Errorf("an 11-byte header: %s", got)
	}
}
