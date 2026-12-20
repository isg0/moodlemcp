// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// capsClient connects a client on revision 2025-11-25 that declares
// exactly elicit as its elicitation capability and counts the questions
// it gets (it declines each one).
func capsClient(t *testing.T, elicit *mcp.ElicitationCapabilities) (*mcp.ClientSession, *atomic.Int32) {
	t.Helper()
	f := testmoodle.New(t)
	f.SeedNotes()
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{FolderApproval: true, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	srv := mcpserver.NewServer(reg, &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, &tools.StaticPolicy{}, mcpserver.Options{})
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	var asked atomic.Int32
	opts := &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{Elicitation: elicit},
		ElicitationHandler: func(context.Context, *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			asked.Add(1)
			return &mcp.ElicitResult{Action: "decline"}, nil
		},
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opts).Connect(t.Context(), ct,
		&mcp.ClientSessionOptions{ProtocolVersion: mcpserver.Version20251125})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, &asked
}

// The folder approval asks every client that can show a form: one that
// declares form and url, and one that declares an empty elicitation
// object (form, before url existed). A client that declares url only
// cannot show the form and gets the token preview instead of a question
// it cannot answer.
func TestFolderApprovalAsksOnlyFormClients(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		elicit *mcp.ElicitationCapabilities
		asks   bool
	}{
		{"form and url", &mcp.ElicitationCapabilities{Form: &mcp.FormElicitationCapabilities{}, URL: &mcp.URLElicitationCapabilities{}}, true},
		{"empty object", &mcp.ElicitationCapabilities{}, true},
		{"url only", &mcp.ElicitationCapabilities{URL: &mcp.URLElicitationCapabilities{}}, false},
	} {
		cs, asked := capsClient(t, c.elicit)
		_, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tools.ToolDownload, Arguments: map[string]any{
			"courseId": testmoodle.CourseAlgo, "sections": []string{"0"}, "to": realDir(t)}})
		if err != nil {
			t.Fatal(err)
		}
		if got := asked.Load() > 0; got != c.asks {
			t.Errorf("%s: asked %v, want %v", c.name, got, c.asks)
		}
	}
}
