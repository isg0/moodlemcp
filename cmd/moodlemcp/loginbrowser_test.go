// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/md5" //nolint:gosec // Moodle's app link names the site with MD5 (admin/tool/mobile/launch.php).
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A token and a private token as admin/tool/mobile/launch.php puts them
// in the app link: the token is md5(uniqid(...)), 32 hex characters; the
// private token is random_string(64).
const (
	browserToken   = "0123456789abcdef0123456789abcdef"
	browserPrivate = "PRIVATEtokenSHOULDneverSHOWanywhereAtAll0123456789abcdefABCDEFGH"
)

// appLink is the href of the launch link on Moodle's confirmed page:
// <scheme>://token=base64(md5(wwwroot . passport) ::: token [::: privatetoken]).
func appLink(scheme, wwwroot, passport, token, private string) string {
	sum := md5.Sum([]byte(wwwroot + passport)) //nolint:gosec // see the import.
	s := hex.EncodeToString(sum[:]) + ":::" + token
	if private != "" {
		s += ":::" + private
	}
	return scheme + "://token=" + base64.StdEncoding.EncodeToString([]byte(s))
}

func TestDecodeAppLink(t *testing.T) {
	t.Parallel()
	site, err := moodle.ParseSite("https://moodle.example.org/", false)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := moodle.ParseSite("https://www.example.org/moodle", false)
	if err != nil {
		t.Fatal(err)
	}
	const pass = "7f3a9c01b2d4e6f8a0c2e4f6a8b0c2d4" //nolint:gosec // a test passport
	good := appLink("moodlemcp", "https://moodle.example.org", pass, browserToken, browserPrivate)
	for name, c := range map[string]struct {
		sub  bool
		link string
		want error
	}{
		"good":                   {false, good, nil},
		"no private token":       {false, appLink("moodlemcp", "https://moodle.example.org", pass, browserToken, ""), nil},
		"forced scheme":          {false, appLink("edu.example-app+x", "https://moodle.example.org", pass, browserToken, browserPrivate), nil},
		"spaces around":          {false, "  " + good + "\t", nil},
		"percent-encoded":        {false, strings.ReplaceAll(good, "=", "%3D"), nil},
		"no padding":             {false, strings.TrimRight(good, "="), nil},
		"site with a path":       {true, appLink("moodlemcp", "https://www.example.org/moodle", pass, browserToken, browserPrivate), nil},
		"wrong passport":         {false, appLink("moodlemcp", "https://moodle.example.org", "another", browserToken, browserPrivate), errBrowserOther},
		"wrong site":             {false, appLink("moodlemcp", "https://other.example.org", pass, browserToken, browserPrivate), errBrowserOther},
		"trailing slash wwwroot": {false, appLink("moodlemcp", "https://moodle.example.org/", pass, browserToken, browserPrivate), errBrowserOther},
		"garbage":                {false, "hello", errBrowserLink},
		"web address":            {false, "https://moodle.example.org/admin/tool/mobile/launch.php", errBrowserLink},
		"bad scheme":             {false, strings.Replace(good, "moodlemcp://", "1x://", 1), errBrowserLink},
		"no token=":              {false, strings.Replace(good, "token=", "", 1), errBrowserLink},
		"not base64":             {false, "moodlemcp://token=!!!not-base64!!!", errBrowserLink},
		"one part":               {false, "moodlemcp://token=" + base64.StdEncoding.EncodeToString([]byte("abc")), errBrowserLink},
		"token not hex":          {false, appLink("moodlemcp", "https://moodle.example.org", pass, "faketoken-5c1e7a9b3d2f4e6a8b0c12", ""), errBrowserLink},
		"token too short":        {false, appLink("moodlemcp", "https://moodle.example.org", pass, browserToken[:31], ""), errBrowserLink},
	} {
		s := site
		if c.sub {
			s = sub
		}
		tok, err := decodeAppLink(s, pass, c.link)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
			continue
		}
		if c.want == nil && tok != browserToken {
			t.Errorf("%s: token %q, want the token alone", name, tok)
		}
		if err != nil && (strings.Contains(err.Error(), browserToken) || strings.Contains(err.Error(), "token=")) {
			t.Errorf("%s: the error quotes the link: %v", name, err)
		}
	}
}

// The site as typed may differ from Moodle's wwwroot in the host's case
// and the default port.
func TestDecodeAppLinkTakesTheSiteAsMoodleSpellsIt(t *testing.T) {
	t.Parallel()
	typed, err := moodle.ParseSite("https://Moodle.Example.org:443/", false)
	if err != nil {
		t.Fatal(err)
	}
	link := appLink("moodlemcp", "https://moodle.example.org", "p", browserToken, "")
	if tok, err := decodeAppLink(typed, "p", link); err != nil || tok != browserToken {
		t.Errorf("decode: %v", err)
	}
}

// The launch address is Moodle's app sign-in page with the passport,
// the moodlemcp scheme and confirmed=1, in this order.
func TestBrowserLoginURL(t *testing.T) {
	t.Parallel()
	site, err := moodle.ParseSite("https://www.example.org/moodle/", false)
	if err != nil {
		t.Fatal(err)
	}
	got := browserLoginURL(site, "abc123")
	want := "https://www.example.org/moodle/admin/tool/mobile/launch.php?service=moodle_mobile_app&passport=abc123&urlscheme=moodlemcp&confirmed=1"
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	a, err := newPassport()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newPassport()
	if len(a) < 32 || a == b || !regexp.MustCompile(`^[0-9a-f]+$`).MatchString(a) {
		t.Errorf("passports %q %q", a, b)
	}
}

// pasteAfterPrompt stands in for the user: it reads the passport from
// what was printed before its first Read and answers with line(passport).
type pasteAfterPrompt struct {
	errs *bytes.Buffer
	line func(passport string) string
	r    io.Reader
}

var passportRE = regexp.MustCompile(`passport=([0-9a-f]+)&urlscheme=moodlemcp&confirmed=1`)

func (p *pasteAfterPrompt) Read(b []byte) (int, error) {
	if p.r == nil {
		pass := ""
		if m := passportRE.FindStringSubmatch(p.errs.String()); m != nil {
			pass = m[1]
		}
		p.r = strings.NewReader(p.line(pass))
	}
	return p.r.Read(b)
}

// runBrowserLogin runs "moodlemcp login --browser" with the link line(passport) pasted.
func runBrowserLogin(t *testing.T, args []string, e map[string]string, line func(string) string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	in := &pasteAfterPrompt{errs: &errs, line: line}
	code := run(t.Context(), append([]string{"login", "--browser"}, args...), envOf(e), in, &out, &errs)
	all := out.String() + errs.String()
	for _, secret := range []string{browserToken, browserPrivate} {
		if strings.Contains(all, secret) {
			t.Fatalf("the output holds %q: %s", secret, all)
		}
	}
	return code, out.String(), errs.String()
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginStoresTheToken(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	good := func(pass string) string {
		return appLink("moodlemcp", siteURL, pass, browserToken, browserPrivate) + "\n"
	}

	code, out, errs := runBrowserLogin(t, nil, e, good)
	if code != 0 || !strings.Contains(out, "Logged in to moodle.example.org") || !strings.Contains(out, "Saved the token in the Secret Service keyring") ||
		!strings.Contains(out, `Run "moodlemcp check"`) {
		t.Fatalf("login --browser: %d %s %s", code, out, errs)
	}
	for _, want := range []string{siteURL + "/admin/tool/mobile/launch.php?service=moodle_mobile_app&passport=", "Copy link address", "Link (hidden)"} {
		if !strings.Contains(errs, want) {
			t.Errorf("the steps miss %q: %s", want, errs)
		}
	}
	if logs := k.logs(t); strings.Contains(logs, browserToken) || strings.Contains(logs, browserPrivate) {
		t.Errorf("a token in the keyring tool's arguments: %s", logs)
	}
	if tok, found, err := mustKeyring(t, k).get(t.Context(), siteURL); err != nil || !found || tok != browserToken {
		t.Errorf("keyring after login --browser: %v %v (token stored: %v)", err, found, tok == browserToken)
	}

	// --store file writes the token file with the site, never the private token.
	code, out, errs = runBrowserLogin(t, []string{"--store", "file"}, e, good)
	if code != 0 || !strings.Contains(out, "the token file") {
		t.Fatalf("login --browser --store file: %d %s %s", code, out, errs)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "moodlemcp", "token")) //nolint:gosec // the test's own temp dir
	if err != nil || !strings.HasPrefix(string(raw), browserToken+"\n") || strings.Contains(string(raw), browserPrivate) {
		t.Errorf("token file: %v (private token in it: %v)", err, strings.Contains(string(raw), browserPrivate))
	}
	// Another site's token file is not replaced without --force.
	e2 := map[string]string{"MOODLE_URL": "https://other.example.org", "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	other := func(pass string) string {
		return appLink("moodlemcp", "https://other.example.org", pass, browserToken, "") + "\n"
	}
	if code, _, errs := runBrowserLogin(t, []string{"--store", "file"}, e2, other); code != 1 || !strings.Contains(errs, "another Moodle site") {
		t.Errorf("other site's token file: %d %s", code, errs)
	}
	if code, out, errs := runBrowserLogin(t, []string{"--store", "file", "--force"}, e2, other); code != 0 || !strings.Contains(out, "Saved the token") {
		t.Errorf("--force: %d %s %s", code, out, errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginRefusesAWrongLink(t *testing.T) {
	dir := isolate(t)
	const siteURL = "https://moodle.example.org"
	e := map[string]string{"MOODLE_URL": siteURL, "PATH": t.TempDir()}
	def := filepath.Join(dir, "moodlemcp", "token")
	for name, c := range map[string]struct {
		line func(string) string
		want string
	}{
		"another attempt": {func(string) string { return appLink("moodlemcp", siteURL, "old", browserToken, browserPrivate) + "\n" }, "another login attempt"},
		"another site": {func(p string) string {
			return appLink("moodlemcp", "https://other.example.org", p, browserToken, browserPrivate) + "\n"
		}, "another Moodle site"},
		"garbage":   {func(string) string { return "not a link\n" }, "copy the link address"},
		"nothing":   {func(string) string { return "\n" }, "the link from Moodle's page is needed"},
		"too long":  {func(string) string { return strings.Repeat("a", 5000) + "\n" }, "too long"},
		"no answer": {func(string) string { return "" }, "the link from Moodle's page is needed"},
	} {
		code, out, errs := runBrowserLogin(t, []string{"--store", "file"}, e, c.line)
		if code != 1 || !strings.Contains(errs, c.want) || strings.Contains(out, "Saved") || strings.Contains(errs, "not a link") {
			t.Errorf("%s: %d %s %s, want %q", name, code, out, errs, c.want)
		}
		if _, err := os.Stat(def); err == nil {
			t.Fatalf("%s: a refused link stored a token", name)
		}
	}
	if code, _, errs := runBrowserLogin(t, []string{"--username", "sam"}, e, func(string) string { return "" }); code != 2 || !strings.Contains(errs, "--username") {
		t.Errorf("--browser with --username: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"login", "--browser", "--site", "http://moodle.example.org"}, e, ""); code != 2 || !strings.Contains(errs, "https://") {
		t.Errorf("http site: %d %s", code, errs)
	}
}

// The help names the browser login.
func TestHelpNamesTheBrowserLogin(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	usage(&b)
	if !strings.Contains(b.String(), "--browser") || !strings.Contains(b.String(), "single sign-on") {
		t.Errorf("help: %s", b.String())
	}
}
