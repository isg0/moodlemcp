// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// With a keyring but a site setting that is not a site, token set refuses before it asks for the
// token (it could not say which site the entry is for), and token status
// says there is no site to look up instead of "no token".
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestKeyringWithoutASite(t *testing.T) {
	isolate(t)
	e := sessionEnv("ftp://moodle.example.org", writeStandIn(t, "secret-tool", "exit 1\n"))
	code, _, errs := runCmd(t, []string{"token", "set"}, e, testmoodle.Token+"\n")
	if code != 1 || !strings.Contains(errs, "the keyring needs the Moodle site") || strings.Contains(errs, "Moodle token (") {
		t.Errorf("token set without a site: %d %s", code, errs)
	}
	code, out, errs := runCmd(t, []string{"token", "status"}, e, "")
	if code != 0 || !strings.Contains(statusLine(t, out, "the keyring"), "no valid site to look up") {
		t.Errorf("token status without a site: %d %s %s", code, out, errs)
	}
}

// token set with a keyring that cannot be read falls back to the default
// token file, but not over a file that holds another site's token: that
// site would lose its token without a word. The file stays as it was.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetFallbackKeepsAnotherSitesFile(t *testing.T) {
	dir := isolate(t)
	def := filepath.Join(dir, "moodlemcp", "token")
	if err := writeTokenFile(def, "other-site-token-0123456789", "https://other.example.org"); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(def) //nolint:gosec // the test's own temp dir
	e := sessionEnv("https://moodle.example.org", writeStandIn(t, "secret-tool", lockedSecretTool))
	code, _, errs := runCmd(t, []string{"token", "set"}, e, testmoodle.Token+"\n")
	if code != 1 || !strings.Contains(errs, "holds the token of another Moodle site; pass --force") {
		t.Errorf("fallback over another site's file: %d %s", code, errs)
	}
	if after, _ := os.ReadFile(def); string(after) != string(before) { //nolint:gosec // the test's own temp dir
		t.Errorf("the other site's token file changed: %q", after)
	}
}

// token delete --store file removes this site's default token file even
// when it names no site; nothing else is touched.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenDeleteStoreFileDefault(t *testing.T) {
	dir := isolate(t)
	def := filepath.Join(dir, "moodlemcp", "token")
	if err := writeTokenFile(def, testmoodle.Token, ""); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"token", "delete", "--store", "file"}, e, "")
	if _, err := os.Stat(def); code != 0 || !os.IsNotExist(err) || !strings.Contains(out, "Removed the token from the token file") {
		t.Errorf("delete --store file: %d %s %s (file: %v)", code, out, errs, err)
	}
}

// token delete with neither a keyring nor a valid site has nothing it may
// remove: it fails with the keyring's reason instead of claiming success.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenDeleteWithNothingToRemove(t *testing.T) {
	isolate(t)
	code, out, errs := runCmd(t, []string{"token", "delete"}, map[string]string{"MOODLE_URL": "ftp://moodle.example.org", "PATH": t.TempDir()}, "")
	if code != 1 || !strings.Contains(errs, "no keyring tool found") || strings.Contains(out, "Removed") {
		t.Errorf("delete with nothing to remove: %d %s %s", code, out, errs)
	}
}

// An input that fails while the token is read is an error of its own (not
// an empty token), and token set then writes no file.
func TestTokenSetInputFails(t *testing.T) {
	t.Parallel()
	in := iotest.ErrReader(io.ErrUnexpectedEOF)
	if _, err := readSecret(t.Context(), bufio.NewReader(in), in, "Token: ", io.Discard); err == nil || err.Error() != "cannot read the input" {
		t.Errorf("readSecret: %v", err)
	}
	p := filepath.Join(t.TempDir(), "named.token")
	cfg := &config{Site: "https://moodle.example.org", TokenFile: p}
	err := tokenSet(t.Context(), cfg, storeFile, iotest.ErrReader(io.ErrUnexpectedEOF), io.Discard, io.Discard)
	if _, serr := os.Stat(p); err == nil || err.Error() != "cannot read the input" || !os.IsNotExist(serr) {
		t.Errorf("tokenSet: %v (file: %v)", err, serr)
	}
}
