// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// readSiteLine is the site line of the token file at p ("" for none).
func readSiteLine(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	return strings.TrimSpace(rest)
}

// A token for site B never silently replaces the token file of site A:
// token set and login refuse, name --force and --token-file, and leave
// the file as it was; with --force the file is replaced.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestASaveKeepsAnotherSitesTokenFile(t *testing.T) {
	dir := isolate(t)
	siteA, siteB := testmoodle.New(t), testmoodle.New(t)
	noKeyring := t.TempDir()
	eA := map[string]string{"MOODLE_URL": siteA.URL(), "PATH": noKeyring}
	eB := map[string]string{"MOODLE_URL": siteB.URL(), "PATH": noKeyring}
	def := filepath.Join(dir, "moodlemcp", "token")
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, eA, testmoodle.Token); code != 0 {
		t.Fatalf("token set for site A: %d %s %s", code, out, errs)
	}
	for _, args := range [][]string{
		{"token", "set", "--store", "file"},
		{"token", "set"}, // no keyring: the default token file
		{"login", "--username", "student"},
	} {
		code, out, errs := runCmd(t, append(args, "--allow-private-site"), eB, testmoodle.Token+"\nsecret\n")
		if code == 0 || !strings.Contains(errs, "another Moodle site") || !strings.Contains(errs, "--force") || !strings.Contains(errs, "--token-file") {
			t.Errorf("%v for site B: %d %s %s", args, code, out, errs)
		}
		if got := readSiteLine(t, def); got != "site "+siteA.URL() {
			t.Errorf("%v replaced site A's token file: %q", args, got)
		}
	}
	if n := requests(siteB); n != 0 {
		t.Errorf("login asked site B %d times before it was refused", n)
	}
	// A named file of another site is kept the same way.
	named := filepath.Join(t.TempDir(), "named.token")
	if err := os.WriteFile(named, []byte(testmoodle.Token+"\nsite "+siteA.URL()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", named, "--allow-private-site"}, eB, testmoodle.Token)
	if code == 0 || !strings.Contains(errs, "another Moodle site") || readSiteLine(t, named) != "site "+siteA.URL() {
		t.Errorf("named file of site A: %d %s %s", code, out, errs)
	}
	// --force replaces it.
	code, out, errs = runCmd(t, []string{"token", "set", "--store", "file", "--force", "--allow-private-site"}, eB, testmoodle.Token)
	if code != 0 || readSiteLine(t, def) != "site "+siteB.URL() {
		t.Errorf("token set --force for site B: %d %s %s", code, out, errs)
	}
	// The same site's file is replaced without --force.
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, eB, testmoodle.Token); code != 0 {
		t.Errorf("token set again for site B: %d %s %s", code, out, errs)
	}
}

// A token file the user names gets the site line too, from token set and
// from login, so it is never sent to another site later.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestANamedTokenFileNamesItsSite(t *testing.T) {
	isolate(t)
	var calls atomic.Int32
	srv := loginSite(t, &calls)
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()}
	named := filepath.Join(t.TempDir(), "named.token")
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", named, "--allow-private-site"}, e, testmoodle.Token); code != 0 {
		t.Fatalf("token set: %d %s %s", code, out, errs)
	}
	if got := readSiteLine(t, named); got != "site "+srv.URL {
		t.Errorf("token set wrote no site line: %q", got)
	}
	viaLogin := filepath.Join(t.TempDir(), "login.token")
	code, out, errs := runCmd(t, []string{"login", "--username", loginUser, "--store", "file", "--token-file", viaLogin, "--allow-private-site"}, e, loginPassword+"\n")
	if code != 0 {
		t.Fatalf("login: %d %s %s", code, out, errs)
	}
	if got := readSiteLine(t, viaLogin); got != "site "+srv.URL {
		t.Errorf("login wrote no site line: %q", got)
	}
}

// The keyring key and the site line ignore the host's case and the
// scheme's default port: one site, one key.
func TestSiteKeyIsNormalized(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://Moodle.Example.ORG":          "https://moodle.example.org",
		"https://moodle.example.org:443/":     "https://moodle.example.org",
		"HTTPS://MOODLE.example.org:443/Lern": "https://moodle.example.org/Lern",
		"https://moodle.example.org:8443":     "https://moodle.example.org:8443",
		"http://LOCALHOST:80/moodle":          "http://localhost/moodle",
		"http://localhost:443":                "http://localhost:443",
		"https://[::1]:443":                   "https://[::1]",
	} {
		c := &config{Site: in, AllowPrivateSite: true}
		if got := c.siteKey(); got != want {
			t.Errorf("siteKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// An entry an older moodlemcp stored under the site as typed (host case
// and port kept) is still found, and token delete removes it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestOlderSiteKeysAreStillFound(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("the secret-tool stand-in is for Linux and the BSDs")
	}
	dir := isolate(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	const typed = "https://Moodle.Example.ORG:443"
	e := map[string]string{"MOODLE_URL": typed, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	cfg := &config{Site: typed, searchPath: k.dir, busAddr: testBus}
	kr, err := cfg.keyring()
	if err != nil {
		t.Fatal(err)
	}
	if err := kr.set(t.Context(), typed, testmoodle.Token); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCmd(t, []string{"token", "status"}, e, "")
	if code != 0 || !strings.Contains(out, "In use:    the keyring") {
		t.Errorf("status with an older keyring key: %d %s %s", code, out, errs)
	}
	code, out, errs = runCmd(t, []string{"token", "delete", "--store", "keyring"}, e, "")
	if code != 0 || !strings.Contains(out, "Removed the token") {
		t.Errorf("delete of an older keyring key: %d %s %s", code, out, errs)
	}
	if _, found, err := kr.get(t.Context(), typed); err != nil || found {
		t.Errorf("the older entry is still there: %v %v", found, err)
	}
	// A default token file from an older moodlemcp names the site as typed.
	p := filepath.Join(dir, "moodlemcp", "token")
	if err := writeTokenFile(p, testmoodle.Token, typed); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd(t, []string{"token", "status"}, e, "")
	if code != 0 || !strings.Contains(out, "In use:    the default token file") {
		t.Errorf("status with an older site line: %d %s %s", code, out, errs)
	}
}
