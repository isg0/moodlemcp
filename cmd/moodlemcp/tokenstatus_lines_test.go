// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// statusLine is the state token status shows on the line of a source.
func statusLine(t *testing.T, out, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "  "+label+" "); ok {
			return strings.TrimSpace(rest)
		}
	}
	t.Fatalf("no line for %q in:\n%s", label, out)
	return ""
}

// A token saved where nothing comes before it gets no "comes first"
// note: the note would tell the user that the new token is not used.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestASaveNothingShadowsHasNoNote(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	named := filepath.Join(t.TempDir(), "named.token")
	for _, args := range [][]string{
		{"token", "set", "--store", "file"},                        // the default token file, nothing else set
		{"token", "set"},                                           // the keyring, which comes before the default file
		{"token", "set", "--store", "file", "--token-file", named}, // --token-file comes first of all
	} {
		code, out, errs := runCmd(t, append(args, "--allow-private-site"), e, testmoodle.Token)
		if code != 0 || !strings.Contains(out, "Saved the token") {
			t.Fatalf("%v: %d %s %s", args, code, out, errs)
		}
		if strings.Contains(out, "comes first") {
			t.Errorf("%v: a note says another source comes first:\n%s", args, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "moodlemcp", "token")); err != nil {
		t.Errorf("the default token file: %v", err)
	}
}

// token status shows each source on its own line: a configured token
// file on the line of where it was set, the others "not set"; the
// default token file "none" before a save and "holds a token" after;
// MOODLE_TOKEN "set" or "not set" (never its value).
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenStatusLinesPerSource(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	def := filepath.Join(dir, "moodlemcp", "token")
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir()}
	status := func(env map[string]string, args ...string) string {
		t.Helper()
		code, out, errs := runCmd(t, append([]string{"token", "status", "--allow-private-site"}, args...), env, "")
		if code != 0 {
			t.Fatalf("token status: %d %s %s", code, out, errs)
		}
		return out
	}
	out := status(e)
	if got := statusLine(t, out, srcDefaultFile); got != def+": none" {
		t.Errorf("default file before a save: %q", got)
	}
	if got := statusLine(t, out, srcEnv); got != "not set" {
		t.Errorf("MOODLE_TOKEN unset: %q", got)
	}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token); code != 0 {
		t.Fatalf("token set --store file: %s", errs)
	}
	if got := statusLine(t, status(e), srcDefaultFile); got != def+": holds a token" {
		t.Errorf("default file after a save: %q", got)
	}

	tf := tokenFile(t, t.TempDir(), 0o600)
	cfgPath := filepath.Join(dir, "moodlemcp", "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"tokenFile":"`+tf+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, from string
		env        map[string]string
		args       []string
	}{
		{"--token-file", srcFlagFile, e, []string{"--token-file", tf}},
		{"MOODLE_TOKEN_FILE", srcEnvFile, map[string]string{"MOODLE_URL": f.URL(), "PATH": e["PATH"], "MOODLE_TOKEN_FILE": tf}, nil},
		{"config file", srcConfigFile, e, nil},
	} {
		out := status(c.env, c.args...)
		if !strings.Contains(out, "In use:    "+c.from) {
			t.Errorf("%s: not in use:\n%s", c.name, out)
		}
		for _, label := range []string{srcFlagFile, srcEnvFile, srcConfigFile} {
			got, want := statusLine(t, out, label), "not set"
			switch {
			case label == c.from:
				want = tf + ": holds a token"
			case label == srcConfigFile:
				// The config file sets tokenFile in every case.
				want = "set, but " + c.from + " comes first"
			}
			if got != want {
				t.Errorf("%s: the %s line is %q, want %q", c.name, label, got, want)
			}
		}
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	e["MOODLE_TOKEN"] = testmoodle.Token
	if got := statusLine(t, status(e), srcEnv); got != "set" {
		t.Errorf("MOODLE_TOKEN set: %q", got)
	}
}
