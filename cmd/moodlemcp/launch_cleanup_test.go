// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// What the launcher leaves behind: its per-run download directory is
// removed when the run is done with it, a failed removal never stops a
// start, and starts at once never trip over each other's build.

// standIns is a directory of stand-in commands, put first on PATH.
func standIns(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := writeExecutable(filepath.Join(dir, name), []byte(body), 0o755); err != nil { //nolint:gosec // executable stand-in
			t.Fatal(err)
		}
	}
	return dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

// recorder is a stand-in command that appends its arguments to the file in
// $STANDIN_LOG and fails, so the tests see what the launcher asked for
// without anything being deleted (some agent sandboxes forbid it anyway).
const recorder = "#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$STANDIN_LOG\"\nexit 1\n"

func TestLauncherRemovesItsDownloadDirectory(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	path := standIns(t, map[string]string{"rm": recorder})

	// A good download, a refused one (wrong digest) and a failed one (no
	// such release): each run asks to remove its own directory, and a
	// removal that fails does not stop the good start.
	for _, v := range []string{"1.2.3", "1.2.4", "9.9.9"} {
		if v == "1.2.4" {
			r2 := newRelease(t, v, "")
			r2.set("SHA256SUMS", sumsFor(name, "another binary"))
			r2.set(name, fakeBinary)
			rel = r2
		}
		tmp, log := t.TempDir(), filepath.Join(t.TempDir(), "rm")
		env := rel.env(root, t.TempDir(), "MOODLEMCP_VERSION="+v, "TMPDIR="+tmp, "PATH="+path, "STANDIN_LOG="+log)
		out, errs, err := launch(t, root, env, "x")
		if v == "1.2.3" && (err != nil || out != "prebuilt x\n") {
			t.Errorf("a failed cleanup stopped the start: %v %q %s", err, out, errs)
		}
		runs, _ := filepath.Glob(filepath.Join(tmp, "*"))
		raw, _ := os.ReadFile(log) //nolint:gosec // test: the test's own temp file
		if len(runs) != 1 || strings.Count(string(raw), runs[0]) != 1 {
			t.Errorf("version %s: download directories %v, removals asked for:\n%s\nstderr:\n%s", v, runs, raw, errs)
		}
	}
}

// Two starts that build from source at once each build under a name of
// their own and both run the binary.
func TestLauncherConcurrentBuilds(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := fakeRoot(t)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A stand-in go that takes a while, records its -o path and writes a
	// stand-in binary there.
	log := filepath.Join(t.TempDir(), "outputs")
	fakeGo := "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
		"printf '%s\\n' \"$out\" >>\"$STANDIN_LOG\"\nsleep 0.3\n" +
		"printf '#!/bin/sh\\necho built \"$@\"\\n' >\"$out\"\nchmod 755 \"$out\"\n"
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_VERSION=source",
		"PATH="+standIns(t, map[string]string{"go": fakeGo}), "STANDIN_LOG="+log)

	const n = 4
	var wg sync.WaitGroup
	results := make([]string, n)
	for i := range n {
		wg.Go(func() {
			out, errs, err := launch(t, root, env, "z")
			if err != nil {
				out += " " + err.Error() + " " + errs
			}
			results[i] = out
		})
	}
	wg.Wait()
	for i, r := range results {
		if r != "built z\n" {
			t.Errorf("start %d: %q", i, r)
		}
	}
	raw, err := os.ReadFile(log) //nolint:gosec // test: the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, o := range strings.Fields(string(raw)) {
		if seen[o] {
			t.Errorf("two builds wrote %s", o)
		}
		seen[o] = true
	}
}
