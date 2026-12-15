// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The handoff: a waiting "moodlemcp login --browser" listens on a Unix
// socket in a directory only the user may open (handoffDir: 0700 on
// Unix; on Windows under %LocalAppData%, whose access list admits only
// the user, the system and the administrators, checked by onlyMine;
// Windows 10 1803 and later have Unix sockets).
// "moodlemcp handle-url <link>", which the desktop runs for a click on
// Moodle's link, connects, sends the link in one line and reads one word
// back. Only the user can connect, and the login still checks the link
// against its site and passport (decodeAppLink), so a link of another
// attempt is refused. One socket file on every system: no port, no
// shared secret to keep.

// handoffSocket is the socket's name in handoffDir.
const handoffSocket = "login.sock"

// handoffTimeout bounds one handoff, on both ends.
const handoffTimeout = 10 * time.Second

// The handoff's answers.
const (
	handoffOK    = "ok"
	handoffOther = "other"
	handoffBad   = "link"
)

// Fixed handoff errors.
var (
	errHandoffDir  = errors.New("no private directory for it")
	errHandoffBusy = errors.New("another moodlemcp login is waiting for a click already")
	errHandoffNone = errors.New("no moodlemcp login is waiting for this link: run \"moodlemcp login --browser\" and sign in at the address it opens; " +
		"a link is good only for the login that showed its address")
	errHandoffOther = errors.New("the waiting moodlemcp login refused the link: it is from another Moodle site or another login attempt; " +
		"sign in at the address the waiting login shows")
	errHandoffBad    = errors.New("the waiting moodlemcp login refused this: it is not the app link from Moodle's page")
	errHandoffBroken = errors.New("the waiting moodlemcp login did not answer: copy the link from Moodle's page and paste it at the login's prompt")
	errHandoffUsage  = usageErr("handle-url takes one link, the one Moodle's page launches; your desktop runs it when you click that link")
)

// privateDir tells whether dir is a directory of the current user that
// only the user may open (onlyMine: its mode on Unix, its access list on
// Windows).
func privateDir(dir string) bool {
	st, err := os.Lstat(dir)
	return err == nil && st.IsDir() && ownedByMe(st) && onlyMine(dir, st)
}

// listenHandoff listens in dir, which it makes (0700) or narrows to
// 0700. A login listening there already keeps its place; a socket left
// by one that ended is replaced.
func listenHandoff(ctx context.Context, dir string) (net.Listener, error) {
	if dir == "" || os.MkdirAll(dir, 0o700) != nil {
		return nil, errHandoffDir
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || !ownedByMe(st) {
		return nil, errHandoffDir
	}
	// Windows' Chmod does not narrow an access list: asked again, a list
	// that lets others in is refused.
	if !privateDir(dir) && (os.Chmod(dir, 0o700) != nil || !privateDir(dir)) { //nolint:gosec // a directory: 0700 is the user's alone
		return nil, errHandoffDir
	}
	p := filepath.Join(dir, handoffSocket)
	d := net.Dialer{Timeout: time.Second}
	if c, err := d.DialContext(ctx, "unix", p); err == nil {
		_ = c.Close()
		return nil, errHandoffBusy
	}
	if st, err := os.Lstat(p); err == nil {
		if st.IsDir() || os.Remove(p) != nil {
			return nil, errHandoffDir
		}
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "unix", p)
	if err != nil {
		return nil, errHandoffDir
	}
	return ln, nil
}

// serveHandoff answers handle-url until one hands over a link check
// takes; refused hears of each link check refuses. It ends with the
// token, or with an error when ln is closed.
func serveHandoff(ln net.Listener, check func(string) (string, error), refused func(error)) (string, error) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return "", err
		}
		if tok, ok := answerHandoff(c, check, refused); ok {
			return tok, nil
		}
	}
}

// answerHandoff reads one link from c and answers it.
func answerHandoff(c net.Conn, check func(string) (string, error), refused func(error)) (string, bool) {
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(handoffTimeout))
	line, err := bufio.NewReader(io.LimitReader(c, maxTokenFile+2)).ReadString('\n')
	if err != nil {
		_, _ = io.WriteString(c, handoffBad+"\n")
		refused(errBrowserLink)
		return "", false
	}
	tok, err := check(line)
	switch {
	case err == nil:
		_, _ = io.WriteString(c, handoffOK+"\n")
		return tok, true
	case errors.Is(err, errBrowserOther):
		_, _ = io.WriteString(c, handoffOther+"\n")
	default:
		_, _ = io.WriteString(c, handoffBad+"\n")
	}
	refused(err)
	return "", false
}

// handleURLCommand is the hidden "moodlemcp handle-url <link>".
func handleURLCommand(ctx context.Context, args []string, getenv env, stdout, stderr io.Writer) int {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return exitCode(errHandoffUsage, stderr)
	}
	link := strings.TrimSpace(args[0])
	if len(link) > maxTokenFile || strings.ContainsAny(link, "\r\n") {
		return exitCode(errHandoffBad, stderr)
	}
	home, _ := os.UserHomeDir()
	dir := handoffDir(runtime.GOOS, getenv, home)
	if dir == "" || !privateDir(dir) {
		return exitCode(errHandoffNone, stderr)
	}
	ctx, cancel := context.WithTimeout(ctx, handoffTimeout)
	defer cancel()
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", filepath.Join(dir, handoffSocket))
	if err != nil {
		return exitCode(errHandoffNone, stderr)
	}
	defer func() { _ = c.Close() }()
	_ = c.SetDeadline(time.Now().Add(handoffTimeout))
	if _, err := io.WriteString(c, link+"\n"); err != nil {
		return exitCode(errHandoffBroken, stderr)
	}
	answer, _ := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
	switch strings.TrimSpace(answer) {
	case handoffOK:
		_, _ = fmt.Fprintln(stdout, "Sent to the waiting moodlemcp login; you can close this window.")
		return 0
	case handoffOther:
		return exitCode(errHandoffOther, stderr)
	case handoffBad:
		return exitCode(errHandoffBad, stderr)
	}
	return exitCode(errHandoffBroken, stderr)
}
