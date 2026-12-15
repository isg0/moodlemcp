// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// writeStandIn writes a stand-in keyring tool of a few lines.
func writeStandIn(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in keyring tools are shell scripts")
	}
	dir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o700); err != nil { //nolint:gosec // a test's own stand-in
		t.Fatal(err)
	}
	return dir
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenFileStoreEdges(t *testing.T) {
	dir := isolate(t)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": t.TempDir()}
	// A directory where the token file should be.
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", dir}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "not a regular file") {
		t.Errorf("directory: %d %s", code, errs)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		ro := filepath.Join(dir, "ro")
		if err := os.MkdirAll(ro, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(ro, 0o700) }) //nolint:gosec // the test's own directory
		if code, _, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", filepath.Join(ro, "token")}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "cannot write the token file") {
			t.Errorf("read-only directory: %d %s", code, errs)
		}
	}
	// ~/ in --token-file is the home directory; the file replaces an old one.
	for range 2 {
		if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--token-file", "~/mine.token"}, e, testmoodle.Token); code != 0 || !strings.Contains(out, filepath.Join(dir, "mine.token")) {
			t.Fatalf("~/ token file: %d %s %s", code, out, errs)
		}
	}
	// A token file other users can read shows its problem in the status.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(filepath.Join(dir, "mine.token"), 0o644); err != nil { //nolint:gosec // the test makes the file too open on purpose
			t.Fatal(err)
		}
		code, out, _ := runCmd(t, []string{"token", "status", "--token-file", "~/mine.token"}, e, "")
		if code != 0 || !strings.Contains(out, "chmod 600") || !strings.Contains(out, "no keyring tool found") {
			t.Errorf("status of an open token file: %d %s", code, out)
		}
	}
	// delete --store file with MOODLE_TOKEN set: removed, and a note.
	env := map[string]string{"MOODLE_URL": e["MOODLE_URL"], "PATH": e["PATH"], "MOODLE_TOKEN": "envtoken-123456", "MOODLE_TOKEN_FILE": "~/mine.token"}
	code, out, _ := runCmd(t, []string{"token", "delete", "--store", "file"}, env, "")
	if code != 0 || !strings.Contains(out, "Removed the token") || !strings.Contains(out, "MOODLE_TOKEN is still set") {
		t.Errorf("delete with MOODLE_TOKEN: %d %s", code, out)
	}
	// A directory that is not empty cannot be removed as a token file.
	full := filepath.Join(dir, "full")
	if err := os.MkdirAll(filepath.Join(full, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runCmd(t, []string{"token", "delete", "--store", "file", "--token-file", full}, e, ""); code != 1 || !strings.Contains(errs, "cannot remove") {
		t.Errorf("delete a directory: %d %s", code, errs)
	}
	// --store all is for delete only.
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "all"}, e, testmoodle.Token); code != 2 || !strings.Contains(errs, "keyring or file") {
		t.Errorf("set --store all: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"token", "delete", "--store", "cloud"}, e, ""); code != 2 || !strings.Contains(errs, "keyring, file or all") {
		t.Errorf("delete --store cloud: %d %s", code, errs)
	}
	for _, args := range [][]string{{"login", "--nope"}, {"token", "set", "--nope"}, {"token", "--store", "file"}} {
		if code, _, _ := runCmd(t, args, e, ""); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
	if code, _, errs := runCmd(t, []string{"login", "--site", "ftp://x"}, e, ""); code != 2 || !strings.Contains(errs, "base URL") {
		t.Errorf("login with a bad site: %d %s", code, errs)
	}
}

// A keyring tool that fails or prints too much is a fixed error.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestKeyringToolFailures(t *testing.T) {
	isolate(t)
	// lookup finds a token, clear fails.
	stuck := writeStandIn(t, "secret-tool", `case $1 in lookup) printf 'abcdefgh12345' ;; clear) exit 1 ;; *) exit 0 ;; esac
`)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": stuck}
	if code, _, errs := runCmd(t, []string{"token", "delete", "--store", "keyring"}, e, ""); code != 1 || !strings.Contains(errs, "keyring tool failed") {
		t.Errorf("clear fails: %d %s", code, errs)
	}
	// store succeeds but the read back differs: not saved.
	liar := writeStandIn(t, "secret-tool", `cat > /dev/null; case $1 in lookup) printf 'another-token-123' ;; esac
`)
	e["PATH"] = liar
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "did not give the stored token back") {
		t.Errorf("read back differs: %d %s", code, errs)
	}
	// An answer above the cap.
	loud := writeStandIn(t, "secret-tool", `head -c 10000 /dev/zero | tr '\0' 'a'
`)
	e["PATH"] = loud
	if code, out, _ := runCmd(t, []string{"token", "status"}, e, ""); code != 0 || !strings.Contains(out, "keyring tool failed") {
		t.Errorf("a long answer: %d %s", code, out)
	}
	// A keyring token of the wrong shape.
	odd := writeStandIn(t, "secret-tool", `printf 'two words'
`)
	e["PATH"] = odd
	if code, _, errs := runCmd(t, []string{"check"}, e, ""); code != 2 || !strings.Contains(errs, "the keyring: the Moodle token looks wrong") {
		t.Errorf("odd keyring token: %d %s", code, errs)
	}
}

// Ctrl+C during a prompt ends the command with 130.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLoginPromptCanBeCanceled(t *testing.T) {
	isolate(t)
	inR, inW := io.Pipe()
	defer func() { _ = inW.Close() }()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan int, 1)
	var out bytes.Buffer
	errb := &logBuffer{ready: make(chan struct{})}
	go func() {
		done <- run(ctx, []string{"login", "--store", "file"}, envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"}), inR, &out, errb)
	}()
	// Cancel while the prompt waits, not before it was shown.
	if !errb.waitFor("Moodle user name for") {
		t.Fatalf("no prompt: %s", errb.String())
	}
	cancel()
	select {
	case code := <-done:
		if code != 130 || !strings.Contains(errb.String(), "canceled") {
			t.Errorf("canceled login: %d %s", code, errb.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the prompt did not end")
	}
}

// A character device that is no terminal (/dev/null) reads as empty input.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetFromADevice(t *testing.T) {
	isolate(t)
	if runtime.GOOS == "windows" {
		t.Skip("no /dev/null")
	}
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = devnull.Close() }()
	var out, errb bytes.Buffer
	code := run(t.Context(), []string{"token", "set", "--store", "file"}, envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"}), devnull, &out, &errb)
	if code != 1 || !strings.Contains(errb.String(), "looks wrong") {
		t.Errorf("token from /dev/null: %d %s", code, errb.String())
	}
}

// A keyring tool that cannot start, one that keeps an entry it was told
// to clear, a broken config file and an empty tool list from the
// environment.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestKeyringAndSettingsBreakdowns(t *testing.T) {
	dir := isolate(t)
	nostart := writeStandIn(t, "secret-tool", "")
	if err := writeExecutable(filepath.Join(nostart, "secret-tool"), []byte("#!/nonexistent/interpreter\n"), 0o700); err != nil { //nolint:gosec // a test's own stand-in
		t.Fatal(err)
	}
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": nostart}
	if code, out, _ := runCmd(t, []string{"token", "status"}, e, ""); code != 0 || !strings.Contains(out, "keyring tool failed") {
		t.Errorf("a tool that cannot start: %d %s", code, out)
	}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, e, testmoodle.Token); code != 1 || !strings.Contains(errs, "keyring tool failed") {
		t.Errorf("set with a tool that cannot start: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"token", "delete", "--store", "keyring"}, e, ""); code != 1 || !strings.Contains(errs, "keyring tool failed") {
		t.Errorf("delete with a tool that cannot start: %d %s", code, errs)
	}
	sticky := writeStandIn(t, "secret-tool", `case $1 in lookup) printf 'abcdefgh12345' ;; esac
`)
	e["PATH"] = sticky
	if code, _, errs := runCmd(t, []string{"token", "delete", "--store", "keyring"}, e, ""); code != 1 || !strings.Contains(errs, "keyring tool failed") {
		t.Errorf("an entry that stays: %d %s", code, errs)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"site":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := runCmd(t, []string{"token", "status", "--config", bad}, e, ""); code != 2 || !strings.Contains(errs, "not valid JSON") {
		t.Errorf("a broken config: %d %s", code, errs)
	}
	e["MOODLEMCP_DENY_TOOLS"] = " , "
	if code, _, errs := runCmd(t, []string{"check"}, e, ""); code != 2 || !strings.Contains(errs, "MOODLEMCP_DENY_TOOLS is empty") {
		t.Errorf("an empty MOODLEMCP_DENY_TOOLS: %d %s", code, errs)
	}
}
