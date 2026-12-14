// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"net/url"
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// Callers that are not fixed get a cached server per session and tool
// set: the same pair reuses it, another policy's tool set gets its own,
// and the cache stays bounded.
func TestServerCacheForChangingCallers(t *testing.T) {
	t.Parallel()
	reg, err := tools.New(nil, tools.Options{})
	if err != nil {
		t.Fatal(err)
	}
	site, _ := url.Parse("https://moodle.example.org")
	c := newServerCache(false)
	o := Options{}
	o.defaults()
	sess := func(id string) tools.Session {
		return &tools.StaticSession{SiteURL: &url.URL{Scheme: "https", Host: id + "." + site.Host}}
	}
	read, write := &tools.StaticPolicy{}, &tools.StaticPolicy{Write: true}
	a1 := c.get(t.Context(), reg, sess("a"), read, o)
	if a2 := c.get(t.Context(), reg, sess("a"), &tools.StaticPolicy{}, o); a2 != a1 {
		t.Error("the same session and tool set built a new server")
	}
	if w := c.get(t.Context(), reg, sess("a"), write, o); w == a1 {
		t.Error("another tool set got the read-only server")
	}
	if b := c.get(t.Context(), reg, sess("b"), read, o); b == a1 {
		t.Error("another session got A's server")
	}
	for i := range 2 * maxServers {
		c.get(t.Context(), reg, sess("s"+strconv.Itoa(i)), read, o)
	}
	if n := c.size(); n > maxServers {
		t.Errorf("%d cached servers, cap %d", n, maxServers)
	}
}
