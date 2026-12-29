// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/moodle"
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
const noTokenHint = "sign in with moodle_login, which opens Moodle's sign-in page in the browser and takes the Moodle's address when none is set (or run \"moodlemcp login --browser --site URL\" in a terminal)" //nolint:gosec // an instruction to the user, no credential

// noTokenHintFor is noTokenHint for an account: a named one's command
// carries --account, so that a sign-in there never replaces the default
// login's token.
func noTokenHintFor(account string) string {
	return strings.Replace(noTokenHint, "--site URL", "--site URL"+accountFlag(account), 1)
}

// hostSession is the binary's session: the site, the token and where it
// came from (tools.TokenSourceSession; moodle_list_functions shows the
// source, never the token). moodle_login sets a new token while the
// server runs.
type hostSession struct {
	mu   sync.RWMutex
	site *url.URL // nil until moodle_login names one (no site setting)
	tok  string
	src  string
}

// ID implements tools.Session: the site's host, "" before there is a site.
func (s *hostSession) ID() string {
	if u := s.Site(); u != nil {
		return u.Host
	}
	return ""
}

// Site implements tools.Session.
func (s *hostSession) Site() *url.URL {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.site
}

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

// signedIn sets the site, the token and its source of a sign-in at once.
func (s *hostSession) signedIn(site *url.URL, tok, src string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.site, s.tok, s.src = site, tok, src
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
	// host is the site of the sign-in that waits or ended last.
	host string
	// ended is how the last sign-in ended, ok whether it worked; told is
	// set once a call has reported it.
	ended string
	ok    bool
	told  bool
}

// signInAnswer is moodle_login's answer.
type signInAnswer struct {
	Status        string `json:"status"` // waiting, signed_in, failed, use_terminal, needs_site
	Site          string `json:"site,omitempty"`
	Address       string `json:"address,omitempty"`
	BrowserOpened bool   `json:"browserOpened,omitempty"`
	Message       string `json:"message"`
	Command       string `json:"command,omitempty"`
	// Account is the named account this server signs in (none: the
	// default one).
	Account string `json:"account,omitempty"`
}

// loginTool is moodle_login for the registry.
func (si *signIn) loginTool() *tools.Tool {
	return &tools.Tool{
		Name:  toolLogin,
		Title: "Sign in to Moodle",
		Description: "Sign the user in to their Moodle the way the Moodle app does, single sign-on included: opens Moodle's sign-in page in the browser; " +
			"once the user signed in there and allowed the browser to open the moodlemcp link, every tool works, without a restart. " +
			"Call it when a tool says there is no token or no site, or the token is not valid any more, or when the user asks to sign in. " +
			"Give site, the Moodle's address, when no site is set (status needs_site) or the user names it. " +
			"It returns at once (status waiting); after the user says they signed in, call it again: it tells how the sign-in ended " +
			"(signed_in or failed) without opening the page again. A call after that starts a new sign-in. " +
			"Never ask the user for a password, a token or the link in the chat; the site's address is fine to ask for.",
		Group:   tools.GroupLocal,
		NoToken: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{
			"site": map[string]any{"type": "string", "minLength": 4, "maxLength": 300,
				"description": "the Moodle's address, such as https://moodle.example.org; needed when no site is set"},
		}},
		Annotations: tools.Annotations{OpenWorld: true},
		Handler:     si.handle,
	}
}

// handle answers moodle_login (answer), naming a named account in the
// answer.
func (si *signIn) handle(ctx context.Context, s tools.Session, p tools.Policy, r tools.Request) (*tools.Result, error) {
	res, err := si.answer(ctx, s, p, r)
	if a, ok := resultAnswer(res); ok && si.cfg.account != "" {
		a.Account = si.cfg.account
		res.Value = a
	}
	return res, err
}

// resultAnswer is the signInAnswer a result holds.
func resultAnswer(res *tools.Result) (signInAnswer, bool) {
	if res == nil {
		return signInAnswer{}, false
	}
	a, ok := res.Value.(signInAnswer)
	return a, ok
}

func (si *signIn) answer(ctx context.Context, _ tools.Session, _ tools.Policy, r tools.Request) (*tools.Result, error) {
	var args struct {
		Site string `json:"site"`
	}
	if len(r.Args) > 0 {
		if err := json.Unmarshal(r.Args, &args); err != nil {
			return nil, err
		}
	}
	si.mu.Lock()
	defer si.mu.Unlock()
	switch {
	case si.waiting:
		return &tools.Result{Value: signInAnswer{Status: "waiting", Site: si.host, Address: si.addr,
			Message: "The sign-in page is open: sign in there, then allow the browser to open the moodlemcp link. Call moodle_login again once that is done."}}, nil
	case si.ended != "" && !si.told && args.Site == "":
		si.told = true
		status := "failed"
		if si.ok {
			status = "signed_in"
		}
		return &tools.Result{Value: signInAnswer{Status: status, Site: si.host, Message: si.ended}}, nil
	}
	site, answer := si.siteFor(args.Site)
	if answer != nil {
		return &tools.Result{Value: *answer}, nil
	}
	return si.start(ctx, site)
}

// siteFor is the site to sign in to: the session's, or the one the call
// names when the session has none. A site other than the session's is
// refused: the server's site is a setting.
func (si *signIn) siteFor(arg string) (*url.URL, *signInAnswer) {
	cur := si.sess.Site()
	if arg == "" {
		if cur == nil {
			msg := "No Moodle site is set: ask the user for their Moodle's address (such as https://moodle.example.org) and call moodle_login with it as site."
			if why := si.cfg.noSiteWhy(); why != "" {
				msg += " Tell them why, too: " + why + "."
			}
			return nil, &signInAnswer{Status: "needs_site", Message: msg}
		}
		return cur, nil
	}
	u, err := moodle.ParseSite(strings.TrimSpace(arg), si.cfg.AllowPrivateSite)
	if err != nil {
		return nil, &signInAnswer{Status: "failed", Message: "That is not a Moodle address moodlemcp can use: " + tools.PublicError(err) +
			". Ask the user for the address they open Moodle at, such as https://moodle.example.org."}
	}
	if cur != nil && canonicalSite(u) != canonicalSite(cur) {
		return nil, &signInAnswer{Status: "failed", Site: cur.Host,
			Message: "This server is set up for " + cur.String() + ", not " + u.String() + ": change the site setting (or MOODLE_URL) and restart it to use another Moodle."}
	}
	if cur != nil {
		return cur, nil
	}
	return u, nil
}

// start opens the sign-in page of site and waits for the link in the
// background; si.mu is held.
func (si *signIn) start(ctx context.Context, site *url.URL) (*tools.Result, error) {
	// The sign-in works on a copy of the config that names the site; the
	// session takes the site only once the sign-in worked.
	cfg := *si.cfg
	cfg.Site = site.String()
	host := site.Host
	// The two refusals below name their cause: as a tool error the text
	// would be the generic "could not be reached", and the agent would
	// tell the user to try again when nothing will change.
	ts, _, err := targets(ctx, &cfg, "", false)
	if other := (*otherSiteError)(nil); errors.As(err, &other) {
		return &tools.Result{Value: signInAnswer{Status: "failed", Site: host,
			Message: "No sign-in page was opened: the keyring cannot be used, and the token file " + other.file + " holds the token of another Moodle site, which signing in would replace. " +
				"Ask the user to keep this site in an account of its own (the Account setting, MOODLEMCP_ACCOUNT or --account) or to sign in from their terminal with moodlemcp login --browser" + accountFlag(si.cfg.account) + "."}}, nil
	}
	if err != nil {
		return nil, err
	}
	pc, err := fetchPublicConfig(ctx, &cfg, site)
	if errors.Is(err, errNoApp) {
		return &tools.Result{Value: signInAnswer{Status: "failed", Site: host,
			Message: "No sign-in page was opened: " + err.Error() + "."}}, nil
	}
	// A site the call named came from the agent, which text in Moodle
	// content may steer: it is saved only once the user signed in there
	// (await, through save), never before.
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
				"Ask the user to run the command in their own terminal (with a plugin, its binary is in the plugin's data folder, such as ~/.claude/plugins/data/moodlemcp-moodlemcp/bin/), " +
				"sign in in the browser and let the link come back or paste it there; then call any tool again.",
			Command: "moodlemcp login --browser --site " + site.String() + accountFlag(si.cfg.account)}}, nil
	}
	addr := browserLoginURL(site, passport)
	opened := si.desk.openURL(ctx, addr) == nil
	check := func(link string) (string, error) {
		if strings.TrimSpace(link) == "" {
			return "", errBrowserEmpty
		}
		return decodeAppLink(site, passport, link, pc.root())
	}
	si.waiting, si.addr, si.host, si.ended, si.told = true, addr, host, "", false
	go si.await(ln, check, &cfg, site, ts[0])
	msg := "Opened Moodle's sign-in page in the browser: sign in there (single sign-on works), then allow the browser to open the moodlemcp link; it comes back by itself."
	if !opened {
		msg = "Could not open a browser: give the user the address to open. After signing in there, they allow the browser to open the moodlemcp link; it comes back by itself."
	}
	return &tools.Result{Value: signInAnswer{Status: "waiting", Site: host, Address: addr, BrowserOpened: opened,
		Message: msg + " Call moodle_login again once the user has signed in."}}, nil
}

// await takes the link a click hands over, stores the token (and a new
// site) as login does and gives both to the session.
func (si *signIn) await(ln net.Listener, check func(string) (string, error), cfg *config, site *url.URL, t target) {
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
		err = save(si.ctx, cfg, t, tok, true, &out)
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
	si.cfg.Site = cfg.Site
	si.sess.signedIn(site, tok, t.source(cfg))
	si.ended = "Signed in to " + site.Host + "; every tool works now. " + strings.Join(strings.Fields(out.String()), " ")
	si.log.InfoContext(si.ctx, "moodle_login: signed in", "site", site.Host, "store", t.String())
}

// accountFlag is the --account flag of a named account for a command the
// user runs ("" for the default account).
func accountFlag(account string) string {
	if account == "" {
		return ""
	}
	return " --account " + account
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
