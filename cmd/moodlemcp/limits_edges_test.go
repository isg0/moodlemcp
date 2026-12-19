// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// The documented limits hold on both sides: a token of 8 to 256
// characters, a token file and an input line of at most maxTokenFile
// bytes, ratePerMinute and --rate from 1, --max-output from 10000, and
// course ids from 1.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestLimitsHoldOnBothSides(t *testing.T) {
	dir := isolate(t)
	for n, ok := range map[int]bool{7: false, 8: true, 256: true, 257: false} {
		if _, err := checkToken(strings.Repeat("a", n)); (err == nil) != ok {
			t.Errorf("a token of %d characters: %v", n, err)
		}
	}
	for n, ok := range map[int]bool{maxTokenFile: true, maxTokenFile + 1: false} {
		line, err := readLine(t.Context(), bufio.NewReader(strings.NewReader(strings.Repeat("a", n)+"\r\n")))
		if ok && (err != nil || len(strings.TrimRight(line, "\r\n")) != n) {
			t.Errorf("a line of %d bytes: %d bytes, %v", n, len(line), err)
		}
		if !ok && !errors.Is(err, errLineTooLong) {
			t.Errorf("a line of %d bytes: %v", n, err)
		}
	}
	for n, ok := range map[int]bool{maxTokenFile: true, maxTokenFile + 1: false} {
		p := filepath.Join(dir, "t"+strconv.Itoa(n))
		body := testmoodle.Token + "\nsite https://moodle.example.org\n"
		if err := os.WriteFile(p, []byte(body+strings.Repeat(" ", n-len(body))), 0o600); err != nil {
			t.Fatal(err)
		}
		if tok, _, err := readTokenFile(p); (err == nil) != ok || (ok && tok != testmoodle.Token) {
			t.Errorf("a token file of %d bytes: %v", n, err)
		}
	}
	cfg := filepath.Join(dir, "c.json")
	if err := os.WriteFile(cfg, []byte(`{"site":"https://x.example.org","ratePerMinute":1,"courses":[1]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfig(t.Context(), []string{"--config", cfg}, envOf(nil), io.Discard); err != nil || c.RatePerMinute != 1 {
		t.Errorf("ratePerMinute 1 and course 1: %v", err)
	}
	for _, c := range []struct {
		flag string
		ok   bool
	}{{"--rate=1", true}, {"--rate=0", false}, {"--max-output=10000", true}, {"--max-output=9999", false}} {
		if _, err := loadConfig(t.Context(), []string{"--site", "https://x.example.org", c.flag}, envOf(nil), io.Discard); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.flag, err)
		}
	}
}

// moodlemcp with no arguments is serve: without a site it starts all the
// same, says that moodle_login takes the site, and ends with its input;
// check still needs a site.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestNoArgumentsIsServe(t *testing.T) {
	isolate(t)
	var out, errb bytes.Buffer
	code := run(t.Context(), nil, envOf(nil), strings.NewReader(""), &out, &errb)
	if code != 0 || !strings.Contains(errb.String(), "no Moodle site yet") {
		t.Errorf("no arguments: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := run(t.Context(), []string{"check"}, envOf(nil), strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "no Moodle site") {
		t.Errorf("check without a site: %d %q", code, errb.String())
	}
}

// The help screen names the default config file.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestHelpNamesTheConfigFile(t *testing.T) {
	dir := isolate(t)
	_, out, errs := runCmd(t, []string{"help"}, nil, "")
	if p := filepath.Join(dir, "moodlemcp", "config.json"); !strings.Contains(out+errs, p) {
		t.Errorf("help lacks %s:\n%s%s", p, out, errs)
	}
}

// check counts the site's functions: the three kinds add up to all.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckCountsAddUp(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	m := regexp.MustCompile(`Functions: (\d+) available: (\d+) readable by the generic call, (\d+) writable by the write tools, (\d+) denied`).FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("check: %d %s %s", code, out, errs)
	}
	n := make([]int, 4)
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	if n[1] < 1 || n[2] < 1 || n[1]+n[2]+n[3] != n[0] {
		t.Errorf("the counts do not add up: %s", m[0])
	}
}

// A session bus at $XDG_RUNTIME_DIR/bus (systemd's user bus) counts
// without DBUS_SESSION_BUS_ADDRESS. The socket path is kept short: a
// unix socket path has a length limit.
func TestTheRuntimeDirBusIsASessionBus(t *testing.T) {
	t.Parallel()
	rt, err := os.MkdirTemp("", "rt") //nolint:usetesting // t.TempDir is too long a path for a unix socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rt) })
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(rt, "bus"))
	if err != nil {
		t.Skipf("no unix socket here: %v", err)
	}
	defer func() { _ = l.Close() }()
	if !(&config{runtimeDir: rt}).sessionBus() {
		t.Error("$XDG_RUNTIME_DIR/bus is not taken as the session bus")
	}
}

// The keyring tool's output is kept up to one byte past its limit, never
// more, however it is written; a token of exactly the limit is read.
func TestKeyringOutputIsCapped(t *testing.T) {
	t.Parallel()
	var c capped
	for _, n := range []int{3000, 3000, 4000} {
		if got, err := c.Write(bytes.Repeat([]byte("x"), n)); got != n || err != nil {
			t.Errorf("Write(%d) = %d, %v", n, got, err)
		}
	}
	if len(c.Bytes()) != maxKeyringOut+1 {
		t.Errorf("kept %d bytes, want %d", len(c.Bytes()), maxKeyringOut+1)
	}
	dir := writeStandIn(t, "secret-tool", "head -c "+strconv.Itoa(maxKeyringOut)+" /dev/zero | tr '\\0' a\n")
	kr, err := findKeyring("linux", "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if tok, found, err := kr.get(t.Context(), "https://moodle.example.org"); err != nil || !found || len(tok) != maxKeyringOut {
		t.Errorf("an entry of exactly %d bytes: %d bytes, %v, %v", maxKeyringOut, len(tok), found, err)
	}
}
