// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The launcher is the plugin's MCP command (scripts/launch.sh).

func launcherOS(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the POSIX launcher")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// cleanEnv is the environment without the launcher's own settings.
func cleanEnv(extra ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "MOODLEMCP_") || strings.HasPrefix(kv, "CLAUDE_PLUGIN_") || strings.HasPrefix(kv, "GITLAB_TOKEN=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

func launch(t *testing.T, root string, env []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{filepath.Join(root, "scripts", "launch.sh")}, args...)...) //nolint:gosec // test: runs the launcher under test
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// copySource copies what a plugin install holds: the Go source and the
// launcher, without dist/ or .git.
func copySource(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			if rel == ".git" || rel == "dist" || rel == "devtools" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") && rel != "go.mod" && rel != "go.sum" && rel != filepath.Join("scripts", "launch.sh") {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // test fixture copy
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o755) //nolint:gosec // the launcher must stay executable
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLauncherBuildsFromSource(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	launcherOS(t)
	root := filepath.Join(t.TempDir(), "plugin")
	copySource(t, repoRoot(t), root)
	data := t.TempDir()
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data)
	out, errs, err := launch(t, root, env, "version")
	if err != nil || !strings.HasPrefix(out, "moodlemcp src-") {
		t.Fatalf("first run: %v\nstdout %q\nstderr %s", err, out, errs)
	}
	if !strings.Contains(errs, "building moodlemcp from source") {
		t.Errorf("no build message: %s", errs)
	}
	bins, _ := filepath.Glob(filepath.Join(data, "bin", "src-*", "moodlemcp-*"))
	if len(bins) != 1 {
		t.Fatalf("cached binaries: %v", bins)
	}
	out, errs, err = launch(t, root, env, "version")
	if err != nil || !strings.HasPrefix(out, "moodlemcp src-") || strings.Contains(errs, "building") {
		t.Errorf("second run did not use the cache: %v %q %s", err, out, errs)
	}
}

// fakeBinary is a tiny shell script standing in for a prebuilt binary.
const fakeBinary = "#!/bin/sh\necho prebuilt \"$@\"\n"

func sumsFor(name, body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:]) + "  " + name + "\n"
}

func fakeRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	script, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.sh"))
	if err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(root, "scripts"), 0o750)
	if err := os.WriteFile(filepath.Join(root, "scripts", "launch.sh"), script, 0o755); err != nil { //nolint:gosec // executable script
		t.Fatal(err)
	}
	return root
}

func TestLauncherPrebuiltIsChecked(t *testing.T) {
	plat := launcherOS(t)
	root := fakeRoot(t)
	name := "moodlemcp-" + plat
	_ = os.MkdirAll(filepath.Join(root, "dist"), 0o750)
	if err := os.WriteFile(filepath.Join(root, "dist", name), []byte(fakeBinary), 0o755); err != nil { //nolint:gosec // executable
		t.Fatal(err)
	}
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir())
	if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, "refusing") {
		t.Errorf("unchecked prebuilt ran: %v %s", err, errs)
	}
	_ = os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(name, "something else")), 0o644) //nolint:gosec // test file
	if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a wrong digest ran: %v %s", err, errs)
	}
	_ = os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte("0000  other\n"+sumsFor(name, fakeBinary)), 0o644) //nolint:gosec // test file
	if out, errs, err := launch(t, root, env, "serve"); err != nil || out != "prebuilt serve\n" {
		t.Errorf("checked prebuilt: %v %q %s", err, out, errs)
	}
	// MOODLEMCP_BIN wins.
	env = append(env, "MOODLEMCP_BIN="+filepath.Join(root, "dist", name))
	if out, _, err := launch(t, root, env, "v"); err != nil || out != "prebuilt v\n" {
		t.Errorf("MOODLEMCP_BIN: %v %q", err, out)
	}
}

func TestLauncherDownload(t *testing.T) {
	plat := launcherOS(t)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	name := "moodlemcp-" + plat
	const gitlabToken = "glpat-test-0123456789"
	body := fakeBinary
	sums := sumsFor(name, fakeBinary)
	var paths []string
	public := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		if tok := r.Header.Get("PRIVATE-TOKEN"); tok != gitlabToken && !(public && tok == "") {
			http.Error(w, "401", http.StatusUnauthorized)
			return
		}
		base := "/api/v4/projects/isg0%2Fmoodlemcp/packages/generic/moodlemcp/1.2.3/"
		switch r.URL.EscapedPath() {
		case base + "SHA256SUMS":
			_, _ = w.Write([]byte(sums))
		case base + name:
			_, _ = w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	_ = os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600)

	root := fakeRoot(t) // no source: a failed download cannot fall back to a build
	data := t.TempDir()
	base := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data, "MOODLEMCP_GITLAB_URL="+srv.URL,
		"CURL_CA_BUNDLE="+ca, "MOODLEMCP_VERSION=1.2.3")

	// A private project refuses a download without a token.
	if _, errs, err := launch(t, root, base, "x"); err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("without a token: %v %s", err, errs)
	}
	body = "#!/bin/sh\necho tampered\n"
	_, errs, err := launch(t, root, append(base, "MOODLEMCP_GITLAB_TOKEN="+gitlabToken), "x")
	if err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a tampered download: %v %s", err, errs)
	}
	if strings.Contains(errs, gitlabToken) {
		t.Error("the launcher printed the GitLab token")
	}
	body = fakeBinary
	out, errs, err := launch(t, root, append(base, "GITLAB_TOKEN="+gitlabToken), "serve")
	if err != nil || out != "prebuilt serve\n" {
		t.Fatalf("download: %v %q %s (paths %v)", err, out, errs, paths)
	}
	// Now cached: no token needed.
	n := len(paths)
	if out, _, err := launch(t, root, base, "again"); err != nil || out != "prebuilt again\n" || len(paths) != n {
		t.Errorf("cached release: %v %q", err, out)
	}
	// A public project's registry needs no token.
	public = true
	pub := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_GITLAB_URL="+srv.URL,
		"CURL_CA_BUNDLE="+ca, "MOODLEMCP_VERSION=1.2.3")
	if out, errs, err := launch(t, root, pub, "public"); err != nil || out != "prebuilt public\n" {
		t.Errorf("public download without a token: %v %q %s", err, out, errs)
	}
}
