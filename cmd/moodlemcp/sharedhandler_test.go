// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The plugin's binary and an installed one share one link handler: a
// moodlemcp handler whose program is still there stays, whichever binary
// wrote it; one whose program is gone is written anew.
func TestLinkHandlerIsShared(t *testing.T) {
	t.Parallel()
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	data := filepath.Join(t.TempDir(), "data")
	installed := filepath.Join(t.TempDir(), "my bin", "moodlemcp")
	if err := os.MkdirAll(filepath.Dir(installed), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(installed, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(data, "applications", desktopFileName)
	cli := desktop{goos: "linux", path: bin, display: true, dataHome: data, exe: installed}
	if changed, err := cli.ensureLinkHandler(t.Context()); err != nil || !changed {
		t.Fatalf("the installed binary: %v %v", changed, err)
	}
	before, _ := os.ReadFile(file) //nolint:gosec // the test's own temp dir
	plugin := cli
	plugin.exe = "/plugins/data/bin/release-9.9.9/moodlemcp-linux-amd64"
	if changed, err := plugin.ensureLinkHandler(t.Context()); err != nil || changed {
		t.Errorf("the plugin with the installed binary's handler: %v %v", changed, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) { //nolint:gosec // the test's own temp dir
		t.Errorf("the handler was rewritten: %s", after)
	}
	// The installed binary is gone: the plugin takes the handler over.
	if err := os.Remove(installed); err != nil {
		t.Fatal(err)
	}
	if changed, err := plugin.ensureLinkHandler(t.Context()); err != nil || !changed {
		t.Errorf("after the installed binary went: %v %v", changed, err)
	}
	if after, _ := os.ReadFile(file); !strings.Contains(string(after), "Exec="+plugin.exe+" handle-url %u") { //nolint:gosec // the test's own temp dir
		t.Errorf("not taken over: %s", after)
	}
	// An applications directory that cannot be written says so.
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ro := cli
	ro.dataHome = blocked
	if _, err := ro.ensureLinkHandler(t.Context()); err != errLinkReadOnly { //nolint:errorlint // a fixed error value
		t.Errorf("read-only: %v", err)
	}
}

// desktopExec reads back every path desktopEntry writes.
func TestDesktopExecRoundTrip(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"/usr/bin/moodlemcp", "/home/u/My Apps/moodlemcp", `/o"dd/$x/\b/100%/moodlemcp`, "/a/`b`/m"} {
		entry, err := desktopEntry(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := desktopExec([]byte(entry)); got != p {
			t.Errorf("%q: read back %q", p, got)
		}
	}
	for _, bad := range []string{"[Desktop Entry]\n", "Exec=/x other %u\n", "Exec=\"/x handle-url %u\n"} {
		if got := desktopExec([]byte(bad)); got != "" {
			t.Errorf("%q: %q", bad, got)
		}
	}
	if runnable("relative/moodlemcp") || runnable("/nonexistent/moodlemcp") {
		t.Error("runnable")
	}
}

// Windows: another moodlemcp's command whose program is there stays.
func TestRegistryHandlerIsShared(t *testing.T) {
	t.Parallel()
	sys := writeStandIn(t, "reg.exe", strings.TrimPrefix(regScript, "#!/bin/sh\n"))
	installed := filepath.Join(t.TempDir(), "moodlemcp.exe")
	if err := os.WriteFile(installed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d := desktop{goos: "windows", sys: sys, exe: installed}
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	d.exe = `C:\plugins\moodlemcp-windows-amd64.exe`
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || changed {
		t.Errorf("the plugin with the installed binary's command: %v %v", changed, err)
	}
}
