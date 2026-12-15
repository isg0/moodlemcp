// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// brokenStoreTool stands in for a secret-tool whose lookups work (no
// entry yet) but whose store fails: the keyring takes nothing.
const brokenStoreTool = `case $1 in
lookup) exit 1 ;;
store) cat > /dev/null; exit 3 ;;
*) exit 2 ;;
esac
`

// A login whose token cannot be saved fails with the save's error and
// exit 1: the user must not think a token is stored. A login that saves
// ends with the next step.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginFailsWhenTheTokenCannotBeSaved(t *testing.T) {
	isolate(t)
	var calls atomic.Int32
	srv := loginSite(t, &calls)
	e := sessionEnv(srv.URL, writeStandIn(t, "secret-tool", brokenStoreTool))
	code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
	if code != 1 || !strings.Contains(errs, "the keyring tool failed") || strings.Contains(out, "Saved the token") || strings.Contains(out, "moodlemcp check") {
		t.Errorf("login with a keyring that takes nothing: %d %q %q", code, out, errs)
	}
	k := newStandIn(t, "secret-tool", secretToolScript)
	e["PATH"] = k.dir
	code, out, errs = runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
	if code != 0 || !strings.Contains(out, "Saved the token") || !strings.Contains(out, `Run "moodlemcp check"`) {
		t.Errorf("login: %d %q %q", code, out, errs)
	}
}

// A login while the keyring cannot be read tells the user that the
// token goes to the token file instead, and it does.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginSaysTheTokenGoesToTheFile(t *testing.T) {
	dir := isolate(t)
	var calls atomic.Int32
	srv := loginSite(t, &calls)
	e := sessionEnv(srv.URL, writeStandIn(t, "secret-tool", lockedSecretTool))
	code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
	def := filepath.Join(dir, "moodlemcp", "token")
	if code != 0 || !strings.Contains(errs, "The token goes to the token file "+def+" instead.") || !strings.Contains(errs, "could not be read") {
		t.Errorf("login with a locked keyring: %d %q %q", code, out, errs)
	}
	if _, err := os.Stat(def); err != nil {
		t.Errorf("the token file: %v", err)
	}
}

// The login answer's edges: a 300 redirects, a 400 is not Moodle, and an
// answer of exactly the size limit is read (one byte more is not).
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginAnswerEdges(t *testing.T) {
	isolate(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	answer := func(n int) []byte {
		b := []byte(`{"token":"` + testmoodle.Token + `"}`)
		return append(b, []byte(strings.Repeat(" ", n-len(b)))...)
	}
	for _, c := range []struct {
		name   string
		status int
		body   []byte
		code   int
		want   string
	}{
		{"300", http.StatusMultipleChoices, nil, 1, "the address redirects"},
		{"400", http.StatusBadRequest, []byte("<html>bad</html>"), 1, "did not answer like a Moodle site"},
		{"exactly the limit", http.StatusOK, answer(maxLoginAnswer), 0, ""},
		{"one byte over", http.StatusOK, answer(maxLoginAnswer + 1), 1, "did not answer like a Moodle site"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write(c.body)
		}))
		e := map[string]string{"MOODLE_URL": srv.URL, "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
		code, out, errs := runCmd(t, []string{"login", "--allow-private-site"}, e, loginUser+"\n"+loginPassword+"\n")
		srv.Close()
		if code != c.code || !strings.Contains(errs, c.want) {
			t.Errorf("%s: %d %q %q", c.name, code, out, errs)
		}
	}
}
