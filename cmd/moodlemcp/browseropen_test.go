// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// logArgsScript stands in for a desktop tool: it writes its arguments,
// one per line, to the file args next to it and ends with code 0.
const logArgsScript = `#!/bin/sh
for a in "$@"; do printf '%s\n' "$a"; done >> "$(dirname "$0")/args"
`

// argsOf is what the stand-ins in dir were called with.
func argsOf(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "args")) //nolint:gosec // the test's own log
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// The address opens in the default browser: xdg-open from the system
// directory first, then the PATH, and only with a graphical session;
// macOS's open and Windows' rundll32 from the system directory only.
func TestOpenURLPerSystem(t *testing.T) {
	t.Parallel()
	const addr = "https://moodle.example.org/admin/tool/mobile/launch.php?a=1&b=2"
	sys := writeStandIn(t, "xdg-open", strings.TrimPrefix(logArgsScript, "#!/bin/sh\n"))
	for _, name := range []string{"open", "rundll32.exe"} {
		if err := writeExecutable(filepath.Join(sys, name), []byte(logArgsScript), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	onPath := writeStandIn(t, "xdg-open", strings.TrimPrefix(logArgsScript, "#!/bin/sh\n"))
	for _, name := range []string{"open", "rundll32.exe"} {
		if err := writeExecutable(filepath.Join(onPath, name), []byte(logArgsScript), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	empty := t.TempDir()

	if err := (desktop{goos: "linux", sys: sys, path: onPath, display: true}).openURL(t.Context(), addr); err != nil {
		t.Fatal(err)
	}
	if got := argsOf(t, sys); got != addr+"\n" {
		t.Errorf("xdg-open got %q", got)
	}
	if err := (desktop{goos: "freebsd", sys: empty, path: onPath, display: true}).openURL(t.Context(), addr); err != nil || argsOf(t, onPath) != addr+"\n" {
		t.Errorf("xdg-open from the PATH: %v %q", err, argsOf(t, onPath))
	}
	if err := (desktop{goos: "linux", sys: sys, path: onPath}).openURL(t.Context(), addr); err == nil {
		t.Error("xdg-open ran without a graphical session")
	}
	if err := (desktop{goos: "darwin", sys: empty, path: onPath}).openURL(t.Context(), addr); err == nil {
		t.Error("macOS: open was taken from the PATH")
	}
	if err := (desktop{goos: "windows", sys: empty, path: onPath}).openURL(t.Context(), addr); err == nil {
		t.Error("Windows: rundll32 was taken from the PATH")
	}
	if err := (desktop{goos: "linux", sys: empty, path: empty, display: true}).openURL(t.Context(), addr); err == nil {
		t.Error("no xdg-open, no error")
	}
	if got := argsOf(t, onPath); got != addr+"\n" {
		t.Errorf("a tool on the PATH ran where it must not: %q", got)
	}

	for goos, want := range map[string]string{
		"darwin":  addr + "\n",
		"windows": "url.dll,FileProtocolHandler\n" + addr + "\n",
	} {
		dir := writeStandIn(t, "open", strings.TrimPrefix(logArgsScript, "#!/bin/sh\n"))
		if err := writeExecutable(filepath.Join(dir, "rundll32.exe"), []byte(logArgsScript), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := (desktop{goos: goos, sys: dir}).openURL(t.Context(), addr); err != nil || argsOf(t, dir) != want {
			t.Errorf("%s: %v %q, want %q", goos, err, argsOf(t, dir), want)
		}
	}

	failing := writeStandIn(t, "xdg-open", "exit 3\n")
	if err := (desktop{goos: "linux", sys: failing, display: true}).openURL(t.Context(), addr); err == nil {
		t.Error("a failing xdg-open is not an error")
	}
}

// login --browser opens the address itself and still prints it; with
// --no-open, or without a browser to open, it only prints it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginOpensTheAddress(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-open", strings.TrimPrefix(logArgsScript, "#!/bin/sh\n"))
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0", "XDG_DATA_HOME": filepath.Join(dir, "data")}
	good := func(pass string) string { return appLink("moodlemcp", siteURL, pass, browserToken, "") + "\n" }

	code, out, errs := runBrowserLogin(t, []string{"--store", "file"}, e, good)
	if code != 0 || !strings.Contains(out, "Logged in") {
		t.Fatalf("login --browser: %d %s %s", code, out, errs)
	}
	m := passportRE.FindStringSubmatch(errs)
	if m == nil {
		t.Fatalf("no address printed: %s", errs)
	}
	if got := argsOf(t, bin); !strings.HasPrefix(got, siteURL+"/admin/tool/mobile/launch.php?") || !strings.Contains(got, "passport="+m[1]+"&") {
		t.Errorf("xdg-open got %q", got)
	}
	if !strings.Contains(errs, "Opened the address in your browser") {
		t.Errorf("no word about the browser: %s", errs)
	}

	before := argsOf(t, bin)
	code, _, errs = runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, good)
	if code != 0 || argsOf(t, bin) != before || strings.Contains(errs, "Opened the address") || !strings.Contains(errs, "launch.php?") {
		t.Errorf("--no-open: %d %s (xdg-open ran: %v)", code, errs, argsOf(t, bin) != before)
	}

	delete(e, "DISPLAY")
	code, _, errs = runBrowserLogin(t, []string{"--store", "file"}, e, good)
	if code != 0 || argsOf(t, bin) != before || !strings.Contains(errs, "open the address above in your browser yourself") {
		t.Errorf("no graphical session: %d %s", code, errs)
	}
}
