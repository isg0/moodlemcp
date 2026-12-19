// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The handler of moodlemcp:// links: when the user clicks the link on
// Moodle's page (or the page opens it), the desktop runs
// "moodlemcp handle-url <link>", which hands the link to the waiting
// login (handoff.go). Linux and the BSDs: a desktop file in the user's
// applications directory and xdg-mime's default for the scheme. Windows:
// HKCU\Software\Classes\moodlemcp, set with reg.exe. macOS needs an app
// bundle to own a URL scheme, which a single binary is not: there the
// link is pasted.

// desktopFileName is the desktop file of the link handler.
const desktopFileName = "moodlemcp-url.desktop"

// linkMime is the scheme's MIME type for xdg-mime.
const linkMime = "x-scheme-handler/" + browserScheme

// regKey is the scheme's key in the user's part of the registry.
const regKey = `HKCU\Software\Classes\` + browserScheme

// toolTimeout bounds one run of xdg-mime or reg.exe.
const toolTimeout = 15 * time.Second

// plainExecRE is a path that needs no quotes in a desktop file's Exec.
var plainExecRE = regexp.MustCompile(`^[A-Za-z0-9/._+-]+$`)

// Fixed errors of the link handler.
var (
	// errLinkUnsupported is a system where moodlemcp registers no handler
	// (macOS, or no graphical session); the login says nothing about it.
	errLinkUnsupported = errors.New("no link handler on this system")
	errLinkNoXdgMime   = errors.New("xdg-mime (xdg-utils) not found")
	errLinkNoReg       = errors.New("reg.exe not found")
	errLinkNoDir       = errors.New("no applications directory (XDG_DATA_HOME or HOME)")
	errLinkReadOnly    = errors.New("cannot write the link handler into the applications directory (read-only, or not yours)")
	errLinkNoBinary    = errors.New("the path of this program cannot be used in a link handler")
	errLinkFailed      = errors.New("the desktop refused the link handler")
	errLinkForeign     = errors.New("the moodlemcp:// link handler was not written by moodlemcp: left as it is")
	// errLinkShadowed is a handler moodlemcp registered that the desktop
	// still passes over: xdg-mime answers another program for the scheme
	// (a mimeapps.list that comes first names it). The login listens all
	// the same and says so in one line.
	errLinkShadowed = errors.New("another program answers moodlemcp:// links on this desktop (xdg-mime query default names it)")
)

// desktopEntry is the desktop file that runs exe with the link. The
// Exec value quotes as the Desktop Entry Specification says: inside
// quotes ", `, $ and \ take a backslash, and the value itself then doubles
// every backslash; % is %%.
func desktopEntry(exe string) (string, error) {
	if !strings.HasPrefix(exe, "/") || strings.ContainsAny(exe, "\r\n\x00") {
		return "", errLinkNoBinary
	}
	q := exe
	if !plainExecRE.MatchString(exe) {
		var b strings.Builder
		b.WriteByte('"')
		for _, r := range exe {
			if strings.ContainsRune("\"`$\\", r) {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
		b.WriteByte('"')
		q = b.String()
	}
	q = strings.ReplaceAll(strings.ReplaceAll(q, `\`, `\\`), "%", "%%")
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=moodlemcp link handler\n" +
		"Comment=Hands the link from Moodle's sign-in page to a waiting moodlemcp login\n" +
		"Exec=" + q + " handle-url %u\n" +
		"MimeType=" + linkMime + ";\n" +
		"NoDisplay=true\n" +
		"Terminal=false\n", nil
}

// ensureLinkHandler registers the handler unless it is registered for
// this binary already; changed tells whether it wrote anything. A desktop
// file of that name that moodlemcp did not write stays as it is
// (errLinkForeign). When xdg-mime still answers another handler after
// the default was set, it returns errLinkShadowed (with changed).
func (d desktop) ensureLinkHandler(ctx context.Context) (bool, error) {
	switch d.goos {
	case "windows":
		return d.ensureRegistry(ctx)
	case "darwin":
		return false, errLinkUnsupported
	}
	if !d.display {
		return false, errLinkUnsupported
	}
	mime := d.tool("xdg-mime")
	if mime == "" {
		return false, errLinkNoXdgMime
	}
	if d.dataHome == "" {
		return false, errLinkNoDir
	}
	entry, err := desktopEntry(d.exe)
	if err != nil {
		return false, err
	}
	dir := filepath.Join(d.dataHome, "applications")
	file := filepath.Join(dir, desktopFileName)
	cur, err := os.ReadFile(file) //nolint:gosec // the user's own applications directory
	switch {
	case err == nil && (string(cur) == entry || ourDesktopFile(cur) && runnable(desktopExec(cur))):
		// This binary's handler, or another moodlemcp's whose program is
		// still there (the plugin's and an installed binary share one):
		// any moodlemcp's handle-url hands the link to whichever login
		// waits, so it stays, and only the default is set again.
		if queryDefault(ctx, mime) == desktopFileName {
			return false, nil
		}
		return d.setDefault(ctx, mime, false)
	case err == nil && !ourDesktopFile(cur), os.IsPermission(err):
		return false, errLinkForeign
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, errLinkReadOnly
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, []byte(entry), 0o600); err != nil {
		return false, errLinkReadOnly
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return false, errLinkReadOnly
	}
	return d.setDefault(ctx, mime, true)
}

// setDefault makes the desktop file xdg-mime's default for the scheme
// and asks again: another answer is errLinkShadowed. wrote tells whether
// the desktop file was just written; an unchanged file whose default
// does not stick is no change.
func (d desktop) setDefault(ctx context.Context, mime string, wrote bool) (bool, error) {
	if r, err := runTool(ctx, mime, "default", desktopFileName, linkMime); err != nil || r.code != 0 {
		return false, errLinkFailed
	}
	if now := queryDefault(ctx, mime); now != "" && now != desktopFileName {
		return wrote, errLinkShadowed
	}
	return true, nil
}

// queryDefault is xdg-mime's handler of the scheme; "" when it names none.
func queryDefault(ctx context.Context, mime string) string {
	r, err := runTool(ctx, mime, "query", "default", linkMime)
	if err != nil || r.code != 0 {
		return ""
	}
	return strings.TrimSpace(string(r.out))
}

// ourDesktopFile tells whether a desktop file is one moodlemcp wrote: it
// runs handle-url for the scheme.
func ourDesktopFile(b []byte) bool {
	return strings.Contains(string(b), " handle-url %u\n") && strings.Contains(string(b), "MimeType="+linkMime+";\n")
}

// desktopExec is the program of a desktop file desktopEntry wrote, with
// its quoting undone; "" when the Exec line is not of that form.
func desktopExec(b []byte) string {
	for line := range strings.SplitSeq(string(b), "\n") {
		v, ok := strings.CutPrefix(line, "Exec=")
		if !ok {
			continue
		}
		v, ok = strings.CutSuffix(v, " handle-url %u")
		if !ok {
			return ""
		}
		v = strings.ReplaceAll(strings.ReplaceAll(v, "%%", "%"), `\\`, `\`)
		if q, ok := strings.CutPrefix(v, `"`); ok {
			q, ok = strings.CutSuffix(q, `"`)
			if !ok {
				return ""
			}
			var b strings.Builder
			esc := false
			for _, r := range q {
				if r == '\\' && !esc {
					esc = true
					continue
				}
				esc = false
				b.WriteRune(r)
			}
			v = b.String()
		}
		return v
	}
	return ""
}

// runnable tells whether path is an absolute path of an executable file.
func runnable(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0
}

// runnableWin tells whether a Windows path names an existing file.
func runnableWin(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// regCommandRE takes the program out of a command regCommand wrote.
var regCommandRE = regexp.MustCompile(`"([^"]+)" handle-url "%1"`)

// regCommand is the command the registry runs for a link.
func (d desktop) regCommand() (string, error) {
	if d.exe == "" || strings.ContainsAny(d.exe, "\"\r\n\x00") {
		return "", errLinkNoBinary
	}
	return `"` + d.exe + `" handle-url "%1"`, nil
}

// ensureRegistry is ensureLinkHandler on Windows.
func (d desktop) ensureRegistry(ctx context.Context) (bool, error) {
	reg := d.tool("reg.exe")
	if reg == "" {
		return false, errLinkNoReg
	}
	command, err := d.regCommand()
	if err != nil {
		return false, err
	}
	if r, err := runTool(ctx, reg, "query", regKey+`\shell\open\command`, "/ve"); err == nil && r.code == 0 {
		// This binary's command, or another moodlemcp's whose program is
		// still there: it stays (see ensureLinkHandler).
		if m := regCommandRE.FindSubmatch(r.out); strings.Contains(string(r.out), command) || m != nil && runnableWin(string(m[1])) {
			return false, nil
		}
	}
	for _, args := range [][]string{
		{"add", regKey, "/ve", "/d", "URL:" + browserScheme, "/f"},
		{"add", regKey, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", regKey + `\shell\open\command`, "/ve", "/d", command, "/f"},
	} {
		if r, err := runTool(ctx, reg, args...); err != nil || r.code != 0 {
			return false, errLinkFailed
		}
	}
	return true, nil
}

// removeLinkHandler removes the handler; removed tells whether there was
// one. xdg-mime has no way to drop a default: the default left in
// mimeapps.list names a file that is gone, which desktops skip.
func (d desktop) removeLinkHandler(ctx context.Context) (bool, error) {
	switch d.goos {
	case "windows":
		reg := d.tool("reg.exe")
		if reg == "" {
			return false, errLinkNoReg
		}
		if r, err := runTool(ctx, reg, "query", regKey); err != nil || r.code != 0 {
			return false, nil
		}
		if r, err := runTool(ctx, reg, "delete", regKey, "/f"); err != nil || r.code != 0 {
			return false, errLinkFailed
		}
		return true, nil
	case "darwin":
		return false, nil
	}
	if d.dataHome == "" {
		return false, errLinkNoDir
	}
	file := filepath.Join(d.dataHome, "applications", desktopFileName)
	cur, err := os.ReadFile(file) //nolint:gosec // the user's own applications directory
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || !ourDesktopFile(cur) {
		return false, errLinkForeign
	}
	if err := os.Remove(file); err != nil {
		return false, errLinkFailed
	}
	return true, nil
}

// unregisterLinks is "moodlemcp login --unregister".
func unregisterLinks(ctx context.Context, d desktop, stdout io.Writer) error {
	removed, err := d.removeLinkHandler(ctx)
	if err != nil {
		return err
	}
	if removed {
		_, _ = fmt.Fprintln(stdout, "Removed the moodlemcp:// link handler: a click on the link on Moodle's page no longer comes back to moodlemcp.")
	} else {
		_, _ = fmt.Fprintln(stdout, "No moodlemcp:// link handler was registered.")
	}
	return nil
}

// runTool runs a desktop tool with the environment without tokens; its
// stdout is capped, its stderr dropped.
func runTool(ctx context.Context, tool string, args ...string) (ran, error) {
	ctx, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...) //nolint:gosec // a system tool, fixed arguments
	cmd.Env = childEnv()
	cmd.WaitDelay = keyringWaitDelay
	var out capped
	cmd.Stdout = &out
	err := cmd.Run()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return ran{out: out.Bytes(), code: ee.ExitCode()}, nil
	}
	if err != nil {
		return ran{code: -1}, errLinkFailed
	}
	return ran{out: out.Bytes()}, nil
}
