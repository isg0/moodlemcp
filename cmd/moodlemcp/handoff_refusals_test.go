// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// The handoff directory must be a real directory of this user: a symbolic
// link to one is refused, since whoever can change the link could move
// the socket that receives the token somewhere else.
func TestHandoffRefusesALinkedDirectory(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Unix sockets in a linked directory")
	}
	base := shortTempDir(t)
	realDir := filepath.Join(base, "real")
	if err := os.Mkdir(realDir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "m")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}
	if ln, err := listenHandoff(t.Context(), link); !errors.Is(err, errHandoffDir) {
		if ln != nil {
			_ = ln.Close()
		}
		t.Errorf("a linked directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(realDir, handoffSocket)); !os.IsNotExist(err) {
		t.Errorf("a socket in the linked directory: %v", err)
	}
}

// A socket path longer than the system takes is the fixed directory
// error, not a raw listen error.
func TestHandoffSocketPathTooLong(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the Unix socket path limit")
	}
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", 120))
	if ln, err := listenHandoff(t.Context(), dir); !errors.Is(err, errHandoffDir) {
		if ln != nil {
			_ = ln.Close()
		}
		t.Errorf("a socket path of %d bytes: %v", len(dir), err)
	}
}

// A handoff that ends before the end of its line is answered as a bad link
// and reported, and the login keeps waiting: the next click still signs in.
func TestHandoffCutShortKeepsWaiting(t *testing.T) {
	t.Parallel()
	ln, sock := clickListener(t)
	var mu sync.Mutex
	var refusedErrs []error
	type res struct {
		tok string
		err error
	}
	done := make(chan res, 1)
	go func() {
		tok, err := serveHandoff(ln, clickCheck, func(err error) {
			mu.Lock()
			refusedErrs = append(refusedErrs, err)
			mu.Unlock()
		})
		done <- res{tok, err}
	}()
	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("goo")); err != nil {
		t.Fatal(err)
	}
	if err := c.(*net.UnixConn).CloseWrite(); err != nil {
		t.Fatal(err)
	}
	answer, _ := bufio.NewReader(c).ReadString('\n')
	_ = c.Close()
	if strings.TrimSpace(answer) != handoffBad {
		t.Errorf("a cut-short link: %q", answer)
	}
	if got := click(t, sock, "good"); got != handoffOK {
		t.Errorf("the click after: %q", got)
	}
	r := <-done
	if r.tok != "the-token" || r.err != nil {
		t.Errorf("serveHandoff: %q %v", r.tok, r.err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(refusedErrs) != 1 || !errors.Is(refusedErrs[0], errBrowserLink) {
		t.Errorf("refused: %v", refusedErrs)
	}
}

// handle-url facing a login that closes without an answer says the login
// did not answer and fails: it must not tell the user the link arrived.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestHandleURLWithoutAnAnswer(t *testing.T) {
	isolate(t)
	rt := shortTempDir(t)
	ln, err := listenHandoff(t.Context(), filepath.Join(rt, "moodlemcp"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = bufio.NewReader(c).ReadString('\n')
		_ = c.Close()
	}()
	code, out, errs := runCmd(t, []string{"handle-url", "moodlemcp://token=abc"}, map[string]string{"XDG_RUNTIME_DIR": rt}, "")
	if code != 1 || out != "" || !strings.Contains(errs, "did not answer") {
		t.Errorf("handle-url without an answer: %d %q %q", code, out, errs)
	}
}
