// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// configSite is a stand-in Moodle that answers its public configuration
// through lib/ajax/service-nologin.php as 4.5 and 5.3 do, with wwwroot
// root (empty: its own address), and login/token.php.
func configSite(t *testing.T, cfg map[string]any, root string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/lib/ajax/service-nologin.php":
			body, _ := io.ReadAll(r.Body)
			if r.Method != http.MethodPost || r.URL.Query().Get("info") != "tool_mobile_get_public_config" ||
				r.Header.Get("Cookie") != "" || strings.Contains(string(body), "token") ||
				!strings.Contains(string(body), `"methodname":"tool_mobile_get_public_config"`) {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			data := map[string]any{"wwwroot": srv.URL, "httpswwwroot": srv.URL, "sitename": "Stand-in", "typeoflogin": 1,
				"enablewebservices": 1, "enablemobilewebservice": 1, "launchurl": srv.URL + "/admin/tool/mobile/launch.php"}
			if root != "" {
				data["wwwroot"], data["httpswwwroot"] = root, root
			}
			for k, v := range cfg {
				data[k] = v
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"error": false, "data": data}})
		case "/login/token.php":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": testmoodle.Token})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A site that turned the app off is named before anything is asked.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginRefusesASiteWithoutTheApp(t *testing.T) {
	isolate(t)
	srv := configSite(t, map[string]any{"enablemobilewebservice": 0}, "")
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()}
	for _, args := range [][]string{{"login", "--allow-private-site", "--store", "file"}, {"login", "--browser", "--allow-private-site", "--store", "file", "--no-open", "--paste"}} {
		code, _, errs := runCmd(t, args, e, loginUser+"\n"+loginPassword+"\n")
		if code != 1 || !strings.Contains(errs, "does not let the Moodle app in") || strings.Contains(errs, "Password") || strings.Contains(errs, "launch.php") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
}

// A site that signs the app in through the browser says so before the
// password is asked; the password still goes to token.php.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginNamesTheBrowserLoginUpFront(t *testing.T) {
	isolate(t)
	srv := configSite(t, map[string]any{"typeoflogin": 2}, "")
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"login", "--allow-private-site", "--store", "file"}, e, loginUser+"\n"+loginPassword+"\n")
	if code != 0 || !strings.Contains(out, "Logged in") || !strings.Contains(errs, `"moodlemcp login --browser"`) ||
		strings.Index(errs, "login --browser") > strings.Index(errs, "Password") {
		t.Errorf("%d %s %s", code, out, errs)
	}
}

// The browser link is signed with Moodle's own wwwroot, which may differ
// from the address typed (here another path).
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBrowserLoginTakesMoodlesWWWRoot(t *testing.T) {
	isolate(t)
	var root string
	srv := configSite(t, nil, "")
	root = srv.URL + "/moodle"
	srv2 := configSite(t, nil, root)
	e := map[string]string{"MOODLE_URL": srv2.URL, "PATH": t.TempDir()}
	code, out, errs := runBrowserLogin(t, []string{"--allow-private-site", "--store", "file", "--no-open", "--paste"}, e, func(p string) string {
		return appLink("moodlemcp", root, p, browserToken, "") + "\n"
	})
	if code != 0 || !strings.Contains(out, "Logged in") {
		t.Errorf("%d %s %s", code, out, errs)
	}
}
