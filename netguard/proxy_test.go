// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package netguard

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
)

// The client never goes through a proxy from the environment: a proxy
// would see the token and could answer for any address. Not parallel:
// it sets the proxy variables, and net/http reads them once per process.
func TestNoEnvironmentProxy(t *testing.T) {
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied.Add(1)
		_, _ = io.WriteString(w, "from the proxy")
	}))
	defer proxy.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "from the site")
	}))
	defer site.Close()
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(k, proxy.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	c := testClient(func(string) []netip.Addr { return []netip.Addr{loop} }, Options{})
	res, err := get(t, c, "http://moodle.test:"+port(site)+"/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil || string(body) != "from the site" || proxied.Load() != 0 {
		t.Fatalf("body %q, %v, %d requests through the proxy", body, err, proxied.Load())
	}
}
