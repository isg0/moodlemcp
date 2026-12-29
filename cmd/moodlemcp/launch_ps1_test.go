// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// scripts/launch.ps1, the launcher for MCP clients that start PowerShell,
// runs here under PowerShell 7 (pwsh) with the same cases as launch.sh.
// The stand-in binaries are sh scripts under the launcher's Windows file
// name, so these tests cover the launcher's logic, not Windows itself
// (Windows paths, the execution policy, Windows PowerShell 5.1).

// pwshCases lets one launch.ps1 test run at a time: pwsh is large, and
// under the full race run on a small machine it has died by a signal when
// several started at once. A test may still run pwsh several times at
// once itself (TestLaunchPS1ConcurrentBuilds).
var pwshCases = struct {
	sync.Mutex // one test at a time
	mu         sync.Mutex
	held       map[*testing.T]bool
}{held: map[*testing.T]bool{}}

// holdPwsh makes t the one test that runs pwsh, until it ends.
func holdPwsh(t *testing.T) {
	t.Helper()
	pwshCases.mu.Lock()
	if pwshCases.held[t] {
		pwshCases.mu.Unlock()
		return
	}
	pwshCases.held[t] = true
	pwshCases.mu.Unlock()
	pwshCases.Lock()
	t.Cleanup(func() {
		pwshCases.mu.Lock()
		delete(pwshCases.held, t)
		pwshCases.mu.Unlock()
		pwshCases.Unlock()
	})
}

// pwshPath returns pwsh, or skips the test when it is not installed.
func pwshPath(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in binaries are sh scripts")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh for the stand-in binaries")
	}
	p, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh (PowerShell 7) is not installed: launch.ps1 is not run here (CONTRIBUTING.md, Development setup)")
	}
	holdPwsh(t)
	return p
}

// psName is the binary name launch.ps1 looks for on this machine.
func psName() string {
	if runtime.GOARCH == "arm64" {
		return "moodlemcp-windows-arm64.exe"
	}
	return "moodlemcp-windows-amd64.exe"
}

// psRoot is a plugin root holding launch.ps1 byte for byte (its BOM too).
func psRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "launch.ps1"), b, 0o600); err != nil { //nolint:gosec // test: a copy in the test's own temp dir
		t.Fatal(err)
	}
	return root
}

func psCommand(t *testing.T, root string, env []string, args ...string) *exec.Cmd {
	t.Helper()
	pwsh := pwshPath(t)
	argv := append([]string{"-NoProfile", "-NonInteractive", "-File", filepath.Join(root, "scripts", "launch.ps1")}, args...)
	cmd := exec.CommandContext(t.Context(), pwsh, argv...) //nolint:gosec // test: runs the launcher under test
	cmd.Env = ownTemp(t, env)
	return cmd
}

// crashText is what pwsh prints when it crashes itself (it exits with 0
// then), as it does on a machine short of memory; no script prints it.
const crashText = "An error has occurred that was not properly handled."

// launchPS runs launch.ps1. pwsh that dies by a signal or crashes
// (crashText) has not refused anything: the run is tried once more. A
// second death fails the test with the signal, and a second crash is
// returned for the test to fail on.
func launchPS(t *testing.T, root string, env []string, args ...string) (string, string, error) {
	t.Helper()
	for try := 1; ; try++ {
		cmd := psCommand(t, root, env, args...)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				if try < 2 {
					t.Logf("pwsh died by %v; running it once more", ws.Signal())
					continue
				}
				// Errorf, not Fatalf: launchPS also runs in a test's own
				// goroutines.
				t.Errorf("pwsh died by %v twice: a crash, not a refusal (stderr %s)", ws.Signal(), errb.String())
			}
		}
		if try < 2 && strings.Contains(out.String()+errb.String(), crashText) {
			t.Log("pwsh crashed; running it once more")
			continue
		}
		return out.String(), errb.String(), err
	}
}

// psEnv is a launch.ps1 environment that downloads from this GitHub;
// .NET on Linux trusts the certificates in SSL_CERT_FILE.
func (r *release) psEnv(root, data string, extra ...string) []string {
	return cleanEnv(append(append([]string{"CLAUDE_PLUGIN_ROOT=" + root, "CLAUDE_PLUGIN_DATA=" + data,
		"SSL_CERT_FILE=" + r.ca}, githubAt(r.srv.URL)...), extra...)...)
}

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// launch.ps1 is UTF-8 with a BOM, so Windows PowerShell 5.1 does not read
// the author's name in its header as ANSI.
func TestLaunchPS1HasABOM(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("\xEF\xBB\xBF# Copyright 2026 Alexander Butenschön\n")) {
		t.Errorf("launch.ps1 does not start with a UTF-8 BOM and the copyright line: %q", b[:min(len(b), 48)])
	}
}

func TestLaunchPS1PrebuiltIsChecked(t *testing.T) {
	t.Parallel()
	root := psRoot(t)
	name := psName()
	dist := filepath.Join(root, "dist", name)
	prebuilt := distBinary("1.2.3")
	writeExec(t, dist, prebuilt)
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_VERSION=1.2.3")
	if _, errs, err := launchPS(t, root, env, "x"); err == nil || !strings.Contains(errs, "refusing") {
		t.Errorf("unchecked prebuilt ran: %v %s", err, errs)
	}
	sums := filepath.Join(root, "dist", "SHA256SUMS")
	_ = os.WriteFile(sums, []byte(sumsFor(name, "something else")), 0o600)
	if _, errs, err := launchPS(t, root, env, "x"); err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a wrong digest ran: %v %s", err, errs)
	}
	// sha256sum's binary mode marks the name with a star.
	_ = os.WriteFile(sums, []byte("0000  other\n"+strings.Replace(sumsFor(name, prebuilt), "  ", " *", 1)), 0o600)
	if out, errs, err := launchPS(t, root, env, "serve"); err != nil || out != "prebuilt serve\n" {
		t.Errorf("checked prebuilt: %v %q %s", err, out, errs)
	}
	// MOODLEMCP_BIN wins, and its exit code is the launcher's.
	other := filepath.Join(t.TempDir(), "bin")
	writeExec(t, other, "#!/bin/sh\necho own \"$@\"\nexit 3\n")
	out, _, err := launchPS(t, root, append(env, "MOODLEMCP_BIN="+other), "v")
	var exit *exec.ExitError
	if out != "own v\n" || !asExit(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("MOODLEMCP_BIN: %v %q", err, out)
	}
}

func asExit(err error, exit **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError) //nolint:errorlint // test: os/exec returns it unwrapped
	*exit = e
	return ok
}

func TestLaunchPS1RunsDistOnlyForTheWantedVersion(t *testing.T) {
	t.Parallel()
	name := psName()
	cases := []struct {
		name, have, plugin, env string
		runs                    bool
	}{
		{"plugin version", "1.2.3", "1.2.3", "", true},
		{"tag build", "v1.2.3", "1.2.3", "", true},
		{"MOODLEMCP_VERSION", "2.0.0", "1.2.3", "MOODLEMCP_VERSION=2.0.0", true},
		{"stale build", "test", "1.2.3", "", false},
		{"older release", "1.2.2", "1.2.3", "", false},
		{"a longer version", "1.2.3-rc1", "1.2.3", "", false},
		{"another MOODLEMCP_VERSION", "1.2.3", "1.2.3", "MOODLEMCP_VERSION=1.2.4", false},
		{"source", "1.2.3", "1.2.3", "MOODLEMCP_VERSION=source", false},
		{"no version named", "1.2.3", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := psRoot(t)
			body := distBinary(c.have)
			writeExec(t, filepath.Join(root, "dist", name), body)
			if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(name, body)), 0o600); err != nil {
				t.Fatal(err)
			}
			if c.plugin != "" {
				manifest := "{\n  \"name\": \"moodlemcp\",\n  \"version\": \"" + c.plugin + "\"\n}\n"
				writeExec(t, filepath.Join(root, ".claude-plugin", "plugin.json"), manifest)
			}
			env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir())
			if c.env != "" {
				env = append(env, c.env)
			}
			out, errs, err := launchPS(t, root, env, "serve")
			if c.runs {
				if err != nil || out != "prebuilt serve\n" || errs != "" {
					t.Errorf("dist did not run: %v %q %s", err, out, errs)
				}
				return
			}
			if strings.Contains(out, "prebuilt") {
				t.Errorf("dist of version %q ran: %q", c.have, out)
			}
			if n := strings.Count(errs, `dist\`+name); n != 1 || !strings.Contains(errs, "not using it") {
				t.Errorf(`want one note about dist\%s, got %d:`+"\n%s", name, n, errs)
			}
			if strings.Contains(errs, "refusing") {
				t.Errorf("a version mismatch is not a refusal:\n%s", errs)
			}
		})
	}
}

func TestLaunchPS1RefusesABadVersion(t *testing.T) {
	t.Parallel()
	rel := newRelease(t, "1.0.0", "")
	root := psRoot(t)
	for _, v := range []string{"../../etc", "1.2/3", `1.2\3`, "v1.2.3", "1.2.3;id", "1.2.3 x", "-1", "1..2/x", "1.2.3\nx"} {
		_, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION="+v), "x")
		if err == nil || !strings.Contains(errs, "must be a release") {
			t.Errorf("version %q: %v %s", v, err, errs)
		}
	}
	if rel.requests() != 0 {
		t.Errorf("a bad version was requested: %d requests", rel.requests())
	}
}

// releaseFiles lists the release cache directory of version: after every
// run only the checked binary and its digest are left, never a download
// directory.
func releaseFiles(t *testing.T, data, version string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(data, "bin", "release-"+version))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestLaunchPS1Download(t *testing.T) {
	t.Parallel()
	name := psName()
	const ghToken = "ghp_test0123456789"
	rel := newRelease(t, "1.2.3", ghToken) // a private fork
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)

	root := psRoot(t) // no source: a failed download cannot fall back to a build
	data := t.TempDir()
	base := rel.psEnv(root, data, "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO="+forkRepo)

	// A private fork refuses a download without a token; the generic
	// GITHUB_TOKEN is never sent.
	if _, errs, err := launchPS(t, root, append(base, "GITHUB_TOKEN="+ghToken), "x"); err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("without a token: %v %s", err, errs)
	}
	_, auths := rel.seen()
	if len(auths) == 0 {
		t.Fatal("no request reached the release server")
	}
	for _, a := range auths {
		if a != "" {
			t.Errorf("GITHUB_TOKEN was sent")
		}
	}
	if got := releaseFiles(t, data, "1.2.3"); len(got) != 0 {
		t.Errorf("a failed download left %v", got)
	}
	rel.set(name, "#!/bin/sh\necho tampered\n")
	_, errs, err := launchPS(t, root, append(base, "MOODLEMCP_GITHUB_TOKEN="+ghToken), "x")
	if err == nil || !strings.Contains(errs, "does not match") {
		t.Errorf("a tampered download: %v %s", err, errs)
	}
	if strings.Contains(errs, ghToken) {
		t.Error("the launcher printed the GitHub token")
	}
	if got := releaseFiles(t, data, "1.2.3"); len(got) != 0 {
		t.Errorf("a refused download left %v", got)
	}
	rel.set(name, fakeBinary)
	out, errs, err := launchPS(t, root, append(base, "MOODLEMCP_GITHUB_TOKEN="+ghToken), "serve")
	if err != nil || out != "prebuilt serve\n" {
		t.Fatalf("download: %v %q %s", err, out, errs)
	}
	if !strings.Contains(errs, "no signing key") {
		t.Errorf("no word about the missing signature: %s", errs)
	}
	if got := strings.Join(releaseFiles(t, data, "1.2.3"), " "); got != name+" "+name+".sha256" {
		t.Errorf("release directory after a download: %s", got)
	}
	// The token went only to the fork's API; the redirected downloads
	// reached the second host without it.
	rel.checkTokenPlaces(t, ghToken)
	if paths, _ := rel.seen(); !slices.Contains(paths, "/cdn/"+name) {
		t.Errorf("the asset redirect was not followed: %v", paths)
	}
	// Now cached: no token needed, no request made.
	n := rel.requests()
	if out, _, err := launchPS(t, root, base, "again"); err != nil || out != "prebuilt again\n" || rel.requests() != n {
		t.Errorf("cached release: %v %q", err, out)
	}
	// The public repository needs no token; its downloads redirect to
	// another host.
	pub := newRelease(t, "1.2.3", "")
	pub.set("SHA256SUMS", sumsFor(name, fakeBinary))
	pub.set(name, fakeBinary)
	if out, errs, err := launchPS(t, root, pub.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "public"); err != nil || out != "prebuilt public\n" {
		t.Errorf("public download without a token: %v %q %s", err, out, errs)
	}
	paths, _ := pub.seen()
	if want := "/isg0/moodlemcp/releases/download/v1.2.3/" + name; !slices.Contains(paths, want) || !slices.Contains(paths, "/cdn/"+name) {
		t.Errorf("public download paths %v, want %s and its redirect", paths, want)
	}
}

// Without MOODLEMCP_VERSION launch.ps1 fetches the plugin's own release.
func TestLaunchPS1DefaultsToThePluginVersion(t *testing.T) {
	t.Parallel()
	name := psName()
	rel := newRelease(t, "4.5.6", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := psRoot(t)
	plugin := "{\n  \"name\": \"moodlemcp\",\n  \"version\": \"4.5.6\",\n  \"userConfig\": {}\n}\n"
	writeExec(t, filepath.Join(root, ".claude-plugin", "plugin.json"), plugin)
	out, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir()), "serve")
	paths, _ := rel.seen()
	if err != nil || out != "prebuilt serve\n" || !strings.Contains(strings.Join(paths, " "), "/releases/download/v4.5.6/") {
		t.Fatalf("plugin version: %v %q %s %v", err, out, errs, paths)
	}
	// MOODLEMCP_VERSION=source skips the download (here: no source).
	n := rel.requests()
	if _, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=source"), "x"); err == nil || rel.requests() != n || !strings.Contains(errs, "no source") {
		t.Errorf("source: %v %s", err, errs)
	}
	// A failed download says how to go on.
	rel.set("SHA256SUMS", "")
	rel.set(name, "")
	_, errs, _ = launchPS(t, root, rel.psEnv(root, t.TempDir()), "x")
	if !strings.Contains(errs, "Go 1.27.4") || !strings.Contains(errs, "MOODLEMCP_VERSION") {
		t.Errorf("fallback message: %s", errs)
	}
}

// A token never crosses a redirect: the request a redirect points to goes
// without it. A public download follows its redirect to another host.
// Bad GitHub settings are refused before any request.
func TestLaunchPS1Redirects(t *testing.T) {
	t.Parallel()
	name := psName()
	const tok = "ghp_redirect0123456789"
	rel := newRelease(t, "1.2.3", tok)
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	rel.setRedirect()
	root := psRoot(t)
	_, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO="+forkRepo,
		"MOODLEMCP_GITHUB_TOKEN="+tok), "x")
	if err == nil || !strings.Contains(errs, "could not download") {
		t.Errorf("redirect with a token: %v %s", err, errs)
	}
	paths, auths := rel.seen()
	for i, p := range paths {
		if strings.HasPrefix(p, "/repos/moved/") && auths[i] != "" {
			t.Error("the token followed a redirect")
		}
	}
	rel.checkTokenPlaces(t, tok)
	pub := newRelease(t, "1.2.3", "")
	pub.set("SHA256SUMS", sumsFor(name, fakeBinary))
	pub.set(name, fakeBinary)
	if out, errs, err := launchPS(t, root, pub.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "p"); err != nil || out != "prebuilt p\n" {
		t.Errorf("public redirect: %v %q %s", err, out, errs)
	}
	plain := "http" + strings.TrimPrefix(pub.srv.URL, "https")
	n := pub.requests()
	for _, tc := range []struct{ kv, want string }{
		{"MOODLEMCP_GITHUB_URL=" + plain, "MOODLEMCP_GITHUB_URL must start with https://"},
		{"MOODLEMCP_GITHUB_API_URL=" + plain, "MOODLEMCP_GITHUB_API_URL must start with https://"},
		{"MOODLEMCP_GITHUB_REPO=a/..", "MOODLEMCP_GITHUB_REPO must be owner/name"},
		{"MOODLEMCP_GITHUB_REPO=../../x", "MOODLEMCP_GITHUB_REPO must be owner/name"},
	} {
		if _, errs, err := launchPS(t, root, append(pub.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), tc.kv), "x"); err == nil ||
			!strings.Contains(errs, tc.want) || pub.requests() != n {
			t.Errorf("%s: %v %s", tc.kv, err, errs)
		}
	}
}

// MOODLEMCP_GITHUB_TOKEN goes only to the API of a fork named in
// MOODLEMCP_GITHUB_REPO, never with the project's own repository.
func TestLaunchPS1KeepsTheTokenFromTheDefaultRepository(t *testing.T) {
	t.Parallel()
	name := psName()
	const tok = "ghp_default0123456789"
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := psRoot(t)
	env := rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO=", "MOODLEMCP_GITHUB_TOKEN="+tok)
	out, errs, err := launchPS(t, root, env, "p")
	if err != nil || out != "prebuilt p\n" {
		t.Fatalf("download from the default repository: %v %q %s", err, out, errs)
	}
	if !strings.Contains(errs, "MOODLEMCP_GITHUB_TOKEN is only sent for a fork in MOODLEMCP_GITHUB_REPO") {
		t.Errorf("no notice: %s", errs)
	}
	_, auths := rel.seen()
	if len(auths) == 0 {
		t.Fatal("no request reached the release server")
	}
	for _, h := range auths {
		if h != "" {
			t.Fatalf("the default repository got an Authorization header")
		}
	}
}

// A cached release is checked again before every start; a changed binary
// is downloaded again.
func TestLaunchPS1RechecksTheCache(t *testing.T) {
	t.Parallel()
	name := psName()
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := psRoot(t)
	data := t.TempDir()
	env := rel.psEnv(root, data, "MOODLEMCP_VERSION=1.2.3")
	// A cache directory from an older launcher: a binary without a digest.
	bin := filepath.Join(data, "bin", "release-1.2.3", name)
	writeExec(t, bin, "#!/bin/sh\necho stale\n")
	if out, errs, err := launchPS(t, root, env, "a"); err != nil || out != "prebuilt a\n" {
		t.Fatalf("over an old cache: %v %q %s", err, out, errs)
	}
	writeExec(t, bin, "#!/bin/sh\necho changed\n")
	n := rel.requests()
	out, errs, err := launchPS(t, root, env, "b")
	if err != nil || out != "prebuilt b\n" || rel.requests() == n || !strings.Contains(errs, "no longer matches") {
		t.Errorf("changed cache: %v %q %s", err, out, errs)
	}
}

// With a signing key in the plugin, SHA256SUMS must carry a valid
// signature whose trusted comment names the release. minisign is a
// stand-in script here.
func TestLaunchPS1ChecksTheSignature(t *testing.T) {
	t.Parallel()
	name := psName()
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := psRoot(t)
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), []byte("untrusted comment: test\nRWTEST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The stand-in accepts a signature file that says "good" for the
	// plugin's key and prints the release the signature file names.
	stub := "#!/bin/sh\n[ \"$1\" = -v ] && { echo \"minisign ${STUB_MINISIGN:-2.0.1}\"; exit 0; }\nkey= sig=\nwhile [ $# -gt 0 ]; do case $1 in -p) key=$2; shift ;; -x) sig=$2; shift ;; esac; shift; done\n" +
		"grep -q TEST \"$key\" && grep -q good \"$sig\" && echo 'Signature and comment signature verified' &&\n" +
		"printf 'Trusted comment: moodlemcp %s SHA256SUMS\\r\\n' \"$(cut -d' ' -f2 \"$sig\")\"\n"
	fake := t.TempDir()
	writeExec(t, filepath.Join(fake, "minisign"), stub)
	path := "PATH=" + fake + string(os.PathListSeparator) + os.Getenv("PATH")
	try := func(sig string) (string, string, []string, error) {
		rel.set("SHA256SUMS.minisig", sig)
		data := t.TempDir()
		out, errs, err := launchPS(t, root, rel.psEnv(root, data, "MOODLEMCP_VERSION=1.2.3", path), "s")
		files, _ := os.ReadDir(filepath.Join(data, "bin", "release-1.2.3"))
		var names []string
		for _, f := range files {
			names = append(names, f.Name())
		}
		return out, errs, names, err
	}
	if _, errs, left, err := try("bad 1.2.3"); err == nil || !strings.Contains(errs, "no valid signature") || len(left) != 0 {
		t.Errorf("bad signature: %v %s %v", err, errs, left)
	}
	if _, errs, left, err := try(""); err == nil || !strings.Contains(errs, "could not download") || len(left) != 0 {
		t.Errorf("no signature: %v %s %v", err, errs, left)
	}
	if _, errs, left, err := try("good 1.2.2"); err == nil || !strings.Contains(errs, "not the one of release 1.2.3") || len(left) != 0 {
		t.Errorf("another release's signature: %v %s %v", err, errs, left)
	}
	if out, errs, _, err := try("good 1.2.3"); err != nil || out != "prebuilt s\n" || strings.Contains(errs, "no signing key") {
		t.Errorf("good signature: %v %q %s", err, out, errs)
	}
	// A key but no minisign: SHA256SUMS alone is checked, with a note, so
	// the plugin still installs.
	rel.set("SHA256SUMS.minisig", "bad 1.2.3")
	if out, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "PATH="+t.TempDir()), "n"); err != nil ||
		out != "prebuilt n\n" || !strings.Contains(errs, "minisign is not installed") || strings.Contains(errs, "SLH-DSA") {
		t.Errorf("no minisign: %v %q %s", err, out, errs)
	}
	// An SLH-DSA key (base64 "U0w...") needs minisign 2.0: 0.12 checks
	// SHA256SUMS alone and says why; 2.0.1 checks the signature.
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), []byte("untrusted comment: minisign2 public key\nU0wTEST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", path, "STUB_MINISIGN=0.12"), "o"); err != nil ||
		out != "prebuilt o\n" || !strings.Contains(errs, "minisign 0.12 is too old") || !strings.Contains(errs, "post-quantum") {
		t.Errorf("SLH-DSA, minisign 0.12: %v %q %s", err, out, errs)
	}
	if _, errs, _, err := try("bad 1.2.3"); err == nil || !strings.Contains(errs, "no valid signature") {
		t.Errorf("SLH-DSA, minisign 2.0.1, bad signature: %v %s", err, errs)
	}
}

// The real minisign, with a signature made by scripts/sign.sh: the
// launcher accepts it for its release and refuses it for another one.
func TestLaunchPS1AcceptsASignatureOfSignScript(t *testing.T) {
	t.Parallel()
	pwshPath(t)
	needMinisign(t)
	name := psName()
	pub, sec := minisignKey(t)
	sums := sumsFor(name, fakeBinary)
	root := psRoot(t)
	key, err := os.ReadFile(pub) //nolint:gosec // test: the test's own key
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), key, 0o600); err != nil { //nolint:gosec // test: a copy in the test's own temp dir
		t.Fatal(err)
	}
	for _, c := range []struct {
		signed string
		ok     bool
	}{{"1.2.3", true}, {"1.2.2", false}} {
		rel := newRelease(t, "1.2.3", "")
		rel.set("SHA256SUMS", sums)
		rel.set(name, fakeBinary)
		rel.set("SHA256SUMS.minisig", signSums(t, sec, c.signed, sums))
		out, errs, err := launchPS(t, root, rel.psEnv(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "s")
		if c.ok && (err != nil || out != "prebuilt s\n") {
			t.Errorf("signed for 1.2.3: %v %q %s", err, out, errs)
		}
		if !c.ok && (err == nil || !strings.Contains(errs, "not the one of release 1.2.3")) {
			t.Errorf("signed for %s: %v %q %s", c.signed, err, out, errs)
		}
	}
}

// Starts that build from source at once each build under a name of their
// own, rename it into place and all run the binary; no part file is left.
func TestLaunchPS1ConcurrentBuilds(t *testing.T) {
	t.Parallel()
	pwshPath(t) // skips here: a Skip in the starts' goroutines ends only those
	root := psRoot(t)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "outputs")
	fakeGo := "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
		"printf '%s\\n' \"$out\" >>\"$STANDIN_LOG\"\nsleep 0.3\n" +
		"printf '#!/bin/sh\\necho built \"$@\"\\n' >\"$out\"\nchmod 755 \"$out\"\n"
	data := t.TempDir()
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data, "MOODLEMCP_VERSION=source",
		"PATH="+standIns(t, map[string]string{"go": fakeGo}), "STANDIN_LOG="+log)

	const n = 4
	var wg sync.WaitGroup
	results := make([]string, n)
	for i := range n {
		wg.Go(func() {
			out, errs, err := launchPS(t, root, env, "z")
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
		if !strings.HasSuffix(o, ".tmp") {
			t.Errorf("a build wrote the final name %s", o)
		}
		seen[o] = true
	}
	bins, _ := filepath.Glob(filepath.Join(data, "bin", "src-*", "*"))
	if len(bins) != 1 || filepath.Base(bins[0]) != psName() {
		t.Errorf("build directory: %v", bins)
	}
	// The next start uses the build: no go needed.
	env = append(env, "PATH="+t.TempDir())
	if out, errs, err := launchPS(t, root, env, "again"); err != nil || out != "built again\n" || strings.Contains(errs, "building") {
		t.Errorf("cached build: %v %q %s", err, out, errs)
	}
}

// A failed build says so, leaves no part file, and the start fails.
func TestLaunchPS1BuildFails(t *testing.T) {
	t.Parallel()
	root := psRoot(t)
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	fakeGo := "#!/bin/sh\nout=\nwhile [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=$2; shift; done\n" +
		"echo half >\"$out\"\necho 'compile error' >&2\nexit 1\n"
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data, "MOODLEMCP_VERSION=source",
		"PATH="+standIns(t, map[string]string{"go": fakeGo}))
	out, errs, err := launchPS(t, root, env, "z")
	if err == nil || out != "" || !strings.Contains(errs, "the build failed") || !strings.Contains(errs, "compile error") {
		t.Errorf("failed build: %v %q %s", err, out, errs)
	}
	if left, _ := filepath.Glob(filepath.Join(data, "bin", "src-*", "*")); len(left) != 0 {
		t.Errorf("a failed build left %v", left)
	}
	// No go at all: one line with the ways out.
	env = append(env, "PATH="+t.TempDir())
	if _, errs, err := launchPS(t, root, env, "z"); err == nil || !strings.Contains(errs, "no Go toolchain") || !strings.Contains(errs, "MOODLEMCP_BIN") {
		t.Errorf("no go: %v %s", err, errs)
	}
}

// The real source build: `launch.ps1 version` builds moodlemcp once and
// prints its version on stdout; the second start uses the cache.
func TestLaunchPS1BuildsFromSource(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the binary")
	}
	pwshPath(t)
	root := filepath.Join(t.TempDir(), "plugin")
	copySource(t, repoRoot(t), root)
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "launch.ps1"), b, 0o600); err != nil { //nolint:gosec // test: a copy in the test's own temp dir
		t.Fatal(err)
	}
	data := t.TempDir()
	env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+data, "MOODLEMCP_VERSION=source")
	out, errs, err := launchPS(t, root, env, "version")
	if err != nil || !strings.HasPrefix(out, "moodlemcp src-") || strings.Count(out, "\n") != 1 {
		t.Fatalf("first run: %v\nstdout %q\nstderr %s", err, out, errs)
	}
	if !strings.Contains(errs, "building moodlemcp from source") {
		t.Errorf("no build message: %s", errs)
	}
	out2, errs, err := launchPS(t, root, env, "version")
	if err != nil || out2 != out || strings.Contains(errs, "building") {
		t.Errorf("second run did not use the cache: %v %q %s", err, out2, errs)
	}
}

// stdio passes through launch.ps1 unchanged and line by line: an MCP
// client writes a request and waits for the answer before it writes the
// next one, while the server keeps running.
func TestLaunchPS1StdioRoundTrip(t *testing.T) {
	t.Parallel()
	root := psRoot(t)
	echo := filepath.Join(t.TempDir(), "server")
	writeExec(t, echo, "#!/bin/sh\nwhile IFS= read -r line; do printf '%s\\n' \"answer $line\"; done\necho 'bye' >&2\n")
	cmd := psCommand(t, root, cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_BIN="+echo), "serve")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(outPipe)
	for _, req := range []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"name":"ü ö"}}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`} {
		if _, err := io.WriteString(in, req+"\n"); err != nil {
			t.Fatal(err)
		}
		got := make(chan string, 1)
		go func() {
			l, _ := lines.ReadString('\n')
			got <- l
		}()
		select {
		case l := <-got:
			if l != "answer "+req+"\n" {
				t.Errorf("answer: %q", l)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("no answer to %s while the server runs (stderr %s)", req, errb.String())
		}
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("exit: %v %s", err, errb.String())
	}
}

// pathOf is a PATH holding only the basic tools check.sh needs and the
// given stand-ins, so a test decides which linters "are installed".
func pathOf(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"sh", "dirname", "cat", "grep", "head", "awk"} {
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(dir, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, body := range scripts {
		writeExec(t, filepath.Join(dir, name), body)
	}
	return dir
}

// scripts/check.sh scripts fails on a shellcheck finding and skips, with
// a line, every linter that is not installed.
func TestCheckScriptScriptsStep(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := scriptRoot(t, "check.sh", "launch.sh")
	for _, tc := range []struct {
		name    string
		tools   map[string]string
		wantOK  bool
		want    []string
		notWant []string
	}{
		{"nothing installed", nil, true,
			[]string{"skipped shellcheck: not installed", "skipped the PowerShell parse check and PSScriptAnalyzer: pwsh is not installed"}, nil},
		{"shellcheck finds something", map[string]string{"shellcheck": "#!/bin/sh\necho \"SC2086 in $*\"\nexit 1\n"}, false,
			[]string{"SC2086 in scripts/check.sh scripts/launch.sh"}, []string{"shellcheck: ok"}},
		{"shellcheck clean", map[string]string{"shellcheck": "#!/bin/sh\nexit 0\n"}, true,
			[]string{"shellcheck: ok", "pwsh is not installed"}, nil},
	} {
		out, errs, err := runScript(t, root, "check.sh", scriptEnv("PATH="+pathOf(t, tc.tools), "GO_COVERAGE_MIN=0"), "scripts")
		if tc.wantOK != (err == nil) {
			t.Errorf("%s: %v\nstdout %s\nstderr %s", tc.name, err, out, errs)
		}
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: no %q in:\n%s", tc.name, w, out)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(out, w) {
				t.Errorf("%s: %q in:\n%s", tc.name, w, out)
			}
		}
	}
}

// With pwsh and the pinned PSScriptAnalyzer, the step parses launch.ps1
// and fails on a syntax error or an analyzer warning; the shipped files
// pass.
func TestCheckScriptScriptsStepPowerShell(t *testing.T) {
	t.Parallel()
	pwsh := pwshPath(t)
	check, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "check.sh"))
	if err != nil {
		t.Fatal(err)
	}
	pin := regexp.MustCompile(`(?m)^PSSA_VERSION=(\S+)$`).FindSubmatch(check)
	if pin == nil {
		t.Fatal("check.sh pins no PSSA_VERSION")
	}
	installed, err := exec.CommandContext(t.Context(), pwsh, "-NoProfile", "-NonInteractive", "-Command", //nolint:gosec // test: fixed command
		"(Get-Module -ListAvailable PSScriptAnalyzer).Version -join ' '").Output()
	if err != nil || !slices.Contains(strings.Fields(string(installed)), string(pin[1])) {
		t.Skipf("PSScriptAnalyzer %s is not installed (CONTRIBUTING.md, Development setup)", pin[1])
	}
	shipped, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", "launch.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + pathOf(t, map[string]string{"shellcheck": "#!/bin/sh\nexit 0\n"}) + string(os.PathListSeparator) + filepath.Dir(pwsh)
	for _, tc := range []struct {
		name, add string
		wantOK    bool
		want      string
	}{
		{"shipped", "", true, "PSScriptAnalyzer: ok"},
		{"syntax error", "\n$x = (\n", false, "launch.ps1:"},
		{"analyzer warning", "\nfunction Get-Thing { Write-Host 'x' }\n", false, "PSAvoidUsingWriteHost"},
	} {
		root := scriptRoot(t, "check.sh", "PSScriptAnalyzerSettings.psd1")
		if err := os.WriteFile(filepath.Join(root, "scripts", "launch.ps1"), append(slices.Clone(shipped), tc.add...), 0o600); err != nil { //nolint:gosec // test: a copy in the test's own temp dir
			t.Fatal(err)
		}
		out, errs, err := runScript(t, root, "check.sh", scriptEnv(path, "GO_COVERAGE_MIN=0"), "scripts")
		if tc.wantOK != (err == nil) || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %v want %q\nstdout %s\nstderr %s", tc.name, err, tc.want, out, errs)
		}
	}
}

// scripts/check.sh doctor never fails: it names each missing program, the
// step that needs it and how to install it.
func TestCheckScriptDoctor(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := scriptRoot(t, "check.sh")
	out, errs, err := runScript(t, root, "check.sh", scriptEnv("PATH="+pathOf(t, map[string]string{
		"shellcheck": "#!/bin/sh\necho 'ShellCheck - shell script analysis tool'\necho 'version: 0.12.0'\n",
	}), "GO_COVERAGE_MIN=0"), "doctor")
	if err != nil {
		t.Fatalf("doctor failed: %v\n%s\n%s", err, out, errs)
	}
	for _, w := range []string{
		"found    shellcheck                 0.12.0    scripts",
		"MISSING  go ",
		"MISSING  pwsh ",
		"install: Go 1.27.4 or later",
		"MISSING  PSScriptAnalyzer 1.25.0",
		"Install-Module PSScriptAnalyzer -RequiredVersion 1.25.0 -Scope CurrentUser",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("no %q in:\n%s", w, out)
		}
	}
}
