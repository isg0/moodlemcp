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

// token status tells a source that is set but comes after another one
// from a source that is not set, and token delete reminds of MOODLE_TOKEN
// even when --token-file hides it.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenStatusShowsShadowedSources(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	tf := tokenFile(t, t.TempDir(), 0o600)
	other := tokenFile(t, t.TempDir(), 0o600)
	cfgPath := filepath.Join(dir, "moodlemcp", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"tokenFile": "`+other+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": t.TempDir(), "MOODLE_TOKEN_FILE": tf, "MOODLE_TOKEN": "envtoken-123456"}
	code, out, errs := runCmd(t, []string{"token", "status", "--allow-private-site", "--token-file", tf}, e, "")
	if code != 0 {
		t.Fatalf("token status: %d %s %s", code, out, errs)
	}
	for label, want := range map[string]string{
		srcEnv:        "set, but --token-file comes first",
		srcEnvFile:    "set, but --token-file comes first",
		srcConfigFile: "set, but --token-file comes first",
	} {
		if got := statusLine(t, out, label); got != want {
			t.Errorf("%s: %q, want %q", label, got, want)
		}
	}
	code, out, _ = runCmd(t, []string{"token", "status", "--allow-private-site"}, e, "")
	if got := statusLine(t, out, srcEnvFile); code != 0 || got != "set, but MOODLE_TOKEN comes first" {
		t.Errorf("MOODLE_TOKEN_FILE under MOODLE_TOKEN: %q", got)
	}
	if got := statusLine(t, out, srcConfigFile); got != "set, but MOODLE_TOKEN_FILE comes first" {
		t.Errorf("tokenFile under MOODLE_TOKEN_FILE: %q", got)
	}
	code, out, _ = runCmd(t, []string{"token", "delete", "--store", "file", "--allow-private-site", "--token-file", filepath.Join(t.TempDir(), "gone")}, e, "")
	if code != 0 || !strings.Contains(out, "MOODLE_TOKEN is still set") {
		t.Errorf("delete with --token-file and MOODLE_TOKEN: %d %s", code, out)
	}
}
