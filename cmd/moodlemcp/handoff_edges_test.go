// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The handoff directory per system: the runtime directory first, then
// the cache; %LocalAppData% on Windows; none without a home.
func TestHandoffDir(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the paths are Unix paths")
	}
	e := envOf(map[string]string{"XDG_RUNTIME_DIR": "/run/user/7", "XDG_CACHE_HOME": "/c", "LocalAppData": "/L"})
	none := envOf(nil)
	for name, c := range map[string]struct {
		goos string
		get  env
		home string
		want string
	}{
		"runtime dir":    {"linux", e, "/h", "/run/user/7/moodlemcp"},
		"cache dir":      {"linux", envOf(map[string]string{"XDG_CACHE_HOME": "/c"}), "/h", "/c/moodlemcp"},
		"home cache":     {"freebsd", none, "/h", "/h/.cache/moodlemcp"},
		"macOS":          {"darwin", none, "/h", "/h/Library/Caches/moodlemcp"},
		"Windows":        {"windows", e, "/h", "/L/moodlemcp"},
		"no home":        {"linux", none, "", ""},
		"relative cache": {"linux", envOf(map[string]string{"XDG_CACHE_HOME": "c"}), "", ""},
	} {
		if got := handoffDir(c.goos, c.get, c.home); got != filepath.FromSlash(c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if defaultSystemToolDir("windows") != `C:\Windows\System32` || defaultSystemToolDir("linux") != "/usr/bin" {
		t.Error("system tool directory")
	}
	d := newDesktop(envOf(map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_DATA_HOME": "/d", "PATH": "/p"}))
	if !d.display || d.dataHome != "/d" || d.path != "/p" || d.sys != systemToolDir || !filepath.IsAbs(d.exe) {
		t.Errorf("newDesktop: %+v", d)
	}
}

// The listener refuses a directory it cannot make private and a socket
// path that is a directory.
func TestHandoffListenerRefuses(t *testing.T) {
	t.Parallel()
	root := shortTempDir(t)
	file := filepath.Join(root, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenHandoff(t.Context(), file); !errors.Is(err, errHandoffDir) {
		t.Errorf("a file: %v", err)
	}
	dir := filepath.Join(root, "d")
	if err := os.MkdirAll(filepath.Join(dir, handoffSocket), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := listenHandoff(t.Context(), dir); !errors.Is(err, errHandoffDir) {
		t.Errorf("a directory at the socket's path: %v", err)
	}
}

// handle-url sends nothing to a directory others may open, and refuses
// what is no link before it connects.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestHandleURLRefuses(t *testing.T) {
	isolate(t)
	run := shortTempDir(t)
	open := filepath.Join(run, "moodlemcp")
	if err := os.MkdirAll(open, 0o755); err != nil { //nolint:gosec // too open on purpose
		t.Fatal(err)
	}
	if err := os.Chmod(open, 0o755); err != nil { //nolint:gosec // too open on purpose
		t.Fatal(err)
	}
	e := map[string]string{"XDG_RUNTIME_DIR": run}
	if code, _, errs := runCmd(t, []string{"handle-url", "moodlemcp://token=abc"}, e, ""); code != 1 || !strings.Contains(errs, "no moodlemcp login is waiting") {
		t.Errorf("open directory: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"handle-url", "moodlemcp://a\nb"}, e, ""); code != 1 || !strings.Contains(errs, "not the app link") {
		t.Errorf("a line break: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"handle-url", "a", "b"}, e, ""); code != 2 || !strings.Contains(errs, "handle-url takes one link") {
		t.Errorf("two arguments: %d %s", code, errs)
	}
}

// A second login while one waits for a click keeps the paste only.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginWhileAnotherWaits(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	run := shortTempDir(t)
	ln, err := listenHandoff(t.Context(), filepath.Join(run, "moodlemcp"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": run}
	code, _, errs := runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, func(p string) string {
		return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n"
	})
	if code != 0 || !strings.Contains(errs, "another moodlemcp login is waiting for a click already") || !strings.Contains(errs, "It holds your token") {
		t.Errorf("second login: %d %s", code, errs)
	}
}

// Removing the handler where there is none, or none that moodlemcp may
// remove.
func TestUnregisterEdges(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := unregisterLinks(t.Context(), desktop{goos: "darwin"}, &out); err != nil || !strings.Contains(out.String(), "No moodlemcp:// link handler was registered") {
		t.Errorf("macOS: %v %s", err, out.String())
	}
	if err := unregisterLinks(t.Context(), desktop{goos: "linux"}, &out); !errors.Is(err, errLinkNoDir) {
		t.Errorf("no data dir: %v", err)
	}
	if _, err := (desktop{goos: "windows", sys: t.TempDir()}).removeLinkHandler(t.Context()); !errors.Is(err, errLinkNoReg) {
		t.Errorf("Windows without reg.exe: %v", err)
	}
	for _, exe := range []string{"", `C:\a"b\moodlemcp.exe`} {
		if _, err := (desktop{goos: "windows", exe: exe}).regCommand(); !errors.Is(err, errLinkNoBinary) {
			t.Errorf("%q: %v", exe, err)
		}
	}
	failing := writeStandIn(t, "reg.exe", "exit 1\n")
	if changed, err := (desktop{goos: "windows", sys: failing, exe: `C:\moodlemcp.exe`}).ensureLinkHandler(t.Context()); changed || !errors.Is(err, errLinkFailed) {
		t.Errorf("a failing reg.exe: %v %v", changed, err)
	}
	badMime := writeStandIn(t, "xdg-mime", "exit 4\n")
	d := desktop{goos: "linux", path: badMime, display: true, dataHome: filepath.Join(t.TempDir(), "data"), exe: "/usr/bin/moodlemcp"}
	if changed, err := d.ensureLinkHandler(t.Context()); changed || !errors.Is(err, errLinkFailed) {
		t.Errorf("a failing xdg-mime: %v %v", changed, err)
	}
}
