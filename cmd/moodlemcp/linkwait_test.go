// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clickCheck takes the link "good" only.
func clickCheck(link string) (string, error) {
	switch strings.TrimSpace(link) {
	case "":
		return "", errBrowserEmpty
	case "good":
		return "the-token", nil
	}
	return "", errBrowserLink
}

// clickListener is a handoff listener in a fresh private directory.
func clickListener(t *testing.T) (net.Listener, string) {
	t.Helper()
	dir := filepath.Join(shortTempDir(t), "m")
	ln, err := listenHandoff(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return ln, filepath.Join(dir, handoffSocket)
}

// click hands link over as handle-url does and returns the answer.
func click(t *testing.T, sock, link string) string {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte(link + "\n")); err != nil {
		t.Fatal(err)
	}
	answer, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(answer)
}

// A login whose stdin has ended (not a terminal, nothing pasted) still
// takes the click: the empty paste does not end it.
func TestAwaitLinkTakesTheClickAfterStdinEnds(t *testing.T) {
	t.Parallel()
	ln, sock := clickListener(t)
	var errs syncBuffer
	type res struct {
		tok string
		err error
	}
	done := make(chan res, 1)
	go func() {
		tok, err := awaitLink(t.Context(), ln, clickCheck, strings.NewReader(""), &errs, "Link: ", time.Minute)
		done <- res{tok, err}
	}()
	waitFor(t, "the note that nothing was pasted", func() bool { return strings.Contains(errs.String(), "Nothing was pasted") })
	if got := click(t, sock, "good"); got != handoffOK {
		t.Fatalf("handoff answer %q", got)
	}
	select {
	case r := <-done:
		if r.err != nil || r.tok != "the-token" {
			t.Fatalf("awaitLink: %q %v; %s", r.tok, r.err, errs.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("awaitLink did not end")
	}
	if !strings.Contains(errs.String(), "Received the link from the browser") {
		t.Errorf("stderr: %s", errs.String())
	}
}

// Without a click the wait ends after clickWait, or with ctx.
func TestAwaitLinkWithoutAClickEnds(t *testing.T) {
	t.Parallel()
	ln, _ := clickListener(t)
	var errs syncBuffer
	_, err := awaitLink(t.Context(), ln, clickCheck, strings.NewReader("\n"), &errs, "Link: ", 50*time.Millisecond)
	if !errors.Is(err, errBrowserNoClick) {
		t.Errorf("clickWait: %v", err)
	}

	ln, _ = clickListener(t)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := awaitLink(ctx, ln, clickCheck, strings.NewReader(""), &errs, "Link: ", time.Minute); !errors.Is(err, errCanceled) {
		t.Errorf("ctx: %v", err)
	}

	// A wrong paste still ends the login at once, as without a listener.
	ln, _ = clickListener(t)
	if _, err := awaitLink(t.Context(), ln, clickCheck, strings.NewReader("bad\n"), &errs, "Link: ", time.Minute); !errors.Is(err, errBrowserLink) {
		t.Errorf("wrong paste: %v", err)
	}
	// Without a listener an empty paste ends it as before.
	if _, err := awaitLink(t.Context(), nil, clickCheck, strings.NewReader(""), &errs, "Link: ", time.Minute); !errors.Is(err, errBrowserEmpty) {
		t.Errorf("no listener: %v", err)
	}
}
