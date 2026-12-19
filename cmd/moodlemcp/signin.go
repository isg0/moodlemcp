// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/tools"
)

// moodle_login signs in from inside the MCP client the way "moodlemcp
// login --browser" does: it opens Moodle's sign-in page in the browser
// and takes the token from the moodlemcp:// link Moodle's page opens,
// which the desktop hands to the waiting server (handoff.go). The link is
// never asked for in the chat or in a form: it holds the token, and MCP
// form elicitations must not ask for secrets. Where the link cannot come
// back by itself (macOS, no link handler), the answer names the terminal
// command instead. The call returns at once; the sign-in goes on in the
// background, and the next call tells how it ended. Over stdio only: the
// browser is the local user's.

// toolLogin is the sign-in tool's name.
const toolLogin = "moodle_login"

// noTokenHint is added to the error of a tool called before a sign-in.
const noTokenHint = "sign in with moodle_login, which opens Moodle's sign-in page in the browser (or run \"moodlemcp login --browser\" in a terminal)" //nolint:gosec // an instruction to the user, no credential

// hostSession is the binary's session: the site, the token and where it
// came from (tools.TokenSourceSession; moodle_list_functions shows the
// source, never the token). moodle_login sets a new token while the
// server runs.
type hostSession struct {
	site *url.URL
	mu   sync.RWMutex
	tok  string
	src  string
}

// ID implements tools.Session.
func (s *hostSession) ID() string { return s.site.Host }

// Site implements tools.Session.
func (s *hostSession) Site() *url.URL { return s.site }

// Token implements tools.Session ("" before a sign-in).
func (s *hostSession) Token(context.Context) (string, error) { return s.token(), nil }

// TokenSource implements tools.TokenSourceSession.
func (s *hostSession) TokenSource() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.src
}

func (s *hostSession) token() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tok
}

func (s *hostSession) set(tok, src string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tok, s.src = tok, src
}

// String and GoString keep the token out of %v and %#v.
func (s *hostSession) String() string   { return "hostSession{" + s.ID() + "}" }
func (s *hostSession) GoString() string { return s.String() }

// signIn is moodle_login's state: at most one sign-in waits at a time.
type signIn struct {
	cfg  *config
	log  *slog.Logger
	sess *hostSession
	// ctx is the server's lifetime: the sign-in waits past the call.
	ctx  context.Context //nolint:containedctx // the server's lifetime, for the waiting sign-in
	desk desktop
	// wait bounds the wait for the link (browserClickWait).
	wait time.Duration

	mu      sync.Mutex
	waiting bool
	addr    string
	// ended is how the last sign-in ended, ok whether it worked; told is
	// set once a call has reported it.
	ended string
	ok    bool
	told  bool
}

// signInAnswer is moodle_login's answer.
type signInAnswer struct {
	Status        string `json:"status"` // waiting, signed_in, failed, use_terminal
	Site          string `json:"site"`
	Address       string `json:"address,omitempty"`
	BrowserOpened bool   `json:"browserOpened,omitempty"`
	Message       string `json:"message"`
	Command       string `json:"command,omitempty"`
}

// loginTool is moodle_login for the registry.
func (si *signIn) loginTool() *tools.Tool {
	return &tools.Tool{
		Name:  toolLogin,
		Title: "Sign in to Moodle",
		Description: "Sign the user in to their Moodle the way the Moodle app does, single sign-on included: opens Moodle's sign-in page in the browser; " +
			"once the user signed in there and allowed the browser to open the moodlemcp link, every tool works, without a restart. " +
			"Call it when a tool says there is no token or the token is not valid any more, or when the user asks to sign in. " +
			"It returns at once (status waiting); after the user says they signed in, call it again: it tells how the sign-in ended " +
			"(signed_in or failed) without opening the page again. A call after that starts a new sign-in. " +
			"Never ask the user for a password, a token or the link in the chat.",
		Group:       tools.GroupLocal,
		NoToken:     true,
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
		Annotations: tools.Annotations{OpenWorld: true},
		Handler:     si.handle,
	}
}

func (si *signIn) handle(ctx context.Context, _ tools.Session, _ tools.Policy, _ tools.Request) (*tools.Result, error) {
	si.mu.Lock()
	defer si.mu.Unlock()
	host := si.sess.site.Host
	switch {
	case si.waiting:
		return &tools.Result{Value: signInAnswer{Status: "waiting", Site: host, Address: si.addr,
			Message: "The sign-in page is open: sign in there, then allow the browser to open the moodlemcp link. Call moodle_login again once that is done."}}, nil
	case si.ended != "" && !si.told:
		si.told = true
		status := "failed"
		if si.ok {
			status = "signed_in"
		}
		return &tools.Result{Value: signInAnswer{Status: status, Site: host, Message: si.ended}}, nil
	}
	return si.start(ctx)
}

// start opens the sign-in page and waits for the link in the background;
// si.mu is held.
func (si *signIn) start(ctx context.Context) (*tools.Result, error) {
	host := si.sess.site.Host
	ts, _, err := targets(ctx, si.cfg, "", false)
	if err != nil {
		return nil, err
	}
	pc, err := fetchPublicConfig(ctx, si.cfg, si.sess.site)
	if errors.Is(err, errNoApp) {
		return nil, err
	}
	passport, err := newPassport()
	if err != nil {
		return nil, err
	}
	said := slogWriter{log: si.log, kept: &strings.Builder{}}
	ln := listenForClick(ctx, si.desk, said, ansi{})
	if ln == nil {
		why := strings.TrimSpace(said.kept.String())
		if why == "" {
			why = "this system has no moodlemcp:// link handler (macOS, or no graphical session)."
		}
		return &tools.Result{Value: signInAnswer{Status: "use_terminal", Site: host,
			Message: "The link from Moodle's page cannot come back to this server: " + why + " " +
				"Ask the user to run the command in their own terminal (with the plugin, its binary is under ~/.claude/plugins/data/moodlemcp-moodlemcp/bin/), " +
				"sign in in the browser and let the link come back or paste it there; then call any tool again.",
			Command: "moodlemcp login --browser --site " + si.sess.site.String()}}, nil
	}
	addr := browserLoginURL(si.sess.site, passport)
	opened := si.desk.openURL(ctx, addr) == nil
	check := func(link string) (string, error) {
		if strings.TrimSpace(link) == "" {
			return "", errBrowserEmpty
		}
		return decodeAppLink(si.sess.site, passport, link, pc.root())
	}
	si.waiting, si.addr, si.ended, si.told = true, addr, "", false
	go si.await(ln, check, ts[0])
	msg := "Opened Moodle's sign-in page in the browser: sign in there (single sign-on works), then allow the browser to open the moodlemcp link; it comes back by itself."
	if !opened {
		msg = "Could not open a browser: give the user the address to open. After signing in there, they allow the browser to open the moodlemcp link; it comes back by itself."
	}
	return &tools.Result{Value: signInAnswer{Status: "waiting", Site: host, Address: addr, BrowserOpened: opened,
		Message: msg + " Call moodle_login again once the user has signed in."}}, nil
}

// await takes the link a click hands over, stores the token as login
// does and gives it to the session.
func (si *signIn) await(ln net.Listener, check func(string) (string, error), t target) {
	timer := time.AfterFunc(si.wait, func() { _ = ln.Close() })
	stop := context.AfterFunc(si.ctx, func() { _ = ln.Close() })
	tok, err := serveHandoff(ln, check, func(err error) {
		si.log.WarnContext(si.ctx, "moodle_login refused a link from the browser; still waiting", "err", err)
	})
	timer.Stop()
	stop()
	_ = ln.Close()
	var out bytes.Buffer
	if err == nil {
		err = save(si.ctx, si.cfg, t, tok, &out)
	}
	si.mu.Lock()
	defer si.mu.Unlock()
	si.waiting, si.addr, si.ok = false, "", err == nil
	if err != nil {
		si.ended = "The sign-in did not finish: " + tools.PublicError(err) + ". Call moodle_login to try again."
		if errors.Is(err, net.ErrClosed) || errors.Is(err, errBrowserEmpty) {
			si.ended = fmt.Sprintf("No link came from the browser in %v. Call moodle_login to try again.", si.wait)
		}
		si.log.WarnContext(si.ctx, "moodle_login: the sign-in did not finish", "why", si.ended)
		return
	}
	si.sess.set(tok, t.source(si.cfg))
	si.ended = "Signed in to " + si.sess.site.Host + "; every tool works now. " + strings.Join(strings.Fields(out.String()), " ")
	si.log.InfoContext(si.ctx, "moodle_login: signed in", "site", si.sess.site.Host, "store", t.String())
}

// slogWriter writes what listenForClick says into the log (stdout is the
// MCP channel) and keeps it for the answer.
type slogWriter struct {
	log  *slog.Logger
	kept *strings.Builder
}

func (w slogWriter) Write(p []byte) (int, error) {
	if s := strings.TrimSpace(string(p)); s != "" {
		w.log.Info("moodle_login: " + s)
		w.kept.WriteString(s + " ")
	}
	return len(p), nil
}
