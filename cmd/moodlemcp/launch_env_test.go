// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The launcher's helpers (the version check of a dist binary, curl,
// minisign, the Go build) never see the tokens in the environment; only
// the server the launcher hands over to gets them.

// tokenEnv are the token variables of a plugin start.
var tokenEnv = []string{"MOODLE_TOKEN=moodle-token-should-not-leak", "MOODLEMCP_HTTP_TOKEN=http-token-should-not-leak",
	"MOODLEMCP_GITLAB_TOKEN=gitlab-token-should-not-leak"}

// sawTokens is a stand-in body line that logs to $LEAK_LOG when a token
// variable reaches it.
//
//nolint:gosec // a stand-in script line, no credential
const sawTokens = `[ -n "${MOODLE_TOKEN:-}${MOODLEMCP_HTTP_TOKEN:-}${MOODLEMCP_GITLAB_TOKEN:-}" ] && printf '%s\n' "$(basename "$0") $*" >>"$LEAK_LOG"
`

// serverSees is a stand-in server that prints which tokens it got.
const serverSees = "#!/bin/sh\n" + `if [ "$1" = version ]; then
	` + sawTokens + `	echo "moodlemcp 1.2.3"; exit 0
fi
echo "server ${MOODLE_TOKEN:+moodle} ${MOODLEMCP_HTTP_TOKEN:+http}"
`

func leaks(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log) //nolint:gosec // the test's own log
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestLauncherHelpersGetNoTokens(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	name := "moodlemcp-" + plat
	log := filepath.Join(t.TempDir(), "leaks")

	// A dist binary of the wanted version: its version check gets no
	// token, the server it starts gets them.
	root := fakeRoot(t)
	writeExec(t, filepath.Join(root, "dist", name), serverSees)
	if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(name, serverSees)), 0o600); err != nil {
		t.Fatal(err)
	}
	env := cleanEnv(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "LEAK_LOG=" + log}, tokenEnv...)...)
	if out, errs, err := launch(t, root, env, "serve"); err != nil || out != "server moodle http\n" {
		t.Errorf("dist: %v %q %s", err, out, errs)
	}

	// A download: curl gets no token in its environment.
	if curl, err := exec.LookPath("curl"); err == nil {
		rel := newRelease(t, "1.2.3", "")
		rel.set("SHA256SUMS", sumsFor(name, serverSees))
		rel.set(name, serverSees)
		path := standIns(t, map[string]string{"curl": "#!/bin/sh\n" + sawTokens + "exec '" + curl + "' \"$@\"\n"})
		root := fakeRoot(t)
		env := rel.env(root, t.TempDir(), append([]string{"MOODLEMCP_VERSION=1.2.3", "PATH=" + path, "LEAK_LOG=" + log}, tokenEnv...)...)
		if out, errs, err := launch(t, root, env, "serve"); err != nil || out != "server moodle http\n" {
			t.Errorf("download: %v %q %s", err, out, errs)
		}
	}

	// A source build: go gets no token.
	root = fakeRoot(t)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeGo := "#!/bin/sh\n" + sawTokens + "out=\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
		"cat >\"$out\" <<'EOS'\n" + serverSees + "EOS\nchmod 755 \"$out\"\n"
	env = cleanEnv(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + t.TempDir(), "MOODLEMCP_VERSION=source", "LEAK_LOG=" + log,
		"PATH=" + standIns(t, map[string]string{"go": fakeGo})}, tokenEnv...)...)
	if out, errs, err := launch(t, root, env, "serve"); err != nil || out != "server moodle http\n" {
		t.Errorf("source build: %v %q %s", err, out, errs)
	}
	if got := leaks(t, log); got != "" {
		t.Errorf("a launcher helper got a token:\n%s", got)
	}
}

func TestLaunchPS1HelpersGetNoTokens(t *testing.T) {
	t.Parallel()
	pwshPath(t)
	log := filepath.Join(t.TempDir(), "leaks")
	root := psRoot(t)
	writeExec(t, filepath.Join(root, "dist", psName()), serverSees)
	if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(psName(), serverSees)), 0o600); err != nil {
		t.Fatal(err)
	}
	env := cleanEnv(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "LEAK_LOG=" + log}, tokenEnv...)...)
	if out, errs, err := launchPS(t, root, env, "serve"); err != nil || out != "server moodle http\n" {
		t.Errorf("dist: %v %q %s", err, out, errs)
	}
	root = psRoot(t)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fakeGo := "#!/bin/sh\n" + sawTokens + "out=\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
		"cat >\"$out\" <<'EOS'\n" + serverSees + "EOS\nchmod 755 \"$out\"\n"
	env = cleanEnv(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + t.TempDir(), "MOODLEMCP_VERSION=source", "LEAK_LOG=" + log,
		"PATH=" + standIns(t, map[string]string{"go": fakeGo})}, tokenEnv...)...)
	if out, errs, err := launchPS(t, root, env, "serve"); err != nil || out != "server moodle http\n" {
		t.Errorf("source build: %v %q %s", err, out, errs)
	}
	if got := leaks(t, log); got != "" {
		t.Errorf("a launcher helper got a token:\n%s", got)
	}
	if strings.Contains(leaks(t, log), "should-not-leak") {
		t.Error("a token value reached the log")
	}
}
