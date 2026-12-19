// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// lockedSecretTool stands in for secret-tool on a keyring it cannot
// read: every call fails with a message on stderr, as libsecret's tool
// does for a locked collection or a missing service.
//
//nolint:gosec // a stand-in script, no credential
const lockedSecretTool = `cat > /dev/null
echo "secret-tool: Cannot get secret of a locked object" >&2
exit 1
`

// sessionEnv is a run environment with a session bus (the address is
// never dialed: the keyring tool is a stand-in).
func sessionEnv(site, path string) map[string]string {
	return map[string]string{"MOODLE_URL": site, "PATH": path, "DBUS_SESSION_BUS_ADDRESS": testBus}
}

// A keyring that cannot be read is not "no token": the error says the
// keyring is locked or not running.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestALockedKeyringIsNotNoToken(t *testing.T) {
	isolate(t)
	e := sessionEnv("https://moodle.example.org", writeStandIn(t, "secret-tool", lockedSecretTool))
	code, _, errs := runCmd(t, []string{"check"}, e, "")
	if code != 2 || !strings.Contains(errs, "could not be read") || !strings.Contains(errs, "locked") {
		t.Errorf("check with a locked keyring: %d %s", code, errs)
	}
	code, out, _ := runCmd(t, []string{"token", "status"}, e, "")
	if code != 0 || !strings.Contains(out, "could not be read") || strings.Contains(out, "no token for") {
		t.Errorf("status with a locked keyring: %d %s", code, out)
	}
}

// token delete goes on past a keyring that fails and removes the default
// token file all the same, then reports the failure; a token file the
// user names is removed only with --store file.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenDeleteKeepsGoingAndKeepsNamedFiles(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	e := sessionEnv(f.URL(), t.TempDir())
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token); code != 0 {
		t.Fatalf("token set: %s", errs)
	}
	def := filepath.Join(dir, "moodlemcp", "token")
	e["PATH"] = writeStandIn(t, "secret-tool", lockedSecretTool)
	code, out, errs := runCmd(t, []string{"token", "delete", "--allow-private-site"}, e, "")
	if _, err := os.Stat(def); code != 1 || !os.IsNotExist(err) || !strings.Contains(out, "Removed the token from the token file") || !strings.Contains(errs, "keyring") {
		t.Errorf("delete past a failing keyring: %d %q %q (file: %v)", code, out, errs, err)
	}
	named := tokenFile(t, t.TempDir(), 0o600)
	e["MOODLE_TOKEN_FILE"] = named
	e["PATH"] = t.TempDir()
	code, out, _ = runCmd(t, []string{"token", "delete", "--allow-private-site"}, e, "")
	if _, err := os.Stat(named); code != 0 || err != nil || !strings.Contains(out, "--store file") {
		t.Errorf("delete without --store removed a named token file: %d %s (file: %v)", code, out, err)
	}
	code, out, _ = runCmd(t, []string{"token", "delete", "--store", "file", "--allow-private-site"}, e, "")
	if _, err := os.Stat(named); code != 0 || !os.IsNotExist(err) {
		t.Errorf("delete --store file kept the named token file: %d %s (file: %v)", code, out, err)
	}
}

// testBus is a session bus address for a run environment; it is never
// dialed (the keyring tools are stand-ins).
const testBus = "unix:path=/nonexistent/bus"

// Without a session bus (a server, a container, an SSH login) the
// keyring is skipped, not asked: the tool is never run, token status
// says why, and token set uses the token file.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestNoSessionBusSkipsTheKeyring(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("the session bus rule is for secret-tool (Linux and the BSDs)")
	}
	dir := isolate(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": k.dir, "XDG_RUNTIME_DIR": t.TempDir()}
	code, out, _ := runCmd(t, []string{"token", "status"}, e, "")
	if code != 0 || !strings.Contains(out, "no desktop session") {
		t.Errorf("status without a session bus: %d %s", code, out)
	}
	code, out, errs := runCmd(t, []string{"token", "set"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, filepath.Join(dir, "moodlemcp", "token")) {
		t.Errorf("set without a session bus: %d %s %s", code, out, errs)
	}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "no desktop session") {
		t.Errorf("set --store keyring without a session bus: %d %s", code, errs)
	}
	if seen := k.logs(t); seen != "" {
		t.Errorf("the keyring tool ran without a session bus:\n%s", seen)
	}
	// $XDG_RUNTIME_DIR/bus (systemd's user bus) is a session bus too.
	rt := t.TempDir()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(rt, "bus"))
	if err != nil {
		t.Skipf("no unix socket here: %v", err)
	}
	defer func() { _ = l.Close() }()
	e["XDG_RUNTIME_DIR"] = rt
	if code, out, _ := runCmd(t, []string{"token", "status"}, e, ""); code != 0 || strings.Contains(out, "no desktop session") {
		t.Errorf("status with $XDG_RUNTIME_DIR/bus: %d %s", code, out)
	}
}

// When the keyring is there but cannot be read, token set and login
// without --store use the token file and say so, before any password is
// asked.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAnUnreadableKeyringFallsBackToTheFile(t *testing.T) {
	dir := isolate(t)
	e := sessionEnv("https://moodle.example.org", writeStandIn(t, "secret-tool", lockedSecretTool))
	code, out, errs := runCmd(t, []string{"token", "set"}, e, testmoodle.Token)
	if code != 0 || !strings.Contains(out, filepath.Join(dir, "moodlemcp", "token")) || !strings.Contains(errs, "could not be read") {
		t.Errorf("set with a locked keyring: %d %s %s", code, out, errs)
	}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "could not be read") {
		t.Errorf("set --store keyring with a locked keyring: %d %s", code, errs)
	}
}

// At the server's start the keyring gets a shorter wait than in a
// command, and a keyring that does not answer is a fixed error, not a
// hang: the tool's own children cannot hold the start either.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestASlowKeyringEndsTheStartWithAnError(t *testing.T) {
	isolate(t)
	if keyringStartTimeout >= keyringTimeout || keyringStartTimeout > 25*time.Second {
		t.Errorf("start wait %v, command wait %v", keyringStartTimeout, keyringTimeout)
	}
	e := sessionEnv("https://moodle.example.org", writeStandIn(t, "secret-tool", "sleep 30 &\nsleep 30\n"))
	c, err := loadConfig(t.Context(), nil, envOf(e), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = newApp(ctx, c, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Errorf("a slow keyring: %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the start waited %v", d)
	}
}

// The keyring tool gets none of the token variables, the launcher's
// MOODLEMCP_GITHUB_TOKEN included; the generic GITHUB_TOKEN is not one of
// ours and stays.
func TestKeyringToolGetsNoTokenVariables(t *testing.T) {
	for _, k := range []string{"MOODLE_TOKEN", "MOODLEMCP_HTTP_TOKEN", "MOODLEMCP_GITHUB_TOKEN"} {
		t.Setenv(k, "child-env-token-0123")
	}
	t.Setenv("GITHUB_TOKEN", "generic-0123")
	env := childEnv()
	for _, kv := range env {
		if strings.Contains(kv, "child-env-token-") {
			t.Errorf("the keyring tool gets %s", kv)
		}
	}
	if !slices.Contains(env, "GITHUB_TOKEN=generic-0123") {
		t.Error("childEnv dropped a variable that is not ours")
	}
}
