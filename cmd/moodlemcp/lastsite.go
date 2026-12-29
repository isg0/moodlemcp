// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// The last site: a start, a sign-in and token set note the site they used
// in a file of its own next to the config file (lastSitePath), so that a
// later start whose settings arrive empty still finds it. It is not the
// config file's "site", which is the user's and never changed here: a
// client that brings a token without naming its site (MOODLE_TOKEN, a
// token file without a site line) may rely on that one, and another
// client's site in its place would get the token. For the same reason the
// last site serves only tokens that are stored for a site (the keyring,
// the default token file), never one that does not say whose it is. A
// file of its own, since an older moodlemcp refuses a config file with a
// key it does not know.

// maxLastSite caps the last site's file.
const maxLastSite = 4096

// lastSitePath is the last site's file: config.last-site next to
// config.json, "" without a config file.
func (c *config) lastSitePath() string {
	if c.cfgPath == "" {
		return ""
	}
	return strings.TrimSuffix(c.cfgPath, ".json") + ".last-site"
}

// lastSite reads the last site, "" when there is none or the file holds
// no address moodlemcp can use.
func (c *config) lastSite() string {
	path := c.lastSitePath()
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() { //nolint:gosec // next to the user's own config file
		return ""
	}
	f, err := os.Open(path) //nolint:gosec // next to the user's own config file
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxLastSite+1))
	site := strings.TrimSpace(string(raw))
	if err != nil || len(raw) > maxLastSite || site == "" {
		return ""
	}
	if _, err := moodle.ParseSite(site, c.AllowPrivateSite); err != nil {
		return ""
	}
	return site
}

// saveLastSite writes site to the last site's file and tells whether that
// changed it.
func (c *config) saveLastSite(site string) (bool, error) {
	path, site := c.lastSitePath(), strings.TrimSpace(site)
	if path == "" || site == "" || c.lastSite() == site {
		return false, nil
	}
	fail := fmt.Errorf("cannot write %s", path)
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() || err != nil && !absent(err) { //nolint:gosec // next to the user's own config file
		return false, fail
	}
	if !replaceFile(path, []byte(site+"\n"), 0o600) {
		return false, fail
	}
	return true, nil
}

// unnamedToken names the setting that gives this run a token which does
// not say its site ("" when none does). A token file that cannot be read
// counts: what it holds is not known.
func (c *config) unnamedToken() string {
	if c.tokenValue != "" {
		return srcEnv
	}
	if c.TokenFile == "" {
		return ""
	}
	if _, site, _ := readTokenFile(expandHome(c.TokenFile)); site != "" {
		return ""
	}
	return c.tokenFileFrom
}

// noSiteWhy says why the last site does not serve this run, "" when there
// is none or no such reason.
func (c *config) noSiteWhy() string {
	src := c.unnamedToken()
	if src == "" || c.lastSite() == "" {
		return ""
	}
	return "the token from " + src + " does not say which site it is for, so it is not sent to the site used last; set MOODLE_URL next to it"
}

// siteSaved tells whether a run without a site setting finds the run's
// site: in the config file, else as the last site.
func (c *config) siteSaved() bool {
	key, saved := c.siteKey(), c.fileSite
	if saved == "" {
		saved = c.lastSite()
	}
	return key != "" && c.keyOf(saved) == key
}

// errNotMoodle is a site that did not answer like a Moodle (isMoodle):
// it is not saved.
var errNotMoodle = errors.New("the address did not answer like a Moodle site")

// errOtherFileSite is a site that is not saved because the config file
// names another one, which wins and is the user's to change.
var errOtherFileSite = errors.New("the config file's \"site\" names another one, which moodlemcp never changes")

// rememberTokenSite saves the run's site as the last site after its token
// was stored. signedIn: the token came from a sign-in at the site, which
// proves the address; otherwise the site must answer like a Moodle, so
// that a typing error is never saved.
func rememberTokenSite(ctx context.Context, cfg *config, signedIn bool) (bool, error) {
	if cfg.siteSaved() {
		return false, nil
	}
	if cfg.fileSite != "" {
		return false, errOtherFileSite
	}
	u, err := moodle.ParseSite(cfg.Site, cfg.AllowPrivateSite)
	if err != nil || (!signedIn && !isMoodle(ctx, cfg, u)) {
		return false, errNotMoodle
	}
	return cfg.saveLastSite(cfg.Site)
}
