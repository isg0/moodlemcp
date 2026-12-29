// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/mcpserver"
)

// A named account keeps its config file and token file in a folder of its
// own: the default login next to it stays untouched, and a run of the
// account finds its own site and token.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAccountHasItsOwnFiles(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	own := filepath.Join(dir, "moodlemcp", "accounts", "tutor")
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLEMCP_ACCOUNT": "tutor", "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, filepath.Join(own, "token")) || !strings.Contains(out, "Saved the site in "+filepath.Join(own, "config.last-site")) {
		t.Fatalf("token set of an account: %d %s %s", code, out, errs)
	}
	for _, p := range []string{filepath.Join(dir, "moodlemcp", "token"), filepath.Join(dir, "moodlemcp", "config.last-site")} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the default login's %s was touched: %v", p, err)
		}
	}
	c, err := loadConfig(t.Context(), []string{"--allow-private-site", "--account", "tutor"}, envOf(map[string]string{}), nil)
	if err != nil || c.Site != f.URL() {
		t.Fatalf("a run of the account: %v %+v", err, c)
	}
	if tok, err := c.token(); err != nil || tok != testmoodle.Token {
		t.Errorf("the account's token: %v", err)
	}
	if _, err := loadConfig(t.Context(), nil, envOf(map[string]string{}), nil); !errors.Is(err, errNoSite) {
		t.Errorf("the default login found the account's site: %v", err)
	}
}

// An account name becomes a folder and part of the keyring's service
// name: anything but lowercase letters, digits, - and _ is refused, and
// so are the device names Windows reserves.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAccountNameIsChecked(t *testing.T) {
	isolate(t)
	for _, c := range []struct {
		args []string
		env  map[string]string
	}{
		{[]string{"check", "--account", "a b"}, nil},
		{[]string{"check"}, map[string]string{"MOODLEMCP_ACCOUNT": "../up"}},
		{[]string{"check", "--account", "-x"}, nil},
		{[]string{"check", "--account", strings.Repeat("a", 33)}, nil},
		{[]string{"check", "--account", "Tutor"}, nil},
	} {
		code, _, errs := runCmd(t, c.args, c.env, "")
		if code != 2 || !strings.Contains(errs, "may hold only lowercase letters, digits, - and _") {
			t.Errorf("%v %v: %d %s", c.args, c.env, code, errs)
		}
	}
	for _, name := range []string{"con", "nul", "com1", "lpt9"} {
		if err := checkAccount(name); err == nil || !strings.Contains(err.Error(), "Windows reserves") {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "tutor", "lehre_2", "a-b", "console", strings.Repeat("a", 32)} {
		if err := checkAccount(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}

// The server saves the site and the data folder it started with in the
// account's config file, so a start whose settings arrive empty has them;
// moodle_login names the account, also in the command it hands over.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeRemembersItsSettings(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	data := t.TempDir()
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLEMCP_DATA_DIR": data, "MOODLEMCP_ACCOUNT": "tutor",
		"PATH": t.TempDir(), "XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}
	s := startServer(t, []string{"--allow-private-site"}, e)
	out := s.call(toolLogin)
	if !strings.Contains(out, `"account":"tutor"`) || !strings.Contains(out, "--account tutor") {
		t.Errorf("moodle_login of an account: %s", out)
	}
	if !strings.Contains(s.errs.String(), "saved settings in the config file") || !strings.Contains(s.errs.String(), "account=tutor") {
		t.Errorf("the start log: %s", s.errs.String())
	}
	// The site is saved in the background, once it answered like a Moodle.
	cfg := filepath.Join(dir, "moodlemcp", "accounts", "tutor", "config.json")
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if raw, _ := os.ReadFile(cfg); strings.Contains(string(raw), `"site"`) { //nolint:gosec // test: a path in the test's own temp dir
			break
		}
	}
	c, err := loadConfig(t.Context(), []string{"--allow-private-site"}, envOf(map[string]string{"MOODLEMCP_ACCOUNT": "tutor"}), nil)
	if err != nil || c.Site != f.URL() || c.DataDir != data {
		t.Errorf("a start without settings: %v %+v", err, c)
	}
	if c.cfgPath != cfg {
		t.Errorf("the account's config file: %s", c.cfgPath)
	}
}

// A site that does not answer like a Moodle is not saved at the start;
// the data folder, a local folder, is.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeSavesOnlyAMoodleSite(t *testing.T) {
	dir := isolate(t)
	notMoodle := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(notMoodle.Close)
	data := t.TempDir()
	t.Run("serve", func(t *testing.T) {
		s := startServer(t, []string{"--allow-private-site"}, map[string]string{"MOODLE_URL": notMoodle.URL, "MOODLEMCP_DATA_DIR": data,
			"PATH": t.TempDir(), "XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)})
		s.call("moodle_list_functions")
	}) // the server has stopped, and its background check with it
	raw, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "config.json")) //nolint:gosec // test: a path in the test's own temp dir
	if err != nil || strings.Contains(string(raw), `"site"`) || !strings.Contains(string(raw), `"dataDir"`) {
		t.Errorf("the config file: %q %v", raw, err)
	}
}

// Each account's keyring entries have a service of their own, and only a
// named account changes the server instructions.
func TestAccountKeyringAndInstructions(t *testing.T) {
	t.Parallel()
	k := &keyring{}
	if k.svc() != "moodlemcp" || k.labelNote() != "" {
		t.Errorf("the default account: %q %q", k.svc(), k.labelNote())
	}
	k.account = "tutor"
	if k.svc() != "moodlemcp/tutor" || k.labelNote() != " (account tutor)" {
		t.Errorf("a named account: %q %q", k.svc(), k.labelNote())
	}
	if instructionsFor("") != "" {
		t.Error("the default account changes the instructions")
	}
	if got := instructionsFor("tutor"); !strings.HasPrefix(got, mcpserver.DefaultInstructions) || !strings.Contains(got, `account "tutor"`) {
		t.Errorf("a named account's instructions: %s", got)
	}
	if (&config{}).accountName() != "default" || (&config{account: "tutor"}).accountName() != "tutor" || accountFlag("") != "" {
		t.Error("accountName or accountFlag")
	}
}

// A stand-in that answers the public configuration's shape but names
// another site is no Moodle for saving.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestIsMoodleWantsItsOwnRoot(t *testing.T) {
	isolate(t)
	cfg := &config{AllowPrivateSite: true}
	for root, want := range map[string]bool{"": true, "https://moodle.example.org": false} {
		srv := configSite(t, nil, root)
		u, _ := url.Parse(srv.URL)
		if got := isMoodle(t.Context(), cfg, u); got != want {
			t.Errorf("root %q: %v, want %v", root, got, want)
		}
	}
	off := configSite(t, map[string]any{"enablemobilewebservice": 0}, "")
	if u, _ := url.Parse(off.URL); !isMoodle(t.Context(), cfg, u) {
		t.Error("a Moodle that turned the app off")
	}
}
