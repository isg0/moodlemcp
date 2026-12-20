// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// skipNoPermissions skips where file modes do not keep this process out:
// Windows, and root, which reads and writes past them.
func skipNoPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs Unix file modes that bind this user")
	}
}

// lockDir takes every permission from dir and gives them back at the end,
// so the temp dir can be cleaned up.
func lockDir(t *testing.T, dir string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // the test's own temp dir
}

// A config file that exists but cannot be read stops the run with an error
// that names it: running on without the file's settings (its course list,
// its tool list) would widen what moodlemcp does.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestUnreadableConfigFileStopsTheRun(t *testing.T) {
	dir := isolate(t)
	// A folder where the file should be.
	cfg := filepath.Join(dir, "config.json")
	if err := os.Mkdir(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := loadConfig(t.Context(), []string{"--config", cfg}, envOf(nil), io.Discard)
	if err == nil || err.Error() != "cannot read the config file "+cfg {
		t.Errorf("a folder as config file: %v", err)
	}
	// The default config file, unreadable: also an error, not a skip.
	skipNoPermissions(t)
	def := filepath.Join(dir, "moodlemcp", "config.json")
	if err := os.MkdirAll(filepath.Dir(def), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(def, []byte(`{"courses":[12]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lockDir(t, def, 0)
	if _, err := loadConfig(t.Context(), nil, envOf(nil), io.Discard); err == nil || !strings.Contains(err.Error(), "cannot read the config file") {
		t.Errorf("an unreadable default config file: %v", err)
	}
}

// rememberSite fails with its fixed error, and leaves the config file as
// it was, when the file cannot be read, looked at or written next to; a
// failed write leaves no temporary file behind.
func TestRememberSiteRefusals(t *testing.T) {
	t.Parallel()
	skipNoPermissions(t)
	const site = "https://moodle.example.org"
	want := func(p string) string { return "cannot write the config file " + p }

	// Unreadable: the file is not replaced by one with only the site.
	unread := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(unread, []byte(`{"courses":[12]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lockDir(t, unread, 0)
	if ok, err := rememberSite(unread, site); ok || err == nil || err.Error() != want(unread) {
		t.Errorf("an unreadable file: %v %v", ok, err)
	}
	_ = os.Chmod(unread, 0o600)
	if b, _ := os.ReadFile(unread); string(b) != `{"courses":[12]}` { //nolint:gosec // the test's own temp file
		t.Errorf("the unreadable file changed: %q", b)
	}

	// A folder this user may not search: the file cannot be looked at.
	closed := t.TempDir()
	lockDir(t, closed, 0)
	p := filepath.Join(closed, "config.json")
	if ok, err := rememberSite(p, site); ok || err == nil || err.Error() != want(p) {
		t.Errorf("a closed folder: %v %v", ok, err)
	}

	// A read-only folder: no temporary file can be made next to it.
	ro := t.TempDir()
	lockDir(t, ro, 0o500)
	p = filepath.Join(ro, "config.json")
	if ok, err := rememberSite(p, site); ok || err == nil || err.Error() != want(p) {
		t.Errorf("a read-only folder: %v %v", ok, err)
	}

	// The rename fails (the path names a folder once made): the temporary
	// file is removed again.
	base := t.TempDir()
	p = filepath.Join(base, "config.json") + "/"
	if ok, err := rememberSite(p, site); ok || err == nil || err.Error() != want(p) {
		t.Errorf("a failed rename: %v %v", ok, err)
	}
	if left, _ := os.ReadDir(filepath.Join(base, "config.json")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

// A token file write that fails at the rename leaves no temporary file
// with the token in it.
func TestWriteTokenFileLeavesNoTemporaryToken(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("a trailing slash names a folder on Unix")
	}
	base := t.TempDir()
	p := filepath.Join(base, "token") + "/"
	err := writeTokenFile(p, testmoodle.Token, "https://moodle.example.org")
	if err == nil || err.Error() != "cannot write the token file "+p {
		t.Errorf("a failed rename: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Join(base, "token")); len(left) != 0 {
		t.Errorf("temporary token files left: %v", left)
	}
}

// A token file in a folder this user may not search cannot be read: the
// error names the file, never asks to chmod it, and holds no token.
func TestTokenFileInAClosedFolder(t *testing.T) {
	t.Parallel()
	skipNoPermissions(t)
	dir := t.TempDir()
	p := tokenFile(t, dir, 0o600)
	lockDir(t, dir, 0)
	_, _, err := readTokenFile(p)
	if err == nil || err.Error() != "cannot read the token file "+p {
		t.Errorf("a closed folder: %v", err)
	}
}

// A configured token file that names its site gives the site when none is
// set, and says where it came from; a token file without a site line, or
// one that cannot be read, gives none, so a token is never sent to a
// guessed site.
func TestDetectSiteFromTheNamedTokenFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	named := filepath.Join(dir, "named.token")
	if err := writeTokenFile(named, testmoodle.Token, "https://moodle.example.org"); err != nil {
		t.Fatal(err)
	}
	c := &config{TokenFile: named}
	site, from, err := c.detectSite(t.Context())
	if site != "https://moodle.example.org" || from != "the token file "+named || err != nil {
		t.Errorf("a token file with a site: %q %q %v", site, from, err)
	}
	for _, p := range []string{tokenFile(t, dir, 0o600), filepath.Join(dir, "missing")} {
		c := &config{TokenFile: p}
		if site, from, err := c.detectSite(t.Context()); site != "" || from != "" || err != nil {
			t.Errorf("%s: %q %q %v", p, site, from, err)
		}
	}
}

// Keyring entries whose site is not a URL with a host are passed over:
// they never become the site.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDetectSiteSkipsKeyringEntriesWithoutAHost(t *testing.T) {
	isolate(t)
	script := `echo 'attribute.site = not-a-url' >&2
echo 'attribute.site = https://moodle.example.org' >&2
echo 'attribute.site = %zz' >&2
`
	c := &config{searchPath: writeStandIn(t, "secret-tool", script), busAddr: testBus}
	site, from, err := c.detectSite(t.Context())
	if site != "https://moodle.example.org" || !strings.Contains(from, "Secret Service") || err != nil {
		t.Errorf("entries without a host: %q %q %v", site, from, err)
	}
}

// The note for a site that was found says whether it was saved: it says
// why not when the config file cannot be written, and claims nothing when
// the file was left alone (it is not a JSON object).
func TestSaveDetectedSiteNotes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got := (&config{}).saveDetectedSite(); got != "" {
		t.Errorf("a site that was set: %q", got)
	}
	block := filepath.Join(dir, "file")
	if err := os.WriteFile(block, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := &config{Site: "https://moodle.example.org", siteFrom: "the keyring", cfgPath: filepath.Join(block, "config.json")}
	if got := c.saveDetectedSite(); !strings.Contains(got, "It is not saved (cannot write the config file") || strings.Contains(got, "Saved it") {
		t.Errorf("an unwritable config file: %q", got)
	}
	notObject := filepath.Join(dir, "config.json")
	if err := os.WriteFile(notObject, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.cfgPath = notObject
	got := c.saveDetectedSite()
	if got != "moodlemcp: no Moodle site is set; using https://moodle.example.org, the site of the keyring." {
		t.Errorf("a config file left alone: %q", got)
	}
}
