// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every error code login/token.php throws (4.5.17 and 5.3.2, with
// core_external\util::generate_token_for_current_user) has a fixed text
// with a next step; Moodle's own message never shows.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginErrorCodesHaveFixedTexts(t *testing.T) {
	isolate(t)
	for code, want := range map[string][]string{
		"invalidlogin":                 {"moodlemcp login --browser", "Moodle administrators", "moodlemcp token set"},
		"cannotcreatetoken":            {"may not create a token", "Moodle administrators"},
		"missingrequiredcapability":    {"lacks a permission", "Moodle administrators"},
		"usernotallowed":               {"limited to certain users", "Moodle administrators"},
		"invalidtimedtoken":            {"has expired", "Moodle administrators"},
		"invalidiptoken":               {"certain network addresses", "VPN"},
		"servicenotavailable":          {"does not offer the Moodle app service"},
		"enablewsdescription":          {"web services turned off"},
		"sitemaintenance":              {"maintenance mode"},
		"usernotconfirmed":             {"not confirmed"},
		"passwordisexpired":            {"password has expired"},
		"noguest":                      {"guest account"},
		"restoredaccountresetpassword": {"needs a new password"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"error":"UPSTREAM-TEXT","errorcode":"` + code + `"}`))
		}))
		e := map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()}
		exit, out, errs := runCmd(t, []string{"login", "--allow-private-site", "--store", "file"}, e, loginUser+"\n"+loginPassword+"\n")
		srv.Close()
		if exit != 1 || strings.Contains(out+errs, "UPSTREAM-TEXT") || strings.Contains(errs, "for a reason moodlemcp does not know") {
			t.Errorf("%s: %d %s %s", code, exit, out, errs)
		}
		for _, w := range want {
			if !strings.Contains(errs, w) {
				t.Errorf("%s: %q misses %q", code, errs, w)
			}
		}
	}
}
