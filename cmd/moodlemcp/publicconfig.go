// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/netguard"
)

// Before a login moodlemcp asks the site for its public configuration,
// as the Moodle app does: tool_mobile_get_public_config through
// lib/ajax/service-nologin.php (no token, no cookie; 4.5.17 and 5.3.2
// declare it ajax and loginrequired false). It names the wwwroot Moodle
// signs the browser link with, the way the site wants the app to sign in
// (typeoflogin: 1 in the app, 2 and 3 in a browser) and whether the site
// lets the app in at all. A site that does not answer it (an old site, a
// proxy in front of it) is logged in to as before.

// publicConfig is the part of tool_mobile_get_public_config login reads.
type publicConfig struct {
	WWWRoot                string `json:"wwwroot"`
	HTTPSWWWRoot           string `json:"httpswwwroot"`
	TypeOfLogin            int    `json:"typeoflogin"`
	EnableWebServices      int    `json:"enablewebservices"`
	EnableMobileWebService int    `json:"enablemobilewebservice"`
}

// The ways tool_mobile lets the app sign in (tool_mobile\api).
const (
	loginViaBrowser         = 2
	loginViaEmbeddedBrowser = 3
)

// browserOnly tells a site that signs the app in through a browser only.
func (p publicConfig) browserOnly() bool {
	return p.TypeOfLogin == loginViaBrowser || p.TypeOfLogin == loginViaEmbeddedBrowser
}

// root is the wwwroot Moodle signs the browser link with, nil when the
// answer has none that parses.
func (p publicConfig) root() *url.URL {
	for _, r := range []string{p.HTTPSWWWRoot, p.WWWRoot} {
		if u, err := url.Parse(strings.TrimRight(r, "/")); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
			return u
		}
	}
	return nil
}

// Fixed errors of the public configuration.
var (
	errNoApp = errors.New("this Moodle site does not let the Moodle app in (its administrators turned web services or the " +
		"mobile service off), so moodlemcp cannot log in; ask them, or use a token from your Moodle profile: moodlemcp token set")
	// errNoConfig: the site gave no public configuration; login goes on
	// as before.
	errNoConfig = errors.New("no public configuration")
)

// browserHint: the site wants the app to sign in through a browser; a
// password still works for an account of the site's own.
const browserHint = "This Moodle site signs the app in through the browser (single sign-on): \"moodlemcp login --browser\" " +
	"is the way for most accounts; a password works only for an account of the site's own."

// publicConfigTimeout bounds the request; maxPublicConfig caps its answer.
const (
	publicConfigTimeout = 15 * time.Second
	maxPublicConfig     = 256 << 10
)

// fetchPublicConfig asks site for its public configuration. errNoApp
// when the site turned the app off, errNoConfig for any other failure.
func fetchPublicConfig(ctx context.Context, cfg *config, site *url.URL) (publicConfig, error) {
	var pc publicConfig
	nopts := netOptions(site, cfg.AllowPrivateSite, nil)
	nopts.Timeout, nopts.MaxBytes, nopts.MaxRedirects = publicConfigTimeout, maxPublicConfig, 0
	client := netguard.New(nopts)
	ctx, cancel := context.WithTimeout(netguard.WithoutRedirects(ctx), publicConfigTimeout)
	defer cancel()
	body := []byte(`[{"index":0,"methodname":"tool_mobile_get_public_config","args":{}}]`)
	target := site.JoinPath("lib", "ajax", "service-nologin.php").String() + "?info=tool_mobile_get_public_config"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body)) //nolint:gosec // the configured site, dialed through netguard
	if err != nil {
		return pc, errNoConfig
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return pc, errNoConfig
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPublicConfig+1))
	if err != nil || len(raw) > maxPublicConfig || resp.StatusCode != http.StatusOK {
		return pc, errNoConfig
	}
	// lib/ajax/service.php answers [{"error": false, "data": {...}}].
	var out []struct {
		Error bool            `json:"error"`
		Data  json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out) != 1 || out[0].Error || json.Unmarshal(out[0].Data, &pc) != nil {
		return pc, errNoConfig
	}
	if pc.WWWRoot == "" && pc.HTTPSWWWRoot == "" {
		return pc, errNoConfig
	}
	if pc.EnableWebServices == 0 || pc.EnableMobileWebService == 0 {
		return pc, errNoApp
	}
	return pc, nil
}

// isMoodle tells whether site answers like a Moodle: its public
// configuration came back, also from a site that turned the app off, and
// names a root on the host that was asked. Any server can answer the
// request's shape, so the host check keeps a stand-in that names another
// site from passing.
func isMoodle(ctx context.Context, cfg *config, site *url.URL) bool {
	pc, err := fetchPublicConfig(ctx, cfg, site)
	if err != nil && !errors.Is(err, errNoApp) {
		return false
	}
	for _, r := range []string{pc.HTTPSWWWRoot, pc.WWWRoot} {
		if u, err := url.Parse(r); err == nil && u.Host != "" && strings.EqualFold(u.Hostname(), site.Hostname()) {
			return true
		}
	}
	return false
}
