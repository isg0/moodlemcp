// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A desktop file of moodlemcp's name that moodlemcp did not write is not
// overwritten, and the default is left as it is.
func TestLinkHandlerLeavesAForeignDesktopFile(t *testing.T) {
	t.Parallel()
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	data := filepath.Join(t.TempDir(), "data")
	file := filepath.Join(data, "applications", desktopFileName)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	const foreign = "[Desktop Entry]\nName=mine\nExec=/usr/bin/other %u\nMimeType=x-scheme-handler/moodlemcp;\n"
	if err := os.WriteFile(file, []byte(foreign), 0o600); err != nil {
		t.Fatal(err)
	}
	d := desktop{goos: "linux", path: bin, display: true, dataHome: data, exe: "/opt/moodlemcp/moodlemcp"}
	if changed, err := d.ensureLinkHandler(t.Context()); changed || !errors.Is(err, errLinkForeign) {
		t.Errorf("foreign file: %v %v", changed, err)
	}
	if b, _ := os.ReadFile(file); string(b) != foreign { //nolint:gosec // the test's own temp dir
		t.Errorf("the foreign file was changed: %s", b)
	}
	if strings.Contains(argsOf(t, bin), "default ") {
		t.Errorf("xdg-mime ran: %s", argsOf(t, bin))
	}
}

// xdgMimeShadowScript stands in for xdg-mime on a desktop where a list
// that comes first names another handler: "default" is taken, "query"
// still answers the other one.
const xdgMimeShadowScript = `d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args"
case $1 in
default) exit 0 ;;
query) echo other.desktop ;;
*) exit 2 ;;
esac
`

// When xdg-mime keeps answering another handler, the login says so in
// one line and says "Registered" only when it wrote the desktop file.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginNamesAShadowedHandler(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-mime", xdgMimeShadowScript)
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}
	paste := func(p string) string { return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n" }

	code, _, errs := runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, paste)
	if code != 0 || strings.Count(errs, "Registered moodlemcp:// links") != 1 || strings.Count(errs, "Another program answers moodlemcp:// links") != 1 {
		t.Fatalf("first login: %d %s", code, errs)
	}
	code, _, errs = runBrowserLogin(t, []string{"--store", "file", "--no-open", "--force"}, e, paste)
	if code != 0 || strings.Contains(errs, "Registered") || strings.Count(errs, "Another program answers moodlemcp:// links") != 1 {
		t.Errorf("second login: %d %s", code, errs)
	}
}
