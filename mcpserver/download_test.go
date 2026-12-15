// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

// dlClient is a client of a stdio-like server that may approve folders.
type dlClient struct {
	cs    *mcp.ClientSession
	asked atomic.Int32
	// last is the last elicitation message.
	last atomic.Value
}

// dlConnect serves a registry with folder approval to a client on
// protocol version (empty: the newest). answer is the client's
// elicitation answer ("" : the client offers no elicitation); roots are
// its root folders.
func dlConnect(t *testing.T, version, answer string, roots ...string) *dlClient {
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
	c := &dlClient{}
	opts := &mcp.ClientOptions{}
	if answer != "" {
		opts.ElicitationHandler = func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			c.asked.Add(1)
			c.last.Store(req.Params.Message)
			if answer == "fail" {
				return nil, errors.New("the client cannot show it")
			}
			if answer == "accept" {
				return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, nil
			}
			return &mcp.ElicitResult{Action: answer}, nil
		}
	}
	if len(roots) > 0 {
		opts.Capabilities = &mcp.ClientCapabilities{RootsV2: &mcp.RootCapabilities{}} //nolint:staticcheck // roots before 2026-07-28 (SEP-2577)
	}
	cl := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opts)
	for _, r := range roots {
		cl.AddRoots(&mcp.Root{ //nolint:staticcheck // roots before 2026-07-28 (SEP-2577)
			URI: (&url.URL{Scheme: "file", Path: filepath.ToSlash(r)}).String()})
	}
	c.cs, err = cl.Connect(t.Context(), ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.cs.Close() })
	return c
}

func (c *dlClient) download(t *testing.T, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	args["courseId"] = testmoodle.CourseAlgo
	args["sections"] = []string{"0"}
	res, err := c.cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tools.ToolDownload, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func resultText(r *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range r.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// realDir is a new empty folder by its real path.
func realDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// saved tells whether the notes file was saved below dir.
func saved(t *testing.T, dir string) bool {
	t.Helper()
	found := false
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error {
		found = found || filepath.Base(p) == "notes.md"
		return nil
	})
	return found
}

// A client with elicitation on a session of the initialize handshake:
// the server asks with the exact folder; accepted, it saves; a second
// call into the folder does not ask again; another folder asks again.
func TestDownloadApprovalByElicitation(t *testing.T) {
	t.Parallel()
	c := dlConnect(t, mcpserver.Version20251125, "accept")
	dir := realDir(t)
	res := c.download(t, map[string]any{"to": dir})
	if res.IsError || !saved(t, dir) || c.asked.Load() != 1 {
		t.Fatalf("accepted: %s (asked %d)", resultText(res), c.asked.Load())
	}
	if msg, _ := c.last.Load().(string); !strings.Contains(msg, dir) || !strings.Contains(msg, "files") {
		t.Errorf("the question must name the folder and the files: %q", msg)
	}
	if res = c.download(t, map[string]any{"to": dir, "into": "again"}); res.IsError || c.asked.Load() != 1 {
		t.Errorf("a second call asked again: %s", resultText(res))
	}
	other := realDir(t)
	if c.download(t, map[string]any{"to": other}); c.asked.Load() != 2 || !saved(t, other) {
		t.Errorf("another folder was not asked for (%d)", c.asked.Load())
	}
}

// Declined or canceled: nothing is saved, and the answer says what to
// do.
func TestDownloadApprovalDeclinedOrCanceled(t *testing.T) {
	t.Parallel()
	for _, answer := range []string{"decline", "cancel"} {
		c := dlConnect(t, mcpserver.Version20251125, answer)
		dir := realDir(t)
		res := c.download(t, map[string]any{"to": dir})
		if !strings.Contains(resultText(res), tools.FolderNotApproved) || saved(t, dir) || c.asked.Load() != 1 {
			t.Errorf("%s: %s", answer, resultText(res))
		}
	}
}

// A client without elicitation gets the preview with a confirm token;
// the call with the token saves.
func TestDownloadApprovalByToken(t *testing.T) {
	t.Parallel()
	c := dlConnect(t, mcpserver.Version20251125, "")
	dir := realDir(t)
	res := c.download(t, map[string]any{"to": dir})
	var v struct {
		Status  string `json:"status"`
		Confirm string `json:"confirm"`
	}
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &v); err != nil || v.Status != "confirmation_required" || v.Confirm == "" || saved(t, dir) {
		t.Fatalf("first call: %s", resultText(res))
	}
	if txt := resultText(res); !strings.Contains(txt, dir) || !strings.Contains(txt, "Nothing was saved") {
		t.Errorf("the preview text: %s", txt)
	}
	if res = c.download(t, map[string]any{"to": dir, "confirm": v.Confirm}); res.IsError || !saved(t, dir) {
		t.Errorf("with the token: %s", resultText(res))
	}
}

// Without to and without a data folder the client's first root is
// proposed, and asked for.
func TestDownloadApprovalProposesTheRoot(t *testing.T) {
	t.Parallel()
	dir := realDir(t)
	c := dlConnect(t, mcpserver.Version20251125, "accept", dir)
	res := c.download(t, map[string]any{})
	if msg, _ := c.last.Load().(string); res.IsError || !strings.Contains(msg, dir) || !saved(t, dir) {
		t.Errorf("root: %s / %q", resultText(res), msg)
	}
}

// Protocol 2026-07-28: the question is an input request (MRTR).
func TestDownloadApprovalThroughInputRequests(t *testing.T) {
	t.Parallel()
	c := dlConnect(t, "", "accept")
	dir := realDir(t)
	res := c.download(t, map[string]any{"to": dir})
	if res.IsError || !saved(t, dir) || c.asked.Load() != 1 {
		t.Errorf("MRTR: %s (asked %d)", resultText(res), c.asked.Load())
	}
}

// Over HTTP the registry has no folder approval and no data folder: the
// tool is not offered.
func TestDownloadNotOfferedOverHTTP(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, true)
	r := fx.post(v2("tools/list", ""), "tools/list", 1, map[string]any{"_meta": meta(true)})
	if !strings.Contains(r.Raw, tools.ToolOverview) || strings.Contains(r.Raw, tools.ToolDownload) {
		t.Errorf("tools/list over HTTP: %.300s", r.Raw)
	}
}

// A client that declared elicitation but fails to ask gets the preview
// with a confirm token.
func TestDownloadApprovalFallsBackToTheToken(t *testing.T) {
	t.Parallel()
	c := dlConnect(t, mcpserver.Version20251125, "fail")
	dir := realDir(t)
	res := c.download(t, map[string]any{"to": dir})
	if txt := resultText(res); !strings.Contains(txt, "confirmation_required") || saved(t, dir) || c.asked.Load() != 1 {
		t.Errorf("fallback: %s", txt)
	}
}
