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

// The default token file belongs to the site it was stored for: another
// site never gets that token, and token status says why the file is
// skipped.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDefaultTokenFileIsBoundToItsSite(t *testing.T) {
	dir := isolate(t)
	siteA, siteB := testmoodle.New(t), testmoodle.New(t)
	noKeyring := t.TempDir()
	eA := map[string]string{"MOODLE_URL": siteA.URL(), "PATH": noKeyring}
	eB := map[string]string{"MOODLE_URL": siteB.URL(), "PATH": noKeyring}
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, eA, testmoodle.Token); code != 0 {
		t.Fatalf("token set for site A: %d %s %s", code, out, errs)
	}
	path := filepath.Join(dir, "moodlemcp", "token")
	raw, err := os.ReadFile(path) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(raw)), "\n"); len(lines) != 2 || lines[0] != testmoodle.Token || lines[1] != "site "+siteA.URL() {
		t.Fatalf("the default token file does not name its site: %d lines", len(lines))
	}
	if code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, eA, ""); code != 0 || !strings.Contains(out, "Token:     the default token file") {
		t.Errorf("check for site A: %d %s %s", code, out, errs)
	}
	// Site B never gets site A's token.
	code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, eB, "")
	if code != 2 || !strings.Contains(errs, "no Moodle token") || !strings.Contains(errs, "another Moodle site") {
		t.Errorf("check for site B: %d %s", code, errs)
	}
	if n := requests(siteB); n != 0 {
		t.Errorf("site B was asked %d times", n)
	}
	code, out, _ := runCmd(t, []string{"token", "status", "--allow-private-site"}, eB, "")
	if code != 0 || !strings.Contains(out, "In use:    none") || !strings.Contains(out, "another Moodle site") {
		t.Errorf("status for site B: %d %s", code, out)
	}
	// Deleting site B's token leaves site A's file in place.
	code, out, _ = runCmd(t, []string{"token", "delete", "--allow-private-site"}, eB, "")
	if _, err := os.Stat(path); code != 0 || err != nil || !strings.Contains(out, "another Moodle site") {
		t.Errorf("delete for site B: %d %s (file: %v)", code, out, err)
	}
	// A file from before the binding (a token only) is skipped too.
	if err := os.WriteFile(path, []byte(testmoodle.Token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, []string{"token", "status", "--allow-private-site"}, eA, "")
	if code != 0 || !strings.Contains(out, "In use:    none") || !strings.Contains(out, "names no Moodle site") || !strings.Contains(out, "token set --store file") {
		t.Errorf("status of an unbound default file: %d %s", code, out)
	}
	// A token file the user names may carry a site line too; another
	// site is refused.
	tf := filepath.Join(t.TempDir(), "named.token")
	if err := os.WriteFile(tf, []byte(testmoodle.Token+"\nsite "+siteA.URL()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out, errs := runCmd(t, []string{"check", "--allow-private-site", "--token-file", tf}, eA, ""); code != 0 {
		t.Errorf("named file for its site: %d %s %s", code, out, errs)
	}
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site", "--token-file", tf}, eB, ""); code != 2 || !strings.Contains(errs, "another Moodle site") {
		t.Errorf("named file for another site: %d %s", code, errs)
	}
	if n := requests(siteB); n != 0 {
		t.Errorf("site B was asked %d times", n)
	}
}

// requests is the number of requests the fake site has answered.
func requests(f *testmoodle.Fake) int {
	var n int
	f.Lock(func() { n = f.Requests })
	return n
}
