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

// Without a user config directory (no HOME, no XDG_CONFIG_HOME) the help
// names the default token file in words, and storing in the default file
// asks for --token-file instead of writing somewhere else.
//
//nolint:paralleltest // t.Setenv
func TestNoUserConfigDir(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	if _, err := os.UserConfigDir(); err == nil {
		t.Skip("this system has a user config directory without HOME")
	}
	if code, out, _ := runCmd(t, []string{"help"}, nil, ""); code != 0 || !strings.Contains(out, "the default token file moodlemcp/token in the user config directory") {
		t.Errorf("help: %d\n%s", code, out)
	}
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": t.TempDir()}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "no user config directory for the default token file: pass --token-file") {
		t.Errorf("token set --store file: %d %s", code, errs)
	}
	// No keyring tool and no default file: the keyring's reason is given.
	if code, _, errs := runCmd(t, []string{"token", "set"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "secret-tool") {
		t.Errorf("token set: %d %s", code, errs)
	}
}

// A token file whose directory cannot be made (a file is in the way)
// fails with the fixed text and leaves nothing behind.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenFileDirectoryCannotBeMade(t *testing.T) {
	dir := isolate(t)
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(blocker, "sub", "token")
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": t.TempDir()}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", path}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "cannot write the token file") || strings.Contains(errs, testmoodle.Token) {
		t.Errorf("token file under a file: %d %s", code, errs)
	}
	if b, err := os.ReadFile(blocker); err != nil || string(b) != "x" { //nolint:gosec // the test's own file
		t.Errorf("the file in the way changed: %v %q", err, b)
	}
}
