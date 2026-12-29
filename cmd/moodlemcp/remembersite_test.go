// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// token set saves the site next to the config file, so a later run
// without any site setting (the plugin with its fields left empty) finds
// the site and the token stored for it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetRemembersTheSite(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	cfg := filepath.Join(dir, "moodlemcp", "config.last-site")
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, "Saved the site in "+cfg) {
		t.Fatalf("token set: %d %s %s", code, out, errs)
	}
	raw, err := os.ReadFile(cfg) //nolint:gosec // test: a path in the test's own temp dir
	if err != nil || string(raw) != f.URL()+"\n" {
		t.Fatalf("the last site: %q %v", raw, err)
	}
	if st, _ := os.Stat(cfg); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode %v", st.Mode().Perm())
	}
	// No site anywhere but the file now: the run finds site and token.
	c, err := loadConfig(t.Context(), []string{"--allow-private-site"}, envOf(map[string]string{}), nil)
	if err != nil || c.Site != f.URL() {
		t.Fatalf("a run without a site setting: %v %+v", err, c)
	}
	if tok, err := c.token(); err != nil || tok != testmoodle.Token {
		t.Errorf("token of a run without a site setting: %v", err)
	}
	// The same site again: the file stays as it is.
	code, out, _ = runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token)
	if after, _ := os.ReadFile(cfg); code != 0 || strings.Contains(out, "Saved the site") || string(after) != string(raw) { //nolint:gosec // test: a path in the test's own temp dir
		t.Errorf("the same site: %d %s %q", code, out, after)
	}
	// An address that does not answer like a Moodle is never saved.
	e["MOODLE_URL"] = "https://other.example.invalid"
	code, out, _ = runCmd(t, []string{"token", "set", "--store", "file", "--force"}, e, testmoodle.Token)
	if after, _ := os.ReadFile(cfg); code != 0 || !strings.Contains(out, "the site is not saved (the address did not answer like a Moodle site)") || string(after) != string(raw) { //nolint:gosec // test: a path in the test's own temp dir
		t.Errorf("not a Moodle: %d %s %q", code, out, after)
	}
	// Another Moodle: the file holds the site set last.
	other := testmoodle.New(t)
	e["MOODLE_URL"] = other.URL()
	code, out, _ = runCmd(t, []string{"token", "set", "--store", "file", "--force", "--allow-private-site"}, e, testmoodle.Token)
	after, _ := os.ReadFile(cfg) //nolint:gosec // test: a path in the test's own temp dir
	if code != 0 || !strings.Contains(out, "Saved the site") || string(after) != other.URL()+"\n" {
		t.Errorf("another Moodle: %d %s %q", code, out, after)
	}
}

// rememberOne saves one text in the config file.
func rememberOne(path, site string) (bool, error) {
	saved, err := rememberSettings(path, setting{"site", site})
	return len(saved) > 0, err
}

// rememberSettings adds a key to a config file without it, replaces
// another value in place (the key in any spelling), and keeps the rest of
// the file, its layout and its mode; it leaves a file alone that is not a
// JSON object or holds no text under the key.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestRememberOneSetting(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	write := func(path, s string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		t.Helper()
		b, err := os.ReadFile(p) //nolint:gosec // test: a path in the test's own temp dir
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const site = "https://moodle.example.org"

	write(p, "{\n  \"dataDir\": \"/data\",\n  \"tools\": [\"read\"]\n}\n", 0o640)
	if ok, err := rememberOne(p, " "+site+" "); !ok || err != nil {
		t.Fatalf("a file without site: %v %v", ok, err)
	}
	want := "{\n  \"site\": \"" + site + "\",\n  \"dataDir\": \"/data\",\n  \"tools\": [\"read\"]\n}\n"
	if got := read(); got != want {
		t.Errorf("a file without site: %q, want %q", got, want)
	}
	var c config
	if err := readConfigFile(p, &c); err != nil || c.Site != site || c.DataDir != "/data" {
		t.Errorf("the file after: %v %+v", err, c)
	}
	if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Errorf("the file's mode changed to %v", st.Mode().Perm())
	}

	write(p, "{}", 0o600)
	if ok, err := rememberOne(p, site); !ok || err != nil || read() != "{\n  \"site\": \""+site+"\"\n}" {
		t.Errorf("an empty object: %v %v %q", ok, err, read())
	}
	for in, want := range map[string]string{
		"{\"Site\": \"https://a.example.org\"}":       "{\"Site\": \"" + site + "\"}",
		"{\"site\": \"\"}":                            "{\"site\": \"" + site + "\"}",
		"{\"a\": 1, \"site\" : \"x\" ,\n \"b\": [2]}": "{\"a\": 1, \"site\" : \"" + site + "\" ,\n \"b\": [2]}",
	} {
		write(p, in, 0o600)
		if ok, err := rememberOne(p, site); !ok || err != nil || read() != want {
			t.Errorf("%s: %v %v %q", in, ok, err, read())
		}
	}
	for _, s := range []string{"{\"site\": \"" + site + "\"}", "{\"site\": 7}", "{\"site\": \"x\"", "[]", "null", "not json"} {
		write(p, s, 0o600)
		if ok, err := rememberOne(p, site); ok || err != nil || read() != s {
			t.Errorf("%s: %v %v %q", s, ok, err, read())
		}
	}
	if ok, err := rememberOne("", site); ok || err != nil {
		t.Errorf("no config path: %v %v", ok, err)
	}
	if ok, err := rememberOne(p, " "); ok || err != nil {
		t.Errorf("no site: %v %v", ok, err)
	}
	if ok, err := rememberOne(dir, site); ok || err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a folder: %v %v", ok, err)
	}
	// A config folder that cannot be made, because a file is in its way.
	block := filepath.Join(t.TempDir(), "file")
	write(block, "", 0o600)
	if ok, err := rememberOne(filepath.Join(block, "moodlemcp", "config.json"), site); ok || err == nil || !strings.Contains(err.Error(), "cannot write the config file") {
		t.Errorf("a config folder under a file: %v %v", ok, err)
	}
}

// When the site cannot be saved, token set still keeps the token and says
// how to name the site instead.
func TestTokenSetSiteNotSaved(t *testing.T) {
	isolate(t)
	block := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(block, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", block)
	t.Setenv("AppData", block)
	t.Setenv("HOME", block)
	tok := filepath.Join(t.TempDir(), "moodle.token")
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN_FILE": tok, "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file"}, e, testmoodle.Token)
	if _, err := os.Stat(tok); code != 0 || err != nil || !strings.Contains(out, "Note: the site is not saved") || !strings.Contains(out, "plugin's site setting") {
		t.Errorf("token set without a writable config folder: %d %q %q (token file: %v)", code, out, errs, err)
	}
}

// rememberSettings writes several keys at once, only those that change,
// and finds a key at the top level only.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestRememberSettings(t *testing.T) {
	isolate(t)
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	saved, err := rememberSettings(p, setting{"site", "https://a.example.org"}, setting{"dataDir", "~/data"}, setting{"tools", " "})
	if err != nil || strings.Join(saved, ",") != "site,dataDir" {
		t.Fatalf("a new file: %v %v", saved, err)
	}
	raw, _ := os.ReadFile(p) //nolint:gosec // test: a path in the test's own temp dir
	if want := "{\n  \"dataDir\": \"~/data\",\n  \"site\": \"https://a.example.org\"\n}\n"; string(raw) != want {
		t.Errorf("a new file: %q, want %q", raw, want)
	}
	saved, err = rememberSettings(p, setting{"site", "https://a.example.org"}, setting{"dataDir", "/other"})
	if err != nil || strings.Join(saved, ",") != "dataDir" {
		t.Errorf("one changed key: %v %v", saved, err)
	}
	if saved, err = rememberSettings(p, setting{"site", "https://a.example.org"}, setting{"dataDir", "/other"}); err != nil || saved != nil {
		t.Errorf("nothing changed: %v %v", saved, err)
	}
	var c config
	if err := readConfigFile(p, &c); err != nil || c.Site != "https://a.example.org" || c.DataDir != "/other" {
		t.Errorf("the file: %v %+v", err, c)
	}
	// A "site" inside another value is not the top-level key.
	if err := os.WriteFile(p, []byte(`{"x": {"site": "n"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if saved, err = rememberSettings(p, setting{"site", "https://a.example.org"}); err != nil || len(saved) != 1 {
		t.Errorf("a nested key: %v %v", saved, err)
	}
	if raw, _ = os.ReadFile(p); string(raw) != "{\n  \"site\": \"https://a.example.org\","+`"x": {"site": "n"}}` { //nolint:gosec // test: a path in the test's own temp dir
		t.Errorf("a nested key: %q", raw)
	}
}
