// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// "moodlemcp login" asks Moodle for a token the way the Moodle app does:
// a POST of the user name, the password and the service moodle_mobile_app
// to login/token.php (Moodle 4.5 and 5.x: POST only, answer {"token",
// "privatetoken"} or an error object {"error", "errorcode", ...}). The
// password is never stored, printed or kept beyond the request; the
// privatetoken is not even decoded. The token goes to a store
// (tokenSet's targets) and is never printed. It is a command of the
// binary only, never an MCP tool.

// loginService is the web service the token is for: the one the Moodle
// app uses, which a student's token page offers too.
const loginService = "moodle_mobile_app"

// loginTimeout bounds the login request.
const loginTimeout = 30 * time.Second

// maxLoginAnswer caps login/token.php's answer.
const maxLoginAnswer = 64 << 10

// loginErrors are fixed texts for the error codes of login/token.php
// (4.5.17 and 5.3.2; 5.3 has it under public/) and of
// core_external\util::generate_token_for_current_user, which it calls
// (lib/external/classes/util.php); Moodle's own message is never shown.
// "moodlemcp login --browser" meets the same codes of
// generate_token_for_current_user, but on Moodle's page in the browser.
var loginErrors = map[string]string{
	"invalidlogin": "Moodle refused the user name or password. If your Moodle signs you in through another page " +
		"(single sign-on such as Shibboleth, SAML or Microsoft), a password login cannot work here: run \"moodlemcp login --browser\" " +
		"to sign in in your browser, or take the key of the Moodle mobile web service from profile, Preferences, Security keys and run " +
		"\"moodlemcp token set\"; if your Moodle has no Security keys page, ask the site's Moodle administrators for a token",
	"enablewsdescription":          "this Moodle has web services turned off; only its administrators can turn them on",
	"servicenotavailable":          "this Moodle does not offer the Moodle app service (moodle_mobile_app); look for a token under profile, Preferences, Security keys, or ask its administrators",
	"sitemaintenance":              "the Moodle site is in maintenance mode; try again later",
	"usernotconfirmed":             "the Moodle account is not confirmed yet; confirm it from the email Moodle sent, then try again",
	"noguest":                      "the guest account cannot have a token; log in with your own account",
	"passwordisexpired":            "the password has expired; change it on the Moodle site, then try again",
	"restoredaccountresetpassword": "the account was restored and needs a new password; reset it on the Moodle site first",
	"cannotcreatetoken": "Moodle accepted the login, but this account may not create a token for the Moodle app service " +
		"(it has none yet and lacks the permission to create one); ask the site's Moodle administrators",
	"missingrequiredcapability": "Moodle accepted the login, but this account lacks a permission the Moodle app service requires; " +
		"only the site's Moodle administrators can grant it",
	"usernotallowed": "Moodle accepted the login, but the Moodle app service on this site is limited to certain users and this account is not one of them; " +
		"ask the site's Moodle administrators",
	"invalidtimedtoken": "Moodle accepted the login, but this account's access to the Moodle app service has expired; " +
		"ask the site's Moodle administrators",
	"invalidiptoken": "Moodle accepted the login, but this account may use the Moodle app service only from certain network addresses; " +
		"try again from the campus network or its VPN, or ask the site's Moodle administrators",
}

// Fixed login errors.
var (
	// errLoginRefused is an error code without a text of its own: every
	// code login/token.php and generate_token_for_current_user throw in
	// 4.5.17 and 5.3.2 has one, so this is a later line's or a plugin's
	// code. It may be more than a wrong password, so the text names the
	// token page as the way out.
	errLoginRefused = errors.New("Moodle refused the login for a reason moodlemcp does not know: check the user name and password on the Moodle site; " + //nolint:staticcheck // Moodle is a name
		"if they are right, create the token in Moodle (profile, Preferences, Security keys, the Moodle mobile web service) and run \"moodlemcp token set\"")
	errLoginNoMoodle = errors.New("the address did not answer like a Moodle site; check the site address")
	errLoginRedirect = errors.New("the address redirects; open the site in a browser and use the address it ends on")
	errLoginNet      = errors.New("the Moodle site could not be reached; check the address and your connection")
	errLoginEmpty    = errors.New("the user name and the password are needed")
)

// loginCommand is "moodlemcp login".
func loginCommand(ctx context.Context, args []string, getenv env, stdin io.Reader, stdout, stderr io.Writer) int {
	if slices.Contains(args, "--unregister") || slices.Contains(args, "-unregister") {
		for _, a := range args {
			switch a {
			case "--unregister", "-unregister", "--browser", "-browser":
			default:
				return exitCode(usageErr("--unregister goes alone: moodlemcp login --unregister"), stderr)
			}
		}
		return exitCode(unregisterLinks(ctx, newDesktop(getenv), stdout), stderr)
	}
	var store, username string
	var browser, noOpen, paste bool
	cfg, err := storeConfig(ctx, args, getenv, &store, &loginFlags{username: &username, browser: &browser, noOpen: &noOpen, paste: &paste})
	if err != nil {
		return exitCode(err, stderr)
	}
	if browser {
		if username != "" {
			return exitCode(errBrowserUsername, stderr)
		}
		opts := browserOptions{noOpen: noOpen, paste: paste, desk: newDesktop(getenv)}
		return exitCode(loginBrowser(ctx, cfg, store, opts, stdin, stdout, stderr), stderr)
	}
	return exitCode(login(ctx, cfg, store, username, stdin, stdout, stderr), stderr)
}

// parseLoginSite is the configured site; a bad one is a usage error.
func parseLoginSite(cfg *config) (*url.URL, error) {
	site, err := moodle.ParseSite(cfg.Site, cfg.AllowPrivateSite)
	if err != nil {
		return nil, &commandError{code: 2, err: err}
	}
	return site, nil
}

// saveLogin stores a login's token in t and names the next step.
func saveLogin(ctx context.Context, cfg *config, t target, tok string, stdout io.Writer) error {
	if err := save(ctx, cfg, t, tok, true, stdout); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(stdout, "Run \"moodlemcp check\" to see the site and the functions the token may call.")
	return nil
}

func login(ctx context.Context, cfg *config, store, username string, stdin io.Reader, stdout, stderr io.Writer) error {
	site, err := parseLoginSite(cfg)
	if err != nil {
		return err
	}
	ts, note, err := targets(ctx, cfg, store, false)
	if err != nil {
		return err
	}
	if note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	// The site's public configuration says up front whether the app may
	// sign in at all and how the site wants it to.
	switch pc, err := fetchPublicConfig(ctx, cfg, site); {
	case errors.Is(err, errNoApp):
		return err
	case err == nil && pc.browserOnly():
		_, _ = fmt.Fprintln(stderr, browserHint)
	}
	r := bufio.NewReader(stdin)
	if username = strings.TrimSpace(username); username == "" {
		_, _ = fmt.Fprintf(stderr, "Moodle user name for %s: ", site.Host)
		if username, err = readLine(ctx, r); err != nil {
			return err
		}
		username = strings.TrimSpace(username)
	}
	password, err := readSecret(ctx, r, stdin, "Password (not shown, never stored): ", stderr)
	if err != nil {
		return err
	}
	if username == "" || password == "" {
		return errLoginEmpty
	}
	tok, err := requestToken(ctx, cfg, site, username, password)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Logged in to %s as %s.\n", site.Host, username)
	return saveLogin(ctx, cfg, ts[0], tok, stdout)
}

// requestToken posts the login to login/token.php and returns the token.
func requestToken(ctx context.Context, cfg *config, site *url.URL, username, password string) (string, error) {
	nopts := netOptions(site, cfg.AllowPrivateSite, nil)
	nopts.Timeout, nopts.MaxBytes, nopts.MaxRedirects = loginTimeout, maxLoginAnswer, 0
	client := netguard.New(nopts)
	form := url.Values{"username": {username}, "password": {password}, "service": {loginService}}
	ctx, cancel := context.WithTimeout(netguard.WithoutRedirects(ctx), loginTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, site.JoinPath("login", "token.php").String(), strings.NewReader(form.Encode())) //nolint:gosec // the configured site, dialed through netguard
	if err != nil {
		return "", errLoginNoMoodle
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, netguard.ErrBlocked) {
			return "", fmt.Errorf("the Moodle site is on an address moodlemcp does not reach: %w", netguard.ErrBlocked)
		}
		return "", errLoginNet
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return "", errLoginRedirect
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxLoginAnswer+1))
	if err != nil || len(raw) > maxLoginAnswer {
		return "", errLoginNoMoodle
	}
	// Only these fields are decoded: the privatetoken never is.
	var ans struct {
		Token     *string `json:"token"`
		ErrorCode *string `json:"errorcode"`
	}
	if json.Unmarshal(raw, &ans) != nil {
		return "", errLoginNoMoodle
	}
	if ans.ErrorCode != nil {
		if text, ok := loginErrors[*ans.ErrorCode]; ok {
			return "", errors.New(text)
		}
		return "", errLoginRefused
	}
	if ans.Token == nil || resp.StatusCode != http.StatusOK {
		return "", errLoginNoMoodle
	}
	tok, err := checkToken(*ans.Token)
	if err != nil {
		return "", errLoginNoMoodle
	}
	return tok, nil
}
