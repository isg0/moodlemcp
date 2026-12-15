// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// An error code moodlemcp does not know (such as an account that may not
// create a token for the app service) does not blame the password alone:
// the text names the token page and token set as the way out.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAnUnknownLoginErrorPointsToTheTokenPage(t *testing.T) {
	isolate(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error":"UPSTREAM-TEXT","errorcode":"nopermissions"}`))
	}))
	t.Cleanup(srv.Close)
	e := map[string]string{"MOODLE_URL": srv.URL, "PATH": t.TempDir()}
	code, out, errs := runCmd(t, []string{"login", "--allow-private-site", "--store", "file"}, e, loginUser+"\n"+loginPassword+"\n")
	if code != 1 || strings.Contains(out+errs, "UPSTREAM-TEXT") || !strings.Contains(errs, "Security keys") || !strings.Contains(errs, "moodlemcp token set") {
		t.Errorf("unknown login error: %d %s %s", code, out, errs)
	}
}
