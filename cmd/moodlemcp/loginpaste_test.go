// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// login --browser --paste registers no link handler and listens for no
// click: on a shared machine the link never goes on a command line.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginPasteOnly(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	run := shortTempDir(t)
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": run}
	code, out, errs := runBrowserLogin(t, []string{"--store", "file", "--no-open", "--paste"}, e, func(p string) string {
		return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n"
	})
	if code != 0 || !strings.Contains(out, "Logged in") {
		t.Fatalf("--paste: %d %s %s", code, out, errs)
	}
	if strings.Contains(errs, "Registered") || strings.Contains(errs, "comes back here by itself") || !strings.Contains(errs, "paste it below") {
		t.Errorf("--paste steps: %s", errs)
	}
	if args := argsOf(t, bin); args != "" {
		t.Errorf("xdg-mime ran: %s", args)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "applications", desktopFileName)); !os.IsNotExist(err) {
		t.Errorf("a desktop file was written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(run, "moodlemcp")); !os.IsNotExist(err) {
		t.Errorf("the handoff directory was made: %v", err)
	}
	var help strings.Builder
	usage(&help)
	if !strings.Contains(help.String(), "--paste") {
		t.Error("the help does not name --paste")
	}
}
