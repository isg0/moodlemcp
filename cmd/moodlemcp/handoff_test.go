// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// xdgMimeScript stands in for xdg-utils' xdg-mime: "default" keeps the
// handler in the file default next to it, "query default" prints it.
const xdgMimeScript = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args"
case $1 in
default) printf '%s\n' "$2" > "$d/default" ;;
query) [ -s "$d/default" ] || exit 0; cat "$d/default" ;;
*) exit 2 ;;
esac
`

// regScript stands in for Windows' reg.exe: "add" keeps its arguments in
// the file reg next to it, "query" prints them (exit 1 when there are
// none), "delete" empties it.
const regScript = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args"
case $1 in
add) printf '%s\n' "$*" >> "$d/reg" ;;
query) [ -s "$d/reg" ] || exit 1; cat "$d/reg" ;;
delete) [ -s "$d/reg" ] || exit 1; : > "$d/reg" ;;
*) exit 2 ;;
esac
`

// shortTempDir is a temp dir with a short path: a Unix socket path has
// to fit in about 100 bytes.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "mm") //nolint:usetesting // t.TempDir's path, named after the test, may be too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// The desktop file runs this binary with the link; a path with spaces or
// quotes is quoted as the Desktop Entry spec says.
func TestDesktopEntry(t *testing.T) {
	t.Parallel()
	got, err := desktopEntry("/opt/moodle mcp/bin/moodle\"mcp$")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[Desktop Entry]\n", "Type=Application\n", "NoDisplay=true\n", "MimeType=x-scheme-handler/moodlemcp;\n",
		`Exec="/opt/moodle mcp/bin/moodle\\"mcp\\$" handle-url %u` + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the entry misses %q:\n%s", want, got)
		}
	}
	if got, _ := desktopEntry("/usr/local/bin/moodlemcp"); !strings.Contains(got, "Exec=/usr/local/bin/moodlemcp handle-url %u\n") {
		t.Errorf("plain path: %s", got)
	}
	if got, _ := desktopEntry("/home/sam/100%/moodlemcp"); !strings.Contains(got, `Exec="/home/sam/100%%/moodlemcp" handle-url %u`) {
		t.Errorf("percent: %s", got)
	}
	for _, bad := range []string{"", "moodlemcp", "/a\nb/moodlemcp"} {
		if _, err := desktopEntry(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// Linux: the desktop file and xdg-mime's default; again only when the
// binary moved; removed on request.
func TestLinkHandlerLinux(t *testing.T) {
	t.Parallel()
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	data := filepath.Join(t.TempDir(), "data")
	d := desktop{goos: "linux", path: bin, display: true, dataHome: data, exe: "/opt/moodlemcp/moodlemcp"}
	file := filepath.Join(data, "applications", "moodlemcp-url.desktop")

	changed, err := d.ensureLinkHandler(t.Context())
	if err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	b, err := os.ReadFile(file) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.Contains(string(b), "Exec=/opt/moodlemcp/moodlemcp handle-url %u\n") {
		t.Fatalf("desktop file: %v %s", err, b)
	}
	if !strings.Contains(argsOf(t, bin), "default moodlemcp-url.desktop x-scheme-handler/moodlemcp\n") {
		t.Errorf("xdg-mime: %s", argsOf(t, bin))
	}
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || changed {
		t.Errorf("second: %v %v", changed, err)
	}
	if n := strings.Count(argsOf(t, bin), "default moodlemcp-url.desktop"); n != 1 {
		t.Errorf("xdg-mime default ran %d times", n)
	}
	d.exe = "/usr/bin/moodlemcp"
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || !changed {
		t.Errorf("moved binary: %v %v", changed, err)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "Exec=/usr/bin/moodlemcp handle-url") { //nolint:gosec // the test's own temp dir
		t.Errorf("not updated: %s", b)
	}
	// Another program's handler is not ours to keep: moodlemcp takes it back.
	if err := os.WriteFile(filepath.Join(bin, "default"), []byte("other.desktop\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || !changed {
		t.Errorf("another default: %v %v", changed, err)
	}

	if removed, err := d.removeLinkHandler(t.Context()); err != nil || !removed {
		t.Errorf("remove: %v %v", removed, err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the desktop file is still there: %v", err)
	}
	if removed, err := d.removeLinkHandler(t.Context()); err != nil || removed {
		t.Errorf("remove again: %v %v", removed, err)
	}
	// A desktop file of that name that moodlemcp did not write stays.
	if err := os.WriteFile(file, []byte("[Desktop Entry]\nName=mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := d.removeLinkHandler(t.Context()); err == nil || removed {
		t.Errorf("a foreign file: %v %v", removed, err)
	}

	for name, bad := range map[string]desktop{
		"macOS":        {goos: "darwin", display: true, dataHome: data, exe: d.exe},
		"no session":   {goos: "linux", path: bin, dataHome: data, exe: d.exe},
		"no xdg-mime":  {goos: "linux", path: t.TempDir(), display: true, dataHome: data, exe: d.exe},
		"no data dir":  {goos: "linux", path: bin, display: true, exe: d.exe},
		"no binary":    {goos: "linux", path: bin, display: true, dataHome: data},
		"Windows, reg": {goos: "windows", sys: t.TempDir(), exe: `C:\moodlemcp.exe`},
	} {
		if changed, err := bad.ensureLinkHandler(t.Context()); err == nil || changed {
			t.Errorf("%s: %v %v", name, changed, err)
		}
	}
}

// Windows: HKCU\Software\Classes\moodlemcp through reg.exe.
func TestLinkHandlerWindows(t *testing.T) {
	t.Parallel()
	sys := writeStandIn(t, "reg.exe", strings.TrimPrefix(regScript, "#!/bin/sh\n"))
	d := desktop{goos: "windows", sys: sys, exe: `C:\Program Files\moodlemcp\moodlemcp.exe`}
	changed, err := d.ensureLinkHandler(t.Context())
	if err != nil || !changed {
		t.Fatalf("first: %v %v", changed, err)
	}
	args := argsOf(t, sys)
	for _, want := range []string{
		`add HKCU\Software\Classes\moodlemcp /ve /d URL:moodlemcp /f`,
		`add HKCU\Software\Classes\moodlemcp /v URL Protocol /d  /f`,
		`add HKCU\Software\Classes\moodlemcp\shell\open\command /ve /d "C:\Program Files\moodlemcp\moodlemcp.exe" handle-url "%1" /f`,
	} {
		if !strings.Contains(args, want) {
			t.Errorf("reg.exe misses %q:\n%s", want, args)
		}
	}
	if changed, err := d.ensureLinkHandler(t.Context()); err != nil || changed {
		t.Errorf("second: %v %v", changed, err)
	}
	if removed, err := d.removeLinkHandler(t.Context()); err != nil || !removed ||
		!strings.Contains(argsOf(t, sys), `delete HKCU\Software\Classes\moodlemcp /f`) {
		t.Errorf("remove: %v %v", removed, err)
	}
	if removed, err := d.removeLinkHandler(t.Context()); err != nil || removed {
		t.Errorf("remove again: %v %v", removed, err)
	}
}

// The waiting login's directory is the user's alone.
func TestHandoffListenerIsPrivate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(shortTempDir(t), "moodlemcp")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // the test makes it too open on purpose
		t.Fatal(err)
	}
	ln, err := listenHandoff(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm() != 0o700 {
		t.Errorf("the directory: %v %v", st.Mode(), err)
	}
	// A second login does not take the first one's place.
	if _, err := listenHandoff(t.Context(), dir); err == nil {
		t.Error("two logins listen at once")
	}
	_ = ln.Close()
	// A socket left behind by a login that ended is replaced.
	ln2, err := listenHandoff(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = ln2.Close()
	if _, err := listenHandoff(t.Context(), ""); err == nil {
		t.Error("no directory, no error")
	}
}

// syncBuffer is a buffer two goroutines may share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// waitFor polls cond until it holds or the test's time is up.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A click on Moodle's link runs "moodlemcp handle-url <link>", which
// hands the link to the waiting login: a link of another attempt is
// refused and the login keeps waiting; the right one ends the login; with
// no login waiting the handler says so.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginTakesTheClickedLink(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	if err := writeExecutable(filepath.Join(bin, "xdg-open"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": shortTempDir(t)}

	var out bytes.Buffer
	var errs syncBuffer
	stdin, paste := io.Pipe()
	defer func() { _ = paste.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"login", "--browser", "--store", "file"}, envOf(e), stdin, &out, &errs)
	}()
	var pass string
	waitFor(t, "the prompt", func() bool {
		m := passportRE.FindStringSubmatch(errs.String())
		if m != nil && strings.Contains(errs.String(), "Link address") {
			pass = m[1]
			return true
		}
		return false
	})
	for _, want := range []string{"Registered moodlemcp:// links", "comes back to this login by itself", "Copy link address"} {
		if !strings.Contains(errs.String(), want) {
			t.Errorf("the steps miss %q: %s", want, errs.String())
		}
	}

	code, hout, herrs := runCmd(t, []string{"handle-url", appLink("moodlemcp", siteURL, "old", browserToken, browserPrivate)}, e, "")
	if code != 1 || !strings.Contains(herrs, "another login attempt") || hout != "" {
		t.Errorf("handle-url, another attempt: %d %s %s", code, hout, herrs)
	}
	waitFor(t, "the note of the refused link", func() bool { return strings.Contains(errs.String(), "refused a link from the browser") })
	if code, hout, herrs := runCmd(t, []string{"handle-url", "moodlemcp://hello"}, e, ""); code != 1 || !strings.Contains(herrs, "not the app link") || hout != "" {
		t.Errorf("handle-url, not a link: %d %s %s", code, hout, herrs)
	}
	code, hout, herrs = runCmd(t, []string{"handle-url", appLink("moodlemcp", siteURL, pass, browserToken, browserPrivate)}, e, "")
	if code != 0 || !strings.Contains(hout, "Sent to the waiting moodlemcp login; you can close this window") || herrs != "" {
		t.Errorf("handle-url: %d %s %s", code, hout, herrs)
	}
	select {
	case code := <-done:
		if code != 0 || !strings.Contains(out.String(), "Logged in to moodle.example.org") {
			t.Fatalf("login: %d %s %s", code, out.String(), errs.String())
		}
	case <-ctx.Done():
		t.Fatal("the login did not end")
	}
	all := out.String() + errs.String()
	if strings.Contains(all, browserToken) || strings.Contains(all, browserPrivate) || !strings.Contains(all, "Received the link from the browser") {
		t.Errorf("output: %s", all)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "token")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.HasPrefix(string(raw), browserToken+"\n") {
		t.Errorf("token file: %v", err)
	}

	code, hout, herrs = runCmd(t, []string{"handle-url", appLink("moodlemcp", siteURL, pass, browserToken, "")}, e, "")
	if code != 1 || !strings.Contains(herrs, "no moodlemcp login is waiting") || strings.Contains(hout+herrs, browserToken) {
		t.Errorf("handle-url, no login: %d %s %s", code, hout, herrs)
	}
	if code, _, herrs := runCmd(t, []string{"handle-url"}, e, ""); code != 2 || !strings.Contains(herrs, "handle-url") {
		t.Errorf("handle-url without a link: %d %s", code, herrs)
	}

	// login --unregister removes the desktop file; it needs no site.
	code, uout, uerrs := runCmd(t, []string{"login", "--unregister"}, map[string]string{"PATH": bin, "DISPLAY": ":0", "XDG_DATA_HOME": e["XDG_DATA_HOME"]}, "")
	if code != 0 || !strings.Contains(uout, "Removed the moodlemcp:// link handler") {
		t.Errorf("--unregister: %d %s %s", code, uout, uerrs)
	}
	if code, _, uerrs := runCmd(t, []string{"login", "--unregister", "--site", siteURL}, e, ""); code != 2 || !strings.Contains(uerrs, "--unregister") {
		t.Errorf("--unregister with more flags: %d %s", code, uerrs)
	}
}

// A paste still works while the login waits for a click, and the waiting
// socket is gone afterwards.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginPasteWinsOverTheClick(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	bin := writeStandIn(t, "xdg-mime", strings.TrimPrefix(xdgMimeScript, "#!/bin/sh\n"))
	run := shortTempDir(t)
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": bin, "DISPLAY": ":0",
		"XDG_DATA_HOME": filepath.Join(dir, "data"), "XDG_RUNTIME_DIR": run}
	code, out, errs := runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, func(p string) string {
		return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n"
	})
	if code != 0 || !strings.Contains(out, "Logged in") || !strings.Contains(errs, "comes back to this login by itself") {
		t.Fatalf("paste: %d %s %s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(run, "moodlemcp", "login.sock")); !os.IsNotExist(err) {
		t.Errorf("the socket outlived the login: %v", err)
	}
	// The handler was registered once; a second login says nothing about it.
	code, _, errs = runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, func(p string) string {
		return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n"
	})
	if code != 0 || strings.Contains(errs, "Registered") {
		t.Errorf("second login: %d %s", code, errs)
	}
	// Without xdg-mime: one line, and the paste steps.
	e["PATH"] = t.TempDir()
	code, _, errs = runBrowserLogin(t, []string{"--store", "file", "--no-open"}, e, func(p string) string {
		return appLink("moodlemcp", siteURL, p, browserToken, "") + "\n"
	})
	if code != 0 || !strings.Contains(errs, "could not register moodlemcp:// links") || strings.Contains(errs, "comes back to this login by itself") {
		t.Errorf("no xdg-mime: %d %s", code, errs)
	}
}

// The help names the click, the way to undo it and macOS.
func TestHelpNamesTheLinkHandler(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	usage(&b)
	for _, want := range []string{"--unregister", "--no-open", "macOS"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("help misses %q", want)
		}
	}
	if strings.Contains(b.String(), "handle-url") {
		t.Error("help names the hidden handle-url")
	}
}
