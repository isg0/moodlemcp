// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The session's %v and %#v name the site only: a log line or an error
// that prints the session never carries its token.
func TestHostSessionPrintsNoToken(t *testing.T) {
	t.Parallel()
	site, _ := url.Parse("https://moodle.example.org")
	s := &hostSession{site: site, tok: testmoodle.Token, src: "the keyring"}
	for _, got := range []string{fmt.Sprintf("%v", s), fmt.Sprintf("%#v", s), fmt.Sprintf("%s", s)} { //nolint:staticcheck // each verb is the point
		if got != "hostSession{moodle.example.org}" {
			t.Errorf("printed: %q", got)
		}
	}
	if got := fmt.Sprintf("%v", &hostSession{tok: testmoodle.Token}); got != "hostSession{}" {
		t.Errorf("without a site: %q", got)
	}
}

// moodle_login refuses arguments it cannot read instead of signing in to
// the session's site as if no site had been named.
func TestMoodleLoginBadArguments(t *testing.T) {
	t.Parallel()
	site, _ := url.Parse("https://moodle.example.org")
	si := &signIn{ctx: t.Context(), cfg: &config{}, sess: &hostSession{site: site}}
	res, err := si.handle(t.Context(), nil, nil, tools.Request{Args: json.RawMessage(`{"site":5}`)})
	if err == nil || res != nil || si.waiting {
		t.Errorf("a number as site: %+v %v", res, err)
	}
}

// On a site that turned the Moodle app off, moodle_login fails at once
// and says why: it opens no sign-in page that could never come back, and
// the answer is not "could not be reached", which would send the agent to
// try again when only the site's administrators can change it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginSiteWithoutTheApp(t *testing.T) {
	isolate(t)
	srv := configSite(t, map[string]any{"enablewebservices": 0}, "")
	s := startServer(t, []string{"--allow-private-site"}, map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()})
	out := s.call(toolLogin)
	if !strings.Contains(out, `"status":"failed"`) || !strings.Contains(out, "does not let the Moodle app in") ||
		strings.Contains(out, "could not be reached") || strings.Contains(out, "passport=") {
		t.Errorf("moodle_login, app off: %s", out)
	}
}

// moodle_login over a keyring that cannot be read and a default token file
// of another site refuses before it opens the page: the sign-in would
// otherwise overwrite that site's token. The answer names the file and a
// way out, not the generic "could not be reached", and offers no CLI
// --force that would drop the other site's token.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginKeepsAnotherSitesTokenFile(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	def := filepath.Join(dir, "moodlemcp", "token")
	if err := writeTokenFile(def, "other-site-token-0123456789", "https://other.example.org"); err != nil {
		t.Fatal(err)
	}
	e := sessionEnv(f.URL(), writeStandIn(t, "secret-tool", lockedSecretTool))
	s := startServer(t, []string{"--allow-private-site"}, e)
	out := s.call(toolLogin)
	if !strings.Contains(out, `"status":"failed"`) || !strings.Contains(out, def) || !strings.Contains(out, "account of its own") ||
		strings.Contains(out, "could not be reached") || strings.Contains(out, "--force") || strings.Contains(out, "passport=") {
		t.Errorf("moodle_login over another site's file: %s", out)
	}
	if raw, _ := os.ReadFile(def); !strings.HasPrefix(string(raw), "other-site-token-0123456789\n") { //nolint:gosec // the test's own temp dir
		t.Error("the other site's token file changed")
	}
}

// Without a browser that opens, moodle_login still waits and says to give
// the user the address; naming the server's own site is no change of
// site. A link of another sign-in is refused and logged without a token,
// and the sign-in keeps waiting.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMoodleLoginWithoutABrowser(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the moodlemcp:// link handler of this test is the Linux one")
	}
	dir := isolate(t)
	f := testmoodle.New(t)
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	if err := writeExecutable(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}
	s := startServer(t, []string{"--allow-private-site"}, e)
	out := s.callWith(toolLogin, `{"site":"`+f.URL()+`/"}`)
	if !strings.Contains(out, `"status":"waiting"`) || strings.Contains(out, `"browserOpened":true`) || !strings.Contains(out, "Could not open a browser") {
		t.Fatalf("moodle_login without a browser: %s", out)
	}
	code, _, herrs := runCmd(t, []string{"handle-url", appLink("moodlemcp", f.URL(), "0123456789abcdef0123456789abcdef", browserToken, browserPrivate)}, e, "")
	if code != 1 || !strings.Contains(herrs, "another login attempt") {
		t.Errorf("handle-url, another attempt: %d %s", code, herrs)
	}
	waitFor(t, "the note of the refused link", func() bool { return strings.Contains(s.errs.String(), "refused a link from the browser") })
	if again := s.call(toolLogin); !strings.Contains(again, `"status":"waiting"`) {
		t.Errorf("moodle_login after a refused link: %s", again)
	}
	if all := s.errs.String(); strings.Contains(all, browserToken) || strings.Contains(all, browserPrivate) {
		t.Errorf("a token in the log: %s", all)
	}
}
