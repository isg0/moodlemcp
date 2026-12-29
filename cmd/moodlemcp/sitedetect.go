// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
)

// With no site setting (no --site, MOODLE_URL or config "site") and no
// last site (lastsite.go), the site a login stored a token for is the
// site, when there is exactly one:
//
//   - a configured token file (--token-file, MOODLE_TOKEN_FILE, config
//     tokenFile) that names its site: that site alone, since the setting
//     says which token to use;
//   - else the default token file's site line and the keyring entries
//     (Linux and the BSDs: "secret-tool search"; only the site attribute
//     of each entry is read, never a token).
//
// Several sites are an error that lists them: moodlemcp never guesses
// which site a token is sent to. Nothing is detected while MOODLE_TOKEN or
// a configured token file without a site line gives the token: its site
// is not known, and a token must never go to another site. The macOS
// Keychain is not searched, since its command returns only the first
// match; Windows has no keyring here.

// severalSitesError lists the sites found; the user picks one.
type severalSitesError []string

func (e severalSitesError) Error() string {
	return "no Moodle site is set, and moodlemcp holds tokens for several: " + strings.Join(e, ", ") +
		"; pick one in the site setting or with --site (or MOODLE_URL)"
}

// detectSite finds the site (see above): the site and where it was
// found, or "" when there is none to find.
func (c *config) detectSite(ctx context.Context) (string, string, error) {
	if c.tokenValue != "" {
		return "", "", nil
	}
	if c.TokenFile != "" {
		_, site, err := readTokenFile(expandHome(c.TokenFile))
		if err != nil || site == "" {
			return "", "", nil
		}
		return site, "the token file " + expandHome(c.TokenFile), nil
	}
	var sites []string
	from := map[string]string{}
	add := func(site, where string) {
		u, err := url.Parse(site)
		if err != nil || u.Host == "" {
			return
		}
		key := canonicalSite(u)
		if _, ok := from[key]; !ok {
			from[key] = where
			sites = append(sites, key)
		}
	}
	if p := c.defaultTokenPath(); p != "" {
		if _, err := os.Stat(p); err == nil {
			if _, site, err := readTokenFile(p); err == nil && site != "" {
				add(site, "the token file "+p)
			}
		}
	}
	if kr, err := c.keyring(); err == nil && kr.kind == secretTool {
		found, err := kr.sites(ctx)
		if errors.Is(err, errKeyringMany) {
			return "", "", err
		}
		for _, s := range found {
			add(s, kr.String())
		}
	}
	switch len(sites) {
	case 0:
		return "", "", nil
	case 1:
		return sites[0], from[sites[0]], nil
	}
	slices.Sort(sites)
	return "", "", severalSitesError(sites)
}

// errKeyringMany is a search answer too long to read in full.
var errKeyringMany = errors.New("no Moodle site is set, and the keyring holds too many moodlemcp entries to tell which one: set the site")

// sites lists the sites of the keyring's moodlemcp entries (secret-tool
// only). "secret-tool search" prints the token of each unlocked entry on
// stdout, which is dropped unread, and the entry's attributes on stderr
// ("attribute.site = <url>", libsecret's tool/secret-tool.c): only those
// lines are read. Without --unlock it never asks to unlock the keyring.
func (k *keyring) sites(ctx context.Context) ([]string, error) {
	r, err := k.run(ctx, "", "search", "--all", "service", k.svc())
	clear(r.out)
	if err != nil {
		return nil, err
	}
	if len(r.errText) > maxKeyringOut {
		return nil, errKeyringMany
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(r.errText))
	for sc.Scan() {
		key, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || strings.TrimSpace(key) != "attribute.site" {
			continue
		}
		if v = strings.TrimSpace(v); v != "" && !strings.ContainsAny(v, " \t") {
			out = append(out, v)
		}
	}
	return out, nil
}

// saveDetectedSite saves a site detectSite found as the last site and
// says so, or "" when the site was set.
func (c *config) saveDetectedSite() string {
	if c.siteFrom == "" {
		return ""
	}
	msg := fmt.Sprintf("moodlemcp: no Moodle site is set; using %s, the site of %s.", c.Site, c.siteFrom)
	saved, err := c.saveLastSite(c.Site)
	switch {
	case err != nil:
		return msg + fmt.Sprintf(" It is not saved (%v).", err)
	case saved:
		return msg + fmt.Sprintf(" Saved it in %s, so later runs need no site setting.", c.lastSitePath())
	}
	return msg
}
