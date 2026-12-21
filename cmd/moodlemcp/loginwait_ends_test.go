// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// awaitResult runs awaitLink in the background.
func awaitResult(t *testing.T, stdin io.Reader, errs *syncBuffer) (func(), <-chan linkResult) {
	t.Helper()
	ln, _ := clickListener(t)
	done := make(chan linkResult, 1)
	go func() {
		tok, err := awaitLink(t.Context(), ln, clickCheck, stdin, errs, "Link: ", time.Minute)
		done <- linkResult{tok, err}
	}()
	return func() { _ = ln.Close() }, done
}

// within waits for the login's result, failing the test when it hangs.
func within(t *testing.T, done <-chan linkResult) linkResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the login hangs")
		return linkResult{}
	}
}

// When the click handoff breaks after stdin ended without a link, nothing
// is left to wait for: the login ends with "nothing pasted" at once
// rather than hang until the user presses Ctrl+C.
func TestAwaitLinkEndsWhenTheClickBreaksAfterStdin(t *testing.T) {
	t.Parallel()
	var errs syncBuffer
	closeLn, done := awaitResult(t, strings.NewReader(""), &errs)
	waitFor(t, "the note that nothing was pasted", func() bool { return strings.Contains(errs.String(), "Nothing was pasted") })
	closeLn()
	if r := within(t, done); !errors.Is(r.err, errBrowserEmpty) {
		t.Errorf("a broken click after stdin ended: %q %v", r.tok, r.err)
	}
}

// When the click handoff breaks while the paste prompt still waits, the
// paste is still taken: a user who pastes the link after that signs in.
func TestAwaitLinkKeepsThePasteWhenTheClickBreaks(t *testing.T) {
	t.Parallel()
	var errs syncBuffer
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close() }()
	closeLn, done := awaitResult(t, pr, &errs)
	closeLn()
	select {
	case r := <-done:
		t.Fatalf("the login ended before the paste: %q %v", r.tok, r.err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := io.WriteString(pw, "good\n"); err != nil {
		t.Fatal(err)
	}
	if r := within(t, done); r.tok != "the-token" || r.err != nil {
		t.Errorf("the paste after a broken click: %q %v", r.tok, r.err)
	}
}

// A browser login whose keyring cannot be read says so in a note and
// stores the token in the file; one with nothing to note starts with its
// heading, with no empty line of a missing note before it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginNoteLine(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	locked := newStandIn(t, "secret-tool", "echo 'cannot unlock' >&2\nexit 1\n")
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": locked.dir, "DBUS_SESSION_BUS_ADDRESS": testBus,
		"XDG_DATA_HOME": filepath.Join(dir, "data")}
	good := func(pass string) string { return appLink("moodlemcp", siteURL, pass, browserToken, "") + "\n" }
	code, _, errs := runBrowserLogin(t, []string{"--no-open", "--paste"}, e, good)
	if code != 0 || !strings.HasPrefix(errs, "Note: the keyring could not be read") || !strings.Contains(errs, "The token goes to") {
		t.Errorf("a locked keyring: %d %q", code, errs)
	}
	code, _, errs = runBrowserLogin(t, []string{"--store", "file", "--force", "--no-open", "--paste"}, e, good)
	if code != 0 || !strings.HasPrefix(errs, "\nBrowser login to moodle.example.org") || strings.Contains(errs, "Note:") {
		t.Errorf("nothing to note: %d %q", code, errs)
	}
}
