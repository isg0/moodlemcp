// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The login page of a stand-in Moodle, as login/token.php answers on 4.5
// and 5.3: POST only (5.x refuses the user name or password in the URL),
// {"token", "privatetoken"} on success, the AJAX error object otherwise.
const (
	loginUser     = "sam"
	loginPassword = "pass-WORD-7781" //nolint:gosec // a test password for the stand-in site
	privateToken  = "PRIVATE-tok-should-never-show-0099"
)

func loginSite(t *testing.T, calls *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lib/ajax/service-nologin.php" {
			// The site gives no public configuration: login goes on as before.
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		if r.URL.Path != "/login/token.php" || r.Method != http.MethodPost || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.PostForm.Get("service") != "moodle_mobile_app" {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Web service is not available", "errorcode": "servicenotavailable"})
			return
		}
		if r.PostForm.Get("username") != loginUser || r.PostForm.Get("password") != loginPassword {
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "Invalid login, please try again UPSTREAM-TEXT", "errorcode": "invalidlogin",
				"stacktrace": nil, "debuginfo": nil, "reproductionlink": nil})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": testmoodle.Token, "privatetoken": privateToken})
	}))
	t.Cleanup(srv.Close)
	return srv
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginStoresTheTokenAndNothingElse(t *testing.T) {
	isolate(t)
	var calls atomic.Int32
	srv := loginSite(t, &calls)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}

	code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
	if code != 0 || !strings.Contains(out, "Logged in to") || !strings.Contains(out, "Saved the token in the Secret Service keyring") {
		t.Fatalf("login: %d %s %s", code, out, errs)
	}
	all := out + errs + k.logs(t)
	for _, secret := range []string{loginPassword, privateToken, testmoodle.Token} {
		if strings.Contains(all, secret) {
			t.Errorf("%q shows in the output or the keyring tool's arguments:\n%s", secret, all)
		}
	}
	if !strings.Contains(errs, "Password (not shown, never stored)") {
		t.Errorf("no password prompt: %s", errs)
	}
	code, out, _ = runCmd(t, []string{"token", "status", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "In use:    the keyring") {
		t.Errorf("after login: %s", out)
	}
	// --username leaves only the password on stdin; --store file.
	code, out, errs = runCmd(t, []string{"login", "--allow-private-site", "--username", loginUser, "--store", "file"}, e, loginPassword)
	if code != 0 || !strings.Contains(out, "the token file") {
		t.Errorf("login --username --store file: %d %s %s", code, out, errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginErrorsAreFixedTexts(t *testing.T) {
	isolate(t)
	var calls atomic.Int32
	srv := loginSite(t, &calls)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}

	code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\nwrong-password\n")
	if code != 1 || !strings.Contains(errs, "single sign-on") || !strings.Contains(errs, "moodlemcp token set") ||
		strings.Contains(out+errs, "UPSTREAM-TEXT") || strings.Contains(out+errs, "wrong-password") {
		t.Errorf("wrong password: %d %s %s", code, out, errs)
	}
	if _, found, _ := mustKeyring(t, k).get(t.Context(), srv.URL); found {
		t.Error("a refused login stored something")
	}
	// Nothing typed: no request.
	before := calls.Load()
	if code, _, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, "\n\n"); code != 1 || !strings.Contains(errs, "user name and the password are needed") || calls.Load() != before {
		t.Errorf("empty login: %d %s", code, errs)
	}
	// Plain http needs --allow-private-site.
	if code, _, errs := runCmd(t, []string{"login"}, e, loginUser+"\n"+loginPassword+"\n"); code != 2 || !strings.Contains(errs, "https://") {
		t.Errorf("http site: %d %s", code, errs)
	}
	// A loopback site over https without --allow-private-site is blocked;
	// a site that does not answer is unreachable.
	loop := map[string]string{"MOODLE_URL": strings.Replace(srv.URL, "http://", "https://", 1), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	if code, _, errs := runCmd(t, []string{"login"}, loop, loginUser+"\n"+loginPassword+"\n"); code != 1 || !strings.Contains(errs, "does not reach") {
		t.Errorf("blocked site: %d %s", code, errs)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	down := map[string]string{"MOODLE_URL": gone.URL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	if code, _, errs := runCmd(t, []string{"login", "--allow-private-site"}, down, loginUser+"\n"+loginPassword+"\n"); code != 1 || !strings.Contains(errs, "could not be reached") {
		t.Errorf("site down: %d %s", code, errs)
	}
	for name, h := range map[string]http.HandlerFunc{
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://elsewhere.example/login/token.php", http.StatusFound)
		},
		"not moodle": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>UPSTREAM-TEXT</html>")) },
		"unknown code": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"error":"UPSTREAM-TEXT","errorcode":"somethingnew"}`))
		},
		"bad token": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"token":"x y"}`)) },
		"too long": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"token":"` + strings.Repeat("a", 70<<10) + `"}`))
		},
		"maintenance": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"error":"UPSTREAM-TEXT","errorcode":"sitemaintenance"}`))
		},
	} {
		other := httptest.NewServer(h)
		e := map[string]string{"MOODLE_URL": other.URL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
		code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
		other.Close()
		if code != 1 || strings.Contains(out+errs, "UPSTREAM-TEXT") || strings.Contains(out+errs, "elsewhere") {
			t.Errorf("%s: %d %s %s", name, code, out, errs)
		}
		want := map[string]string{"redirect": "the address redirects", "not moodle": "did not answer like a Moodle site",
			"unknown code": "Moodle refused the login", "bad token": "did not answer like a Moodle site", "too long": "did not answer like a Moodle site", "maintenance": "maintenance mode"}[name]
		if !strings.Contains(errs, want) {
			t.Errorf("%s: %s, want %q", name, errs, want)
		}
	}
}

// mustKeyring is the stand-in's keyring.
func mustKeyring(t *testing.T, s *standIn) *keyring {
	t.Helper()
	kr, err := findKeyring("linux", "", s.dir)
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

// The login request carries the password in the POST body only.
func TestLoginRequestShape(t *testing.T) {
	t.Parallel()
	var got struct {
		method, path, query, ctype string
		form                       map[string][]string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path, got.query, got.ctype = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type")
		_ = r.ParseForm()
		got.form = r.PostForm
		_, _ = w.Write([]byte(`{"token":"` + testmoodle.Token + `","privatetoken":null}`))
	}))
	defer srv.Close()
	cfg := &config{Site: srv.URL + "/moodle", AllowPrivateSite: true}
	site, err := moodle.ParseSite(cfg.Site, true)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := requestToken(t.Context(), cfg, site, loginUser, loginPassword)
	if err != nil || tok != testmoodle.Token {
		t.Fatalf("requestToken: %v", err)
	}
	if got.method != http.MethodPost || got.path != "/moodle/login/token.php" || got.query != "" || got.ctype != "application/x-www-form-urlencoded" ||
		got.form["password"][0] != loginPassword || got.form["service"][0] != "moodle_mobile_app" || got.form["username"][0] != loginUser {
		t.Errorf("request: %+v", got)
	}
}
