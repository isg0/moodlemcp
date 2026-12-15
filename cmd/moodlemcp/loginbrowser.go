// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"crypto/md5" //nolint:gosec // Moodle's app link names the site with MD5 (admin/tool/mobile/launch.php); this only compares.
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// "moodlemcp login --browser" signs in the way the Moodle app does on a
// site with single sign-on (admin/tool/mobile/launch.php, 4.5.17 and
// 5.3.2): the user opens launch.php in a browser with a passport moodlemcp
// made, signs in there, and Moodle answers with a link
// <scheme>://token=base64(md5(wwwroot . passport) ":::" token [":::" privatetoken]).
// The user copies that link and pastes it at a prompt that does not show
// it. moodlemcp checks the md5 against the site and its passport, keeps
// the token and drops the private token unread. Nothing goes to Moodle
// from here: the browser does the sign-in.

// browserScheme is the URL scheme moodlemcp asks launch.php for. A site
// may force its own (tool_mobile's forcedurlscheme), so the link is
// accepted with any scheme launch.php itself would accept.
const browserScheme = "moodlemcp"

// launchSchemeRE is launch.php's check of urlscheme.
var launchSchemeRE = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*$`)

// moodleTokenRE is a token of core_external\util::generate_token_for_current_user:
// md5(uniqid(...)), 32 hex characters (lib/external/classes/util.php).
var moodleTokenRE = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// Fixed browser login errors; none quotes what was pasted.
var (
	errBrowserLink = errors.New("this is not the app link from Moodle's page: on the page Moodle shows after you sign in, " +
		"right-click the link that launches the app, copy the link address and paste it")
	errBrowserOther = errors.New("the link is from another Moodle site or another login attempt: run \"moodlemcp login --browser\" " +
		"again and copy the link from the page of that run; the site address must be the one Moodle itself uses (the address the browser shows)")
	errBrowserEmpty    = errors.New("the link from Moodle's page is needed")
	errBrowserNoClick  = errors.New("no link came from the browser in 15 minutes: run \"moodlemcp login --browser\" again")
	errBrowserUsername = usageErr("--username does not go with --browser: you sign in on Moodle's page in the browser")
)

// browserSteps is what the user does: the click comes back by itself
// (click), or the link is copied and pasted.
func browserSteps(a ansi, host, addr string, click bool) string {
	var b strings.Builder
	b.WriteString("\n" + a.bold("Browser login to "+host) + "\n\n")
	b.WriteString("  " + a.bold("1.") + " Sign in (single sign-on works):\n")
	b.WriteString("     " + a.link(addr) + "\n")
	if click {
		b.WriteString("  " + a.bold("2.") + " Allow the browser to open the moodlemcp link:\n")
		b.WriteString("     it comes back here by itself.\n")
		b.WriteString("  " + a.bold("3.") + " If not, copy that link on Moodle's page (\"Copy link address\")\n")
		b.WriteString("     and paste it below.\n")
	} else {
		b.WriteString("  " + a.bold("2.") + " Copy the \"open the app\" link on Moodle's page (\"Copy link address\")\n")
		b.WriteString("     and paste it below. It holds your token: do not share it.\n")
	}
	b.WriteString("\n" + a.dim("  Moodle says the app plugin is not enabled? Sign out of Moodle and run this again.") + "\n")
	b.WriteString(a.dim("  Other Moodle errors only the site's administrators can fix.") + "\n\n")
	return b.String()
}

// newPassport is a random passport for launch.php.
func newPassport() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", errors.New("cannot make a random value for the login")
	}
	return hex.EncodeToString(b), nil
}

// browserLoginURL is launch.php of site with passport, asking for the
// confirmed page, which shows the link instead of only redirecting.
func browserLoginURL(site *url.URL, passport string) string {
	return site.JoinPath("admin", "tool", "mobile", "launch.php").String() +
		"?service=" + loginService + "&passport=" + url.QueryEscape(passport) + "&urlscheme=" + browserScheme + "&confirmed=1"
}

// decodeAppLink checks the pasted link against site and passport and
// returns the token alone. The link may also be signed with root, the
// wwwroot the site names in its public configuration (another path, a
// www. alias, http where https was typed).
func decodeAppLink(site *url.URL, passport, link string, root ...*url.URL) (string, error) {
	link = strings.TrimSpace(link)
	if strings.Contains(link, "%") {
		var err error
		if link, err = url.PathUnescape(link); err != nil {
			return "", errBrowserLink
		}
	}
	scheme, rest, ok := strings.Cut(link, "://")
	if !ok || !launchSchemeRE.MatchString(scheme) {
		return "", errBrowserLink
	}
	b64, ok := strings.CutPrefix(rest, "token=")
	if !ok {
		return "", errBrowserLink
	}
	// A browser may add a slash after the padding.
	if strings.HasSuffix(b64, "=/") {
		b64 = strings.TrimSuffix(b64, "/")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(b64, "="))
	if err != nil {
		return "", errBrowserLink
	}
	// siteid ::: token [::: privatetoken]; the private token is dropped.
	parts := strings.SplitN(string(raw), ":::", 3)
	if len(parts) < 2 || !moodleTokenRE.MatchString(parts[1]) {
		return "", errBrowserLink
	}
	// Moodle's $CFG->wwwroot has no trailing slash (ParseSite cuts it), a
	// lower-case host and no default port, as canonicalSite.
	for _, u := range append([]*url.URL{site}, root...) {
		if u == nil {
			continue
		}
		sum := md5.Sum([]byte(canonicalSite(u) + passport)) //nolint:gosec // see the import.
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(parts[0])), []byte(hex.EncodeToString(sum[:]))) == 1 {
			return parts[1], nil
		}
	}
	return "", errBrowserOther
}

// Lines about opening the browser.
const (
	browserOpened    = "Opened the address in your browser."
	browserNotOpened = "Could not open a browser: open the address yourself."
)

// browserOptions are login --browser's settings beyond the config.
type browserOptions struct {
	noOpen bool    // --no-open: only print the address
	paste  bool    // --paste: no link handler, no click; only the paste
	desk   desktop // the browser and the link handler
}

// browserClickWait is how long a login whose stdin has ended waits for
// the click (errBrowserNoClick names it).
const browserClickWait = 15 * time.Minute

// loginBrowser is "moodlemcp login --browser".
func loginBrowser(ctx context.Context, cfg *config, store string, opts browserOptions, stdin io.Reader, stdout, stderr io.Writer) error {
	site, err := parseLoginSite(cfg)
	if err != nil {
		return err
	}
	ts, note, err := targets(ctx, cfg, store, false)
	if err != nil {
		return err
	}
	pc, err := fetchPublicConfig(ctx, cfg, site)
	if errors.Is(err, errNoApp) {
		return err
	}
	colors := ansiFor(stderr)
	// The handoff writes to stderr while the prompt waits.
	stderr = &lockedWriter{w: stderr}
	if note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	passport, err := newPassport()
	if err != nil {
		return err
	}
	var ln net.Listener
	if !opts.paste {
		ln = listenForClick(ctx, opts.desk, stderr, colors)
	}
	addr := browserLoginURL(site, passport)
	_, _ = fmt.Fprint(stderr, browserSteps(colors, site.Host, addr, ln != nil))
	if !opts.noOpen {
		if opts.desk.openURL(ctx, addr) == nil {
			_, _ = fmt.Fprintln(stderr, colors.green("✓ "+browserOpened))
		} else {
			_, _ = fmt.Fprintln(stderr, colors.yellow("! "+browserNotOpened))
		}
	}
	check := func(link string) (string, error) {
		if strings.TrimSpace(link) == "" {
			return "", errBrowserEmpty
		}
		return decodeAppLink(site, passport, link, pc.root())
	}
	tok, err := awaitLink(ctx, ln, check, stdin, stderr, colors.bold("Link (hidden): "), browserClickWait)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, ansiFor(stdout).green("✓ Logged in to "+site.Host+" through the browser."))
	return saveLogin(ctx, cfg, ts[0], tok, stdout)
}

// registeredLine says the link handler was just registered.
const registeredLine = "Registered moodlemcp:// links (undo: moodlemcp login --unregister)."

// listenForClick registers the link handler when it is not yet and
// listens for the link a click hands over; nil when the link can only be
// pasted. It says in one line what it registered or why it could not.
func listenForClick(ctx context.Context, desk desktop, stderr io.Writer, colors ansi) net.Listener {
	changed, err := desk.ensureLinkHandler(ctx)
	switch {
	case errors.Is(err, errLinkUnsupported):
		return nil
	case errors.Is(err, errLinkShadowed):
		// The click may still come back (the desktop's lists differ in
		// what they take first); the paste works either way.
		if changed {
			_, _ = fmt.Fprintln(stderr, colors.dim(registeredLine))
		}
		_, _ = fmt.Fprintln(stderr, "Another program answers moodlemcp:// links on this desktop (xdg-mime query default names it): "+
			"if the link does not come back by itself, paste it as below.")
	case err != nil:
		_, _ = fmt.Fprintf(stderr, "Could not register moodlemcp:// links (%v): paste the link instead.\n", err)
		return nil
	case changed:
		_, _ = fmt.Fprintln(stderr, colors.dim(registeredLine))
	}
	ln, err := listenHandoff(ctx, desk.runDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "The link cannot come back by itself this time (%v); copy it as below.\n", err)
		return nil
	}
	return ln
}

// linkResult is a link's token, or why there is none.
type linkResult struct {
	tok string
	err error
}

// awaitLink waits for the link at the prompt and, with ln, from a click
// at the same time: the first link check takes wins, and a pasted link it
// refuses ends the login as before. A click's refused link is only
// noted. With ln, an empty paste does not end the login: a terminal asks
// again, and stdin at its end (not a terminal) leaves the click, for at
// most clickWait. When the click wins, the prompt ends with the
// terminal's echo set back.
func awaitLink(ctx context.Context, ln net.Listener, check func(string) (string, error), stdin io.Reader, stderr io.Writer,
	prompt string, clickWait time.Duration,
) (string, error) {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	in := bufio.NewReader(stdin)
	pasted := make(chan linkResult, 1)
	paste := func() {
		link, err := readSecret(pctx, in, stdin, prompt, stderr)
		if err != nil {
			pasted <- linkResult{err: err}
			return
		}
		tok, err := check(link)
		pasted <- linkResult{tok, err}
	}
	go paste()
	if ln == nil {
		r := <-pasted
		return r.tok, r.err
	}
	clicked := make(chan linkResult, 1)
	var wg sync.WaitGroup
	wg.Go(func() {
		tok, err := serveHandoff(ln, check, func(err error) {
			_, _ = fmt.Fprintf(stderr, "\nmoodlemcp refused a link from the browser (%v); still waiting for the link of this run.\n", err)
		})
		clicked <- linkResult{tok, err}
	})
	defer func() {
		_ = ln.Close()
		wg.Wait()
	}()
	_, tty := terminal(stdin)
	// noPaste runs once stdin has ended without a link: then only the
	// click is left, until clickWait.
	var noPaste <-chan time.Time
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case r := <-pasted:
			if !errors.Is(r.err, errBrowserEmpty) {
				return r.tok, r.err
			}
			if tty {
				go paste()
				continue
			}
			_, _ = fmt.Fprintln(stderr, "\nNothing was pasted: still waiting for the link from the browser (Ctrl+C ends the login).")
			timer = time.NewTimer(clickWait)
			noPaste = timer.C
		case r := <-clicked:
			if r.err != nil {
				if noPaste != nil {
					return "", errBrowserEmpty
				}
				r = <-pasted
				return r.tok, r.err
			}
			if noPaste == nil {
				cancel()
				<-pasted
			}
			if !tty {
				_, _ = fmt.Fprintln(stderr)
			}
			_, _ = fmt.Fprintln(stderr, "Received the link from the browser.")
			return r.tok, nil
		case <-noPaste:
			return "", errBrowserNoClick
		case <-ctx.Done():
			if noPaste != nil {
				return "", errCanceled
			}
			// The prompt ends with ctx and says so.
			r := <-pasted
			return r.tok, r.err
		}
	}
}

// lockedWriter lets goroutines share a writer.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
