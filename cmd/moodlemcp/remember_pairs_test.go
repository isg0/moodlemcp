// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// configWith writes the default login's config file and returns its path.
func configWith(t *testing.T, dir, text string) string {
	t.Helper()
	p := filepath.Join(dir, "moodlemcp", "config.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // test: a path in the test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The config file's token file and its site belong together: a start for
// another site is saved only when the token file is for that site, or a
// later start with empty settings would send one site's token to the
// other.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeKeepsTheSiteOfTheConfigTokenFile(t *testing.T) {
	first, second := testmoodle.New(t).URL(), testmoodle.New(t).URL()
	for _, c := range []struct {
		name, site, line string // the file's site, the token file's site line
		envToken         string
		missing          bool // the token file does not exist
		saved            string
	}{
		{name: "unnamed token of the first site", site: first, envToken: testmoodle.Token, saved: first},
		{name: "unnamed token, sent to the second site once", site: first, saved: first},
		{name: "token of the first site", site: first, line: first, envToken: testmoodle.Token, saved: first},
		{name: "token of the second site", site: first, line: second, saved: second},
		{name: "no site, another token", envToken: testmoodle.Token},
		{name: "no site, this token", saved: second},
		{name: "no token file", site: first, missing: true, saved: first},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := isolate(t)
			tok := filepath.Join(dir, "own.token")
			if !c.missing {
				if err := writeTokenFile(tok, testmoodle.Token, c.line); err != nil {
					t.Fatal(err)
				}
			}
			text := `{"allowPrivateSite": true, "tokenFile": ` + jsonText(tok)
			if c.site != "" {
				text += `, "site": ` + jsonText(c.site)
			}
			p := configWith(t, dir, text+"}")
			e := map[string]string{"PATH": t.TempDir(), "MOODLE_URL": second, "MOODLE_TOKEN": c.envToken}
			if code, _, errs := runCmd(t, nil, e, ""); code != 0 {
				t.Fatalf("serve: %d %s", code, errs)
			}
			var got config
			if err := readConfigFile(p, &got); err != nil || got.Site != c.saved {
				t.Errorf("the saved site: %q %v, want %q", got.Site, err, c.saved)
			}
		})
	}
}

// A relative data folder is saved as an absolute path: the next start may
// run in another directory. One the config file gave stays as written.
func TestServeSavesAnAbsoluteDataFolder(t *testing.T) {
	dir := isolate(t)
	work := t.TempDir()
	t.Chdir(work)
	work, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	p := configWith(t, dir, "{}")
	runServe := func(e map[string]string) string {
		e["PATH"] = t.TempDir()
		code, _, errs := runCmd(t, nil, e, "")
		if code != 0 {
			t.Fatalf("serve: %d %s", code, errs)
		}
		return errs
	}
	runServe(map[string]string{"MOODLEMCP_DATA_DIR": "."})
	var got config
	if err := readConfigFile(p, &got); err != nil || got.DataDir != work {
		t.Errorf("the saved folder: %q %v, want %q", got.DataDir, err, work)
	}
	own := `{"dataDir": "."}`
	configWith(t, dir, own)
	runServe(map[string]string{})
	if text := readText(t, p); text != own {
		t.Errorf("the user's own folder was rewritten: %s", text)
	}
}

// A saved data folder that is gone does not stop the server, which would
// take the sign-in away too; a folder a setting names still does.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeStartsWithoutASavedFolderThatIsGone(t *testing.T) {
	dir := isolate(t)
	gone := filepath.Join(dir, "gone")
	configWith(t, dir, `{"dataDir": `+jsonText(gone)+`}`)
	e := map[string]string{"PATH": t.TempDir()}
	code, _, errs := runCmd(t, nil, e, "")
	if code != 0 || !strings.Contains(errs, "starting without the config file's data folder") || !strings.Contains(errs, "does not exist") {
		t.Errorf("a saved folder that is gone: %d %s", code, errs)
	}
	e["MOODLEMCP_DATA_DIR"] = gone
	if code, _, errs := runCmd(t, nil, e, ""); code == 0 || !strings.Contains(errs, "does not exist") {
		t.Errorf("a setting's folder that is gone: %d %s", code, errs)
	}
	delete(e, "MOODLEMCP_DATA_DIR")
	if code, _, errs := runCmd(t, []string{"--data-dir", gone}, e, ""); code == 0 || !strings.Contains(errs, "does not exist") {
		t.Errorf("a flag's folder that is gone: %d %s", code, errs)
	}
}

// A sign-in proves the address, so its site is saved also when the site
// does not answer the public configuration request; a token the user
// brought does not. A site the file names already needs no note.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestSignInSavesASiteWithoutPublicConfig(t *testing.T) {
	dir := isolate(t)
	silent := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(silent.Close)
	p := configWith(t, dir, "{}")
	store := func(signedIn bool) string {
		c, err := loadConfig(t.Context(), []string{"--allow-private-site", "--site", silent.URL}, envOf(map[string]string{"PATH": t.TempDir()}), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := save(t.Context(), c, target{file: filepath.Join(dir, "t"), bind: c.siteKey()}, testmoodle.Token, signedIn, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if out := store(false); !strings.Contains(out, "the site is not saved") || readText(t, p) != "{}" {
		t.Errorf("a token the user brought: %s", out)
	}
	if out := store(true); !strings.Contains(out, "Saved the site in "+p) || !strings.Contains(readText(t, p), silent.URL) {
		t.Errorf("a sign-in: %s", out)
	}
	if out := store(false); strings.Contains(out, "the site is not saved") {
		t.Errorf("a site the file names: %s", out)
	}
}

// Every command a named account's messages give carries --account: run
// without it, the command would replace the default login's token.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAccountHintsNameTheAccount(t *testing.T) {
	isolate(t)
	if got := noTokenHintFor(""); got != noTokenHint {
		t.Errorf("the default login's hint: %s", got)
	}
	if got := noTokenHintFor("tutor"); !strings.Contains(got, `login --browser --site URL --account tutor"`) {
		t.Errorf("an account's hint: %s", got)
	}
	for account, want := range map[string]bool{"": false, "tutor": true} {
		c, err := loadConfig(t.Context(), []string{"--site", "https://moodle.example.org", "--account", account}, envOf(map[string]string{"PATH": t.TempDir()}), nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.token(); err == nil || strings.Contains(err.Error(), "add --account tutor to these commands") != want {
			t.Errorf("account %q without a token: %v", account, err)
		}
	}
}

// A client that passes an unset setting on as its placeholder leaves it
// unset; any other text stays what it is.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestUnfilledPlaceholderIsUnset(t *testing.T) {
	isolate(t)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org"}
	for _, k := range []string{"MOODLEMCP_ACCOUNT", "MOODLE_TOKEN", "MOODLEMCP_DATA_DIR"} {
		e[k] = "${" + k + "}"
	}
	c, err := loadConfig(t.Context(), nil, envOf(e), nil)
	if err != nil || c.account != "" || c.tokenValue != "" || c.DataDir != "" || c.Site != e["MOODLE_URL"] {
		t.Errorf("unfilled settings: %v %+v", err, c)
	}
	e["MOODLEMCP_ACCOUNT"] = "${OTHER}"
	if _, err := loadConfig(t.Context(), nil, envOf(e), nil); err == nil {
		t.Error("another text was taken for an unset account")
	}
}
