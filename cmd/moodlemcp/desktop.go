// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// desktop is what "moodlemcp login --browser" needs of the user's desktop:
// the default browser, and the handler of moodlemcp:// links. Its tools
// are the system's own: xdg-open and xdg-mime from the system directory
// first, then the PATH (the BSDs and Nix keep them elsewhere); macOS's
// open and Windows' rundll32.exe and reg.exe from the system directory
// only. The tests point the system directory at nothing (systemToolDir),
// so they only reach their stand-ins.
type desktop struct {
	goos string
	// sys is the system tool directory, path the run's PATH.
	sys, path string
	// display: a graphical session (DISPLAY or WAYLAND_DISPLAY; Linux and
	// the BSDs only). Without one xdg-open could start a text browser
	// in the terminal the login prompt is in.
	display bool
	// dataHome is the XDG data directory (Linux and the BSDs), where the
	// link handler's desktop file goes; "" when there is none.
	dataHome string
	// runDir is the private directory of the waiting login's socket
	// (handoffDir); "" when there is none.
	runDir string
	// exe is the absolute path of this binary; "" when unknown.
	exe string
}

// openWait is how long the browser opener may take to say it failed; an
// opener still running then is taken as working (xdg-open may wait for
// the browser it started).
const openWait = 5 * time.Second

// errNoOpener is a system without a way to open the browser.
var errNoOpener = errors.New("no way to open a browser")

// newDesktop is the desktop of this run, from its environment.
func newDesktop(getenv env) desktop {
	d := desktop{goos: runtime.GOOS, sys: systemToolDir, path: getenv("PATH"),
		display: getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != ""}
	home, _ := os.UserHomeDir()
	if !filepath.IsAbs(home) {
		home = ""
	}
	d.dataHome = absOr(getenv("XDG_DATA_HOME"), home, ".local", "share")
	d.runDir = handoffDir(d.goos, getenv, home)
	if exe, err := os.Executable(); err == nil && filepath.IsAbs(exe) {
		d.exe = exe
	}
	return d
}

// absOr is dir when it is absolute, else base joined with elem ("" when
// base is "").
func absOr(dir, base string, elem ...string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	if base == "" {
		return ""
	}
	return filepath.Join(append([]string{base}, elem...)...)
}

// tool finds a desktop tool: in the system directory, and for xdg-open
// and xdg-mime then on the PATH. Windows' tools are found by name alone
// (Windows has no execute bits).
func (d desktop) tool(name string) string {
	if d.goos == "windows" {
		if d.sys == "" {
			return ""
		}
		p := filepath.Join(d.sys, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() { //nolint:gosec // the system directory
			return p
		}
		return ""
	}
	if p := lookPath(name, d.sys); p != "" {
		return p
	}
	if d.goos == "darwin" {
		return ""
	}
	return lookPath(name, d.path)
}

// openURL opens addr in the default browser.
func (d desktop) openURL(ctx context.Context, addr string) error {
	var tool string
	var args []string
	switch d.goos {
	case "windows":
		tool, args = d.tool("rundll32.exe"), []string{"url.dll,FileProtocolHandler", addr}
	case "darwin":
		tool, args = d.tool("open"), []string{addr}
	default:
		if d.display {
			tool, args = d.tool("xdg-open"), []string{addr}
		}
	}
	if tool == "" {
		return errNoOpener
	}
	// Not CommandContext: the browser it starts outlives this login.
	cmd := exec.Command(tool, args...) //nolint:gosec,noctx // a system tool, fixed arguments and the sign-in address
	cmd.Env = childEnv()
	if err := cmd.Start(); err != nil {
		return errNoOpener
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t := time.NewTimer(openWait)
	defer t.Stop()
	select {
	case err := <-done:
		if err != nil {
			return errNoOpener
		}
	case <-t.C:
	case <-ctx.Done():
	}
	return nil
}

// handoffDir is the private directory where a waiting login listens for
// the link a click hands over: XDG_RUNTIME_DIR (the user's own, 0700, gone
// at logout), else the user's cache directory; on Windows
// %LocalAppData%, which only the user (and the system's administrators)
// may open. "" when there is none.
func handoffDir(goos string, getenv env, home string) string {
	var base string
	switch {
	case goos == "windows":
		base = absOr(getenv("LocalAppData"), "")
	case filepath.IsAbs(getenv("XDG_RUNTIME_DIR")):
		base = getenv("XDG_RUNTIME_DIR")
	case goos == "darwin":
		base = absOr("", home, "Library", "Caches")
	default:
		base = absOr(getenv("XDG_CACHE_HOME"), home, ".cache")
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "moodlemcp")
}
