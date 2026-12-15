// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// A token file holds a token and at most a site line.
func TestTokenFileText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ raw, tok, site string }{
		{testmoodle.Token + "\n", testmoodle.Token, ""},
		{testmoodle.Token + "\r\nsite https://m.example.org/\r\n", testmoodle.Token, "https://m.example.org/"},
		{"\n" + testmoodle.Token + "\n\n", testmoodle.Token, ""},
	} {
		tok, site, err := parseTokenFile(c.raw)
		if err != nil || tok != c.tok || site != c.site {
			t.Errorf("%q: %q %v", c.raw, site, err)
		}
	}
	for _, raw := range []string{"", "short\n", testmoodle.Token + "\nsomething else", testmoodle.Token + "\nsite \n", testmoodle.Token + "\nsite a b\n"} {
		if _, _, err := parseTokenFile(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
}

// The session bus is an address or a socket under an absolute runtime
// directory; a file or a relative directory is none.
func TestSessionBusNeedsASocket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bus"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []config{{runtimeDir: dir}, {runtimeDir: "relative"}, {}, {busAddr: "  "}} {
		if c.sessionBus() {
			t.Errorf("%q %q is a session bus", c.busAddr, c.runtimeDir)
		}
	}
	if c := (config{busAddr: testBus}); !c.sessionBus() {
		t.Error("an address is no session bus")
	}
}

// A locked keyring and a default token file of another site: the error
// names both.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestNoTokenNamesEveryReason(t *testing.T) {
	dir := isolate(t)
	if err := writeTokenFile(filepath.Join(dir, "moodlemcp", "token"), testmoodle.Token, "https://other.example.org"); err != nil {
		t.Fatal(err)
	}
	e := sessionEnv("https://moodle.example.org", writeStandIn(t, "secret-tool", lockedSecretTool))
	code, _, errs := runCmd(t, []string{"check"}, e, "")
	if code != 2 || !strings.Contains(errs, "could not be read") || !strings.Contains(errs, "another Moodle site") {
		t.Errorf("both reasons: %d %s", code, errs)
	}
	// A default token file that is not a token file at all is an error,
	// not a skip.
	if err := os.WriteFile(filepath.Join(dir, "moodlemcp", "token"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e["PATH"] = t.TempDir()
	if code, _, errs := runCmd(t, []string{"check"}, e, ""); code != 2 || !strings.Contains(errs, "looks wrong") {
		t.Errorf("a broken default file: %d %s", code, errs)
	}
	// --store file and the keyring need a site they can name.
	bad := map[string]string{"MOODLE_URL": "ftp://x", "PATH": t.TempDir()}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file"}, bad, testmoodle.Token); code != 1 || !strings.Contains(errs, "needs the Moodle site") {
		t.Errorf("--store file without a site: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"token", "set"}, bad, testmoodle.Token); code != 1 || !strings.Contains(errs, "secret-tool") {
		t.Errorf("set without a site: %d %s", code, errs)
	}
}
