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

// token set saves the site in the config file when the file names none,
// so a later run without any site setting (the plugin with its fields
// left empty) finds the site and the token stored for it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetRemembersTheSite(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	cfg := filepath.Join(dir, "moodlemcp", "config.json")
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, "Saved the site in "+cfg) {
		t.Fatalf("token set: %d %s %s", code, out, errs)
	}
	raw, err := os.ReadFile(cfg) //nolint:gosec // test: a path in the test's own temp dir
	if err != nil || string(raw) != "{\n  \"site\": \""+f.URL()+"\"\n}\n" {
		t.Fatalf("config file: %q %v", raw, err)
	}
	if st, _ := os.Stat(cfg); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("config file mode %v", st.Mode().Perm())
	}
	// No site anywhere but the file now: the run finds site and token.
	c, err := loadConfig(t.Context(), []string{"--allow-private-site"}, envOf(map[string]string{}), nil)
	if err != nil || c.Site != f.URL() {
		t.Fatalf("a run without a site setting: %v %+v", err, c)
	}
	if tok, err := c.token(); err != nil || tok != testmoodle.Token {
		t.Errorf("token of a run without a site setting: %v", err)
	}
	// The file names the site now: a second token set leaves it alone,
	// also for another site given in the environment.
	e["MOODLE_URL"] = "https://other.example.org"
	code, out, _ = runCmd(t, []string{"token", "set", "--store", "file", "--force"}, e, testmoodle.Token)
	after, _ := os.ReadFile(cfg) //nolint:gosec // test: a path in the test's own temp dir
	if code != 0 || strings.Contains(out, "Saved the site") || string(after) != string(raw) {
		t.Errorf("a file that names a site: %d %s %q", code, out, after)
	}
}

// rememberSite adds the site to a config file without it and keeps the
// rest of the file, its layout and its mode; it leaves a file alone that
// names a site in any spelling or is not a JSON object.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestRememberSite(t *testing.T) {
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
	if ok, err := rememberSite(p, " "+site+" "); !ok || err != nil {
		t.Fatalf("a file without site: %v %v", ok, err)
	}
	want := "{\n  \"site\": \"" + site + "\",\n  \"dataDir\": \"/data\",\n  \"tools\": [\"read\"]\n}\n"
	if got := read(); got != want {
		t.Errorf("a file without site: %q, want %q", got, want)
	}
	var c config
	if err := readConfigFile(p, &c); err != nil || c.Site != site || c.DataDir != "/data" {
		t.Errorf("the file after rememberSite: %v %+v", err, c)
	}
	if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Errorf("the file's mode changed to %v", st.Mode().Perm())
	}

	write(p, "{}", 0o600)
	if ok, err := rememberSite(p, site); !ok || err != nil || read() != "{\n  \"site\": \""+site+"\"\n}\n" {
		t.Errorf("an empty object: %v %v %q", ok, err, read())
	}
	for _, s := range []string{"{\"Site\": \"https://a.example.org\"}", "{\"site\": \"\"}", "[]", "null", "not json"} {
		write(p, s, 0o600)
		if ok, err := rememberSite(p, site); ok || err != nil || read() != s {
			t.Errorf("%s: %v %v %q", s, ok, err, read())
		}
	}
	if ok, err := rememberSite("", site); ok || err != nil {
		t.Errorf("no config path: %v %v", ok, err)
	}
	if ok, err := rememberSite(p, " "); ok || err != nil {
		t.Errorf("no site: %v %v", ok, err)
	}
	if ok, err := rememberSite(dir, site); ok || err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a folder: %v %v", ok, err)
	}
	// A config folder that cannot be made, because a file is in its way.
	block := filepath.Join(t.TempDir(), "file")
	write(block, "", 0o600)
	if ok, err := rememberSite(filepath.Join(block, "moodlemcp", "config.json"), site); ok || err == nil || !strings.Contains(err.Error(), "cannot write the config file") {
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
