// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/mcpserver"
)

// The server reports its version to the client: the one it was built
// with, or "dev" for a build without one. Clients show it and bug
// reports quote it, so an empty or lost version misleads both.
func TestServerReportsItsVersion(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for _, c := range []struct{ set, want string }{{"", "dev"}, {"1.2.3", "1.2.3"}} {
		srv := mcpserver.NewServer(fx.reg, fx.sess, fx.pol, mcpserver.Options{Version: c.set})
		st, ct := mcp.NewInMemoryTransports()
		ss, err := srv.Connect(t.Context(), st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ss.Close() })
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		if got := cs.InitializeResult().ServerInfo.Version; got != c.want {
			t.Errorf("version %q reported as %q, want %q", c.set, got, c.want)
		}
	}
}
