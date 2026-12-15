// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"crypto/md5" //nolint:gosec // Moodle's app link names the site with MD5 (admin/tool/mobile/launch.php); this only compares.
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
)

// "moodlemcp login --browser" signs in the way the Moodle app does on a
// site with single sign-on (admin/tool/mobile/launch.php, 4.5.17 and
// 5.3.2): the user opens launch.php in a browser with a passport moodlemcp
// made, signs in there, and Moodle answers with a link
// <scheme>://token=base64(md5(wwwroot . passport) ":::" token [":::" privatetoken]).
// The user copies that link and pastes it at a prompt that does not show
// it. moodlemcp checks the md5 against the site and its passport, keeps
// the token and drops the private token unread. Nothing goes to Moodle
// from here: the browser does the sign-in.

// browserScheme is the URL scheme moodlemcp asks launch.php for. A site
// may force its own (tool_mobile's forcedurlscheme), so the link is
// accepted with any scheme launch.php itself would accept.
const browserScheme = "moodlemcp"

// launchSchemeRE is launch.php's check of urlscheme.
var launchSchemeRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*$`)

// moodleTokenRE is a token of core_external\util::generate_token_for_current_user:
// md5(uniqid(...)), 32 hex characters (lib/external/classes/util.php).
var moodleTokenRE = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Fixed browser login errors; none quotes what was pasted.
var (
	errBrowserLink = errors.New("this is not the app link from Moodle's page: on the page Moodle shows after you sign in, " +
		"right-click the link that launches the app, copy the link address and paste it")
	errBrowserOther = errors.New("the link is from another Moodle site or another login attempt: run \"moodlemcp login --browser\" " +
		"again and copy the link from the page of that run; the site address must be the one Moodle itself uses (the address the browser shows)")
	errBrowserEmpty    = errors.New("the link from Moodle's page is needed")
	errBrowserUsername = usageErr("--username does not go with --browser: you sign in on Moodle's page in the browser")
)

// browserSteps is what the user does; %[1]s is the site, %[2]s the address.
const browserSteps = `Sign in to %[1]s in your browser the way the Moodle app does:
  1. moodlemcp opens this address in your browser (else open it yourself);
     sign in there as usual (single sign-on works):
     %[2]s
  2. Moodle then shows a page with a link that launches the app. If the browser
     offers to open an app, cancel that.
  3. Right-click that link and choose "Copy link address" (or "Copy link").
  4. Paste it below. It holds your token: it is not shown, and do not share it.
The address is good for this run only. If Moodle shows an error instead (web
services or the app service off, an account that may not have a token), only
the site's Moodle administrators can change that. If Moodle says the mobile app
plugin is not enabled or configured, sign out of Moodle and open the address again.
`

// newPassport is a random passport for launch.php.
func newPassport() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("cannot make a random value for the login")
	}
	return hex.EncodeToString(b), nil
}

// browserLoginURL is launch.php of site with passport, asking for the
// confirmed page, which shows the link instead of only redirecting.
func browserLoginURL(site *url.URL, passport string) string {
	return site.JoinPath("admin", "tool", "mobile", "launch.php").String() +
		"?service=" + loginService + "&passport=" + url.QueryEscape(passport) + "&urlscheme=" + browserScheme + "&confirmed=1"
}

// decodeAppLink checks the pasted link against site and passport and
// returns the token alone.
func decodeAppLink(site *url.URL, passport, link string) (string, error) {
	link = strings.TrimSpace(link)
	if strings.Contains(link, "%") {
		var err error
		if link, err = url.PathUnescape(link); err != nil {
			return "", errBrowserLink
		}
	}
	scheme, rest, ok := strings.Cut(link, "://")
	if !ok || !launchSchemeRE.MatchString(scheme) {
		return "", errBrowserLink
	}
	b64, ok := strings.CutPrefix(rest, "token=")
	if !ok {
		return "", errBrowserLink
	}
	// A browser may add a slash after the padding.
	if strings.HasSuffix(b64, "=/") {
		b64 = strings.TrimSuffix(b64, "/")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "="))
	if err != nil {
		return "", errBrowserLink
	}
	// siteid ::: token [::: privatetoken]; the private token is dropped.
	parts := strings.SplitN(string(raw), ":::", 3)
	if len(parts) < 2 || !moodleTokenRE.MatchString(parts[1]) {
		return "", errBrowserLink
	}
	// Moodle's $CFG->wwwroot has no trailing slash (ParseSite cuts it), a
	// lower-case host and no default port, as canonicalSite.
	sum := md5.Sum([]byte(canonicalSite(site) + passport)) //nolint:gosec // see the import.
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(parts[0])), []byte(hex.EncodeToString(sum[:]))) != 1 {
		return "", errBrowserOther
	}
	return parts[1], nil
}

// Lines about opening the browser.
const (
	browserOpened    = "Opened the address in your browser."
	browserNotOpened = "Could not open a browser here: open the address above in your browser yourself."
)

// browserOptions are login --browser's settings beyond the config.
type browserOptions struct {
	noOpen bool    // --no-open: only print the address
	desk   desktop // the browser and the link handler
}

// loginBrowser is "moodlemcp login --browser".
func loginBrowser(ctx context.Context, cfg *config, store string, opts browserOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	site, err := parseLoginSite(cfg)
	if err != nil {
		return err
	}
	ts, note, err := targets(ctx, cfg, store, false)
	if err != nil {
		return err
	}
	if note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	passport, err := newPassport()
	if err != nil {
		return err
	}
	addr := browserLoginURL(site, passport)
	_, _ = fmt.Fprintf(stderr, browserSteps, site.Host, addr)
	if !opts.noOpen {
		if opts.desk.openURL(ctx, addr) == nil {
			_, _ = fmt.Fprintln(stderr, browserOpened)
		} else {
			_, _ = fmt.Fprintln(stderr, browserNotOpened)
		}
	}
	link, err := readSecret(ctx, bufio.NewReader(stdin), stdin, "Link address (not shown, never stored): ", stderr)
	if err != nil {
		return err
	}
	if strings.TrimSpace(link) == "" {
		return errBrowserEmpty
	}
	tok, err := decodeAppLink(site, passport, link)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Logged in to %s through the browser.\n", site.Host)
	return saveLogin(ctx, cfg, ts[0], tok, stdout)
}
