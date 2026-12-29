// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// Where the token comes from, first match wins:
//
//  1. --token-file
//  2. MOODLE_TOKEN
//  3. MOODLE_TOKEN_FILE
//  4. the config file's tokenFile
//  5. the keyring entry of the site (moodlemcp login, moodlemcp token set)
//  6. the default token file, os.UserConfigDir()/moodlemcp/token
//     (moodlemcp token set --store file), only for the site it names on
//     its second line: a file of another site, or one without a site
//     line, is skipped
//
// The labels below name each source in check, token status and
// moodle_list_functions; none of them ever shows the token.
const (
	srcEnv         = "MOODLE_TOKEN"
	srcFlagFile    = "--token-file"
	srcEnvFile     = "MOODLE_TOKEN_FILE"
	srcConfigFile  = "the config file's tokenFile"
	srcKeyring     = "the keyring"
	srcDefaultFile = "the default token file"
)

// errNoToken is the error when no source holds a token.
var errNoToken = errors.New("no Moodle token: run \"moodlemcp login\" or \"moodlemcp token set\", or set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / \"tokenFile\" to a file that holds it")

// defaultTokenPath is the default account's token file,
// os.UserConfigDir()/moodlemcp/token, or "".
func defaultTokenPath() string {
	return tokenPathFor("")
}

// tokenPathFor is an account's default token file: token in accountDir,
// or "".
func tokenPathFor(account string) string {
	if dir := accountDir(account); dir != "" {
		return filepath.Join(dir, "token")
	}
	return ""
}

// defaultTokenPath is the default token file of this run's account.
func (c *config) defaultTokenPath() string {
	return tokenPathFor(c.account)
}

// siteKey is the site's normalized base URL, the keyring entry's key and
// a token file's site line, or "" when the site setting is not a site.
// The host is lowercased and the scheme's default port dropped, so
// https://Moodle.Example.org:443 and https://moodle.example.org are one
// site with one key.
func (c *config) siteKey() string { return c.keyOf(c.Site) }

// keyOf is siteKey for any site as a user may have typed it.
func (c *config) keyOf(site string) string {
	u, err := moodle.ParseSite(site, c.AllowPrivateSite)
	if err != nil {
		return ""
	}
	return canonicalSite(u)
}

// olderSiteKey is the key moodlemcp used before siteKey was normalized
// (the site as typed, host case and port kept), or "" when it is the
// same as siteKey. A keyring entry stored under it is still read and
// removed; a new save goes under siteKey.
func (c *config) olderSiteKey() string {
	u, err := moodle.ParseSite(c.Site, c.AllowPrivateSite)
	if err != nil || u.String() == canonicalSite(u) {
		return ""
	}
	return u.String()
}

// canonicalSite is u with its host lowercased and without the scheme's
// default port.
func canonicalSite(u *url.URL) string {
	v := *u
	v.Host = strings.ToLower(v.Host)
	if p := v.Port(); (v.Scheme == "https" && p == "443") || (v.Scheme == "http" && p == "80") {
		v.Host = strings.TrimSuffix(v.Host, ":"+p)
	}
	return v.String()
}

// sameSite tells whether a token file's site line names the site whose
// key is key. A line an older moodlemcp wrote (host case and port as
// typed) counts too.
func sameSite(line, key string) bool {
	if line == key {
		return true
	}
	u, err := url.Parse(line)
	return err == nil && u.Host != "" && canonicalSite(u) == key
}

// keyringToken reads the site's token from kr: under siteKey, else under
// olderSiteKey.
func (c *config) keyringToken(ctx context.Context, kr *keyring) (string, bool, error) {
	t, found, err := kr.get(ctx, c.siteKey())
	if err != nil || found {
		return t, found, err
	}
	if old := c.olderSiteKey(); old != "" {
		return kr.get(ctx, old)
	}
	return "", false, nil
}

// keyring is the system's keyring tool (findKeyring). On Linux and the
// BSDs it is skipped without a session bus (no DBUS_SESSION_BUS_ADDRESS
// and no $XDG_RUNTIME_DIR/bus): secret-tool could only fail there, or
// wait, and the run goes on with the token file.
func (c *config) keyring() (*keyring, error) {
	kr, err := findKeyring(runtime.GOOS, systemToolDir, c.searchPath)
	if err == nil && kr.kind == secretTool && !c.sessionBus() {
		return nil, errKeyringNoSession
	}
	if kr != nil {
		kr.account = c.account
	}
	return kr, err
}

// sessionBus tells whether the run has a D-Bus session bus to reach the
// Secret Service through.
func (c *config) sessionBus() bool {
	if strings.TrimSpace(c.busAddr) != "" {
		return true
	}
	if c.runtimeDir == "" || !filepath.IsAbs(c.runtimeDir) {
		return false
	}
	st, err := os.Stat(filepath.Join(c.runtimeDir, "bus")) //nolint:gosec // the session bus socket of the user's own runtime directory
	return err == nil && st.Mode()&os.ModeSocket != 0
}

// tokenWithSource resolves the token and names its source (see above).
// For a named account a missing token's error adds the flag its commands
// need: without it they would store the token for the default login.
func (c *config) tokenWithSource(ctx context.Context) (string, string, error) {
	t, src, err := c.findToken(ctx)
	if errors.Is(err, errNoToken) && c.account != "" {
		err = fmt.Errorf("%w; add%s to these commands", err, accountFlag(c.account))
	}
	return t, src, err
}

func (c *config) findToken(ctx context.Context) (string, string, error) {
	if c.tokenValue != "" {
		t, err := checkToken(c.tokenValue)
		if err != nil {
			return "", "", withHint(err, c.hint(true, pluginToken))
		}
		return t, srcEnv, nil
	}
	if c.TokenFile != "" {
		t, err := c.tokenFromFile()
		if err != nil {
			return "", "", withHint(err, c.hint(c.tokenFileFromEnv, pluginTokenFile))
		}
		return t, c.tokenFileFrom, nil
	}
	// krErr is why the keyring could not be read, or, when it was read
	// and had nothing, a note that names it: a keyring whose unlock
	// prompt was closed may answer like one without an entry.
	var krErr error
	hint := ""
	if site := c.siteKey(); site != "" {
		if kr, err := c.keyring(); err == nil {
			t, found, err := c.keyringToken(ctx, kr)
			switch {
			case err != nil:
				krErr = err
			case !found:
				krErr = fmt.Errorf("%s has no token for %s; if it asked to be unlocked and the prompt was closed, run again and unlock it", kr, site)
				hint = c.hint(true, pluginToken)
			default:
				t, err := checkToken(t)
				if err != nil {
					return "", "", fmt.Errorf("%s: %w", srcKeyring, err)
				}
				return t, srcKeyring, nil
			}
		}
	}
	var skipped error
	if p := c.defaultTokenPath(); p != "" {
		if _, err := os.Stat(p); !absent(err) { //nolint:gosec // the account's default token file; checkAccount allows no path characters
			t, err := c.defaultFileToken(p)
			switch {
			case errors.Is(err, errDefaultFileSkipped):
				skipped = err
			case err != nil:
				return "", "", err
			default:
				return t, srcDefaultFile, nil
			}
		}
	}
	switch {
	case krErr != nil && skipped != nil:
		return "", "", withHint(fmt.Errorf("%w (%w; %w)", errNoToken, krErr, skipped), hint)
	case krErr != nil:
		return "", "", withHint(fmt.Errorf("%w (%w)", errNoToken, krErr), hint)
	case skipped != nil:
		return "", "", fmt.Errorf("%w (%w)", errNoToken, skipped)
	}
	return "", "", withHint(errNoToken, c.hint(true, pluginToken))
}

// errDefaultFileSkipped marks a default token file that is not for this
// site: it is skipped, never sent.
var errDefaultFileSkipped = errors.New("so it is skipped; run \"moodlemcp token set --store file\" for this site")

// defaultFileToken reads the default token file at p. The file names the
// site it was stored for ("moodlemcp token set --store file" and "moodlemcp
// login" write it so): its token is only for that site. A file of another
// site, or one from before the site line, is skipped (errDefaultFileSkipped).
func (c *config) defaultFileToken(p string) (string, error) {
	t, site, err := readTokenFile(p)
	switch {
	case err != nil:
		return "", err
	case site == "":
		return "", fmt.Errorf("the default token file %s names no Moodle site (an older moodlemcp wrote it), %w", p, errDefaultFileSkipped)
	case !sameSite(site, c.siteKey()):
		return "", fmt.Errorf("the default token file %s holds the token of another Moodle site, %w", p, errDefaultFileSkipped)
	}
	return t, nil
}

// writeTokenFile stores a token in a file only the user may read: written
// to a new file next to it, then renamed over it, so a reader never sees
// half a token.
// A site other than "" goes on a second line (see readTokenFile).
func writeTokenFile(path, tok, site string) error {
	fail := fmt.Errorf("cannot write the token file %s", path)
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("the token file %s is not a regular file", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail
	}
	// CreateTemp makes the file with mode 600.
	f, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return fail
	}
	text := tok + "\n"
	if site != "" {
		text += siteLine + site + "\n"
	}
	_, werr := f.WriteString(text)
	// The new file takes the old one's place only when it is whole.
	if errors.Join(werr, f.Sync(), f.Close()) != nil || os.Rename(f.Name(), path) != nil {
		_ = os.Remove(f.Name())
		return fail
	}
	return nil
}

// tokenPathText is the default token file path for the help screen.
func tokenPathText() string {
	if p := defaultTokenPath(); p != "" {
		return p
	}
	return "moodlemcp/token in the user config directory"
}
