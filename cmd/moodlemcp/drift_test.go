// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// TestCheckReportsAnUpdate: check remembers the site's version and
// functions between runs and says what an update took away.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckReportsAnUpdate(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.NewLine(t, testmoodle.Line45)
	check := func() string {
		t.Helper()
		code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}, "")
		if code != 0 {
			t.Fatalf("check: %d %s", code, errs)
		}
		return out
	}
	for range 2 {
		if out := check(); strings.Contains(out, "Update:") || strings.Contains(out, "Changed:") {
			t.Fatalf("an update before there was one:\n%s", out)
		}
	}
	record := filepath.Join(dir, "moodlemcp", "config.drift.json")
	st, err := os.Stat(record)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("the record's mode is %v", st.Mode())
	}
	f.Line.Release, f.Line.Version = testmoodle.Line53.Release, testmoodle.Line53.Version
	f.Functions = slices.DeleteFunc(slices.Clone(f.Functions), func(fn string) bool { return fn == moodle.FnBBB })
	out := check()
	if !strings.Contains(out, "before it: "+testmoodle.Line45.Release+"\n") || !strings.Contains(out, "the function "+moodle.FnBBB+" is gone") {
		t.Errorf("check after the update:\n%s", out)
	}
	if raw, err := os.ReadFile(record); err != nil || !bytes.Contains(raw, []byte(testmoodle.Line53.Release)) { //nolint:gosec // the test's own file
		t.Errorf("the record does not hold the new version (%v)", err)
	}
	if err := os.WriteFile(record, bytes.Repeat([]byte("x"), maxDriftFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := check(); strings.Contains(out, "Update:") {
		t.Errorf("a record that is too large was read:\n%s", out)
	}
}

// TestDriftRecordIsNoLink: a link at the record's path is neither read nor
// replaced.
func TestDriftRecordIsNoLink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &config{cfgPath: filepath.Join(dir, "config.json")}
	if err := os.Symlink(target, c.driftPath()); err != nil {
		t.Skip("no symbolic links here")
	}
	w := c.driftWatch()
	w.Site("https://moodle.example.org", "4.5", "4.5", nil)
	w.Flush()
	if raw, _ := os.ReadFile(target); string(raw) != "mine" { //nolint:gosec // the test's own file
		t.Errorf("the link's target holds %q", raw)
	}
	if st, err := os.Lstat(c.driftPath()); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
}

func TestPrintReleases(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"ref":"refs/tags/v4.5.17"}]`))
	}))
	defer srv.Close()
	for _, c := range []struct{ url, release, want string }{
		{srv.URL, "4.5.2", "Releases:  4.5.17 is the newest of 4.5, newer than the site's\n"},
		{srv.URL, "odd", "Releases:  the site's release cannot be compared\n"},
		{"http://127.0.0.1:1", "4.5.2", "Releases:  could not be read from GitHub\n"},
	} {
		var out bytes.Buffer
		printReleases(t.Context(), &out, srv.Client(), c.url, c.release)
		if out.String() != c.want {
			t.Errorf("%s on %s: %q, want %q", c.release, c.url, out.String(), c.want)
		}
	}
}
