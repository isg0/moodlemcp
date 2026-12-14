// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

// fakeLookup resolves the names of the test.
func fakeLookup(_ context.Context, host string) ([]netip.Addr, error) {
	switch host {
	case "moodle.local":
		return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
	case "evil.example":
		return []netip.Addr{netip.MustParseAddr("10.9.9.9")}, nil
	}
	return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
}

// --allow-private-site lets the configured site be on a private address,
// and nothing else: other private addresses (a cloud metadata service)
// stay refused, and plain http goes only to the site's private address.
func TestAllowPrivateSiteOnlyForTheSite(t *testing.T) {
	t.Parallel()
	addr := netip.MustParseAddr
	for _, c := range []struct {
		site      string
		allowHTTP bool
		allowed   []string
		refused   []string
	}{
		{"https://moodle.local", false, []string{"10.1.2.3", "93.184.216.34"}, []string{"169.254.169.254", "10.9.9.9", "127.0.0.1"}},
		{"http://127.0.0.1:8080", true, []string{"127.0.0.1"}, []string{"10.1.2.3", "93.184.216.34", "169.254.169.254"}},
		{"http://moodle.local", true, []string{"10.1.2.3"}, []string{"93.184.216.34", "10.9.9.9"}},
	} {
		site, _ := url.Parse(c.site)
		o := netOptions(site, true, fakeLookup)
		if o.AllowHTTP != c.allowHTTP {
			t.Errorf("%s: AllowHTTP %v", c.site, o.AllowHTTP)
		}
		// The dialer resolves before it checks: the site's name first.
		for _, h := range []string{site.Hostname(), "evil.example"} {
			if _, err := o.LookupIP(t.Context(), h); err != nil {
				t.Fatal(err)
			}
		}
		for _, a := range c.allowed {
			if !o.AllowAddr(addr(a)) {
				t.Errorf("%s: %s refused", c.site, a)
			}
		}
		for _, a := range c.refused {
			if o.AllowAddr(addr(a)) {
				t.Errorf("%s: %s allowed", c.site, a)
			}
		}
	}
	site, _ := url.Parse("https://moodle.example.org")
	if o := netOptions(site, false, fakeLookup); o.AllowHTTP || o.AllowAddr != nil {
		t.Error("without --allow-private-site the defaults change")
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestPluginHintsOnlyFromThePlugin(t *testing.T) {
	isolate(t)
	const hint = "(plugin:"
	// Not run by the plugin: no hint.
	if _, _, errs := runCmd(t, []string{"check"}, map[string]string{"MOODLE_URL": "ftp://moodle.example.org"}, ""); strings.Contains(errs, hint) {
		t.Errorf("hint outside the plugin: %s", errs)
	}
	plugin := map[string]string{"CLAUDE_PLUGIN_ROOT": "/plugin"}
	// Run by the plugin, but the value came from a flag: no hint.
	if _, _, errs := runCmd(t, []string{"check", "--site", "ftp://moodle.example.org"}, plugin, ""); strings.Contains(errs, hint) {
		t.Errorf("hint for a flag's value: %s", errs)
	}
	plugin["MOODLE_URL"] = "ftp://moodle.example.org"
	if _, _, errs := runCmd(t, []string{"check"}, plugin, ""); !strings.Contains(errs, "(plugin: the Moodle site URL setting)") {
		t.Errorf("no hint for the plugin's value: %s", errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenFileMissingIsNamed(t *testing.T) {
	dir := isolate(t)
	c := &config{TokenFile: dir + "/nope.token"}
	if _, err := c.tokenFromFile(); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("missing token file: %v", err)
	}
}
