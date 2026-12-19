// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// With no site setting, the one site the keyring holds a token for is the
// site: the run works, says so and saves the site. Several sites are an
// error that lists them; no token ever shows.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestSiteFromTheKeyring(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	kr := mustKeyring(t, k)
	if err := kr.set(t.Context(), f.URL(), testmoodle.Token); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(errs, "using "+f.URL()+", the site of the Secret Service keyring") || !strings.Contains(errs, "Saved it in") {
		t.Fatalf("check with the keyring's site: %d %s %s", code, out, errs)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "config.json")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(cfg), `"site": "`+f.URL()+`"`) {
		t.Errorf("config file: %q %v", cfg, err)
	}
	// The saved site is a setting now: no note on the next run.
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, ""); code != 0 || strings.Contains(errs, "no Moodle site is set") {
		t.Errorf("the next run: %d %s", code, errs)
	}
	if err := os.Remove(filepath.Join(dir, "moodlemcp", "config.json")); err != nil {
		t.Fatal(err)
	}

	if err := kr.set(t.Context(), "https://other.example.org", "other-token-0123456789"); err != nil {
		t.Fatal(err)
	}
	code, out, errs = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 2 || !strings.Contains(errs, "tokens for several: "+f.URL()+", https://other.example.org; pick one") {
		t.Errorf("two sites: %d %s %s", code, out, errs)
	}
	// An explicit site wins; MOODLE_TOKEN of an unknown site stops the
	// search, so its token never goes to a site found elsewhere.
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}, ""); code != 0 || strings.Contains(errs, "no Moodle site is set") {
		t.Errorf("an explicit site: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, map[string]string{"MOODLE_TOKEN": testmoodle.Token, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}, ""); code != 2 || !strings.Contains(errs, "no Moodle site:") {
		t.Errorf("MOODLE_TOKEN without a site: %d %s", code, errs)
	}
	if logs := out + errs; strings.Contains(logs, testmoodle.Token) || strings.Contains(logs, "other-token") {
		t.Errorf("a token in the output: %s", logs)
	}
}

// The default token file's site line names the site too, and a
// configured token file's site alone counts.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestSiteFromATokenFile(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	if err := writeTokenFile(filepath.Join(dir, "moodlemcp", "token"), testmoodle.Token, f.URL()); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"PATH": t.TempDir()}
	if code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, ""); code != 0 || !strings.Contains(errs, "the site of the token file") {
		t.Fatalf("the default token file's site: %d %s %s", code, out, errs)
	}
	if err := os.Remove(filepath.Join(dir, "moodlemcp", "config.json")); err != nil {
		t.Fatal(err)
	}
	// A configured token file without a site line: nothing is detected,
	// even though the default token file names one.
	bare := tokenFile(t, dir, 0o600)
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site", "--token-file", bare}, e, ""); code != 2 || !strings.Contains(errs, "no Moodle site:") {
		t.Errorf("a token file without a site: %d %s", code, errs)
	}
}

// A keyring answer too long to read in full is an error, not a guess.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestSiteFromAFullKeyring(t *testing.T) {
	isolate(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	kr := mustKeyring(t, k)
	for i := range 80 {
		if err := kr.set(t.Context(), fmt.Sprintf("https://moodle%d.example.org", i), "a-token-0123456789"); err != nil {
			t.Fatal(err)
		}
	}
	code, _, errs := runCmd(t, []string{"check"}, map[string]string{"PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}, "")
	if code != 2 || !strings.Contains(errs, "too many moodlemcp entries") {
		t.Errorf("a full keyring: %d %s", code, errs)
	}
}
