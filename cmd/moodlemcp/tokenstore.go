// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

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
//     (moodlemcp token set --store file)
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

// defaultTokenPath is os.UserConfigDir()/moodlemcp/token, or "".
func defaultTokenPath() string {
	if p := defaultConfigPath(); p != "" {
		return filepath.Join(filepath.Dir(p), "token")
	}
	return ""
}

// siteKey is the site's normalized base URL, the keyring entry's key, or
// "" when the site setting is not a site.
func (c *config) siteKey() string {
	u, err := moodle.ParseSite(c.Site, c.AllowPrivateSite)
	if err != nil {
		return ""
	}
	return u.String()
}

// keyring is the system's keyring tool, found on the run's PATH.
func (c *config) keyring() (*keyring, error) {
	return findKeyring(runtime.GOOS, c.searchPath)
}

// tokenWithSource resolves the token and names its source (see above).
func (c *config) tokenWithSource(ctx context.Context) (string, string, error) {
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
	var krErr error
	if site := c.siteKey(); site != "" {
		if kr, err := c.keyring(); err == nil {
			t, found, err := kr.get(ctx, site)
			switch {
			case err != nil:
				krErr = err
			case found:
				t, err := checkToken(t)
				if err != nil {
					return "", "", fmt.Errorf("%s: %w", srcKeyring, err)
				}
				return t, srcKeyring, nil
			}
		}
	}
	if p := defaultTokenPath(); p != "" {
		if _, err := os.Stat(p); !absent(err) {
			t, err := readTokenFile(p)
			if err != nil {
				return "", "", err
			}
			return t, srcDefaultFile, nil
		}
	}
	if krErr != nil {
		return "", "", fmt.Errorf("%w (%w)", errNoToken, krErr)
	}
	return "", "", withHint(errNoToken, c.hint(true, pluginToken))
}

// writeTokenFile stores a token in a file only the user may read: written
// to a new file next to it, then renamed over it, so a reader never sees
// half a token.
func writeTokenFile(path, tok string) error {
	fail := fmt.Errorf("cannot write the token file %s", path)
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("the token file %s is not a regular file", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail
	}
	f, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return fail
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil && runtime.GOOS != "windows" {
		return fail
	}
	if _, err := f.WriteString(tok + "\n"); err != nil {
		return fail
	}
	if err := f.Sync(); err != nil {
		return fail
	}
	if err := f.Close(); err != nil {
		return fail
	}
	if err := os.Rename(tmp, path); err != nil {
		return fail
	}
	ok = true
	return nil
}

// tokenPathText is the default token file path for the help screen.
func tokenPathText() string {
	if p := defaultTokenPath(); p != "" {
		return p
	}
	return "moodlemcp/token in the user config directory"
}
