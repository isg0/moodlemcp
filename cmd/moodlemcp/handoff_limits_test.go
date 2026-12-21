// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A click on a link of exactly the size cap reaches the waiting login and
// signs in: handle-url sends it, the login reads the whole line and its
// line break, and handle-url says it arrived. This pins the cap on both
// ends (maxTokenFile in handle-url, maxTokenFile+2 in the reader) and the
// handoff timeout: a cap one byte short on either end, or a timeout of
// zero, turns a real click into "not the app link" or "no login waiting".
func TestHandoffCarriesALinkOfTheFullCap(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the handoff directory is a Unix path here")
	}
	rt := shortTempDir(t)
	ln, err := listenHandoff(t.Context(), filepath.Join(rt, "moodlemcp"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	link := "moodlemcp://token=" + strings.Repeat("a", maxTokenFile-len("moodlemcp://token="))
	got := make(chan string, 1)
	go func() {
		tok, _ := serveHandoff(ln, func(line string) (string, error) {
			if line != link+"\n" {
				return "", errBrowserLink
			}
			return "the-token", nil
		}, func(error) {})
		got <- tok
	}()
	var out, errs bytes.Buffer
	code := handleURLCommand(t.Context(), []string{link}, envOf(map[string]string{"XDG_RUNTIME_DIR": rt}), &out, &errs)
	if code != 0 || !strings.Contains(out.String(), "Sent to the waiting moodlemcp login") {
		t.Fatalf("a link of %d bytes: %d %q %q", len(link), code, out.String(), errs.String())
	}
	if tok := <-got; tok != "the-token" {
		t.Errorf("the login took %q", tok)
	}
}

// A socket file left by a login that crashed is replaced: the next login
// listens in its place. Refusing it would leave the user unable to sign
// in by click until they found and deleted the file by hand.
func TestHandoffReplacesALeftoverSocketFile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Unix sockets")
	}
	dir := filepath.Join(shortTempDir(t), "m")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, handoffSocket)
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := listenHandoff(t.Context(), dir)
	if err != nil {
		t.Fatalf("a leftover socket file: %v", err)
	}
	defer func() { _ = ln.Close() }()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatalf("the new listener does not answer: %v", err)
	}
	_ = c.Close()
}
