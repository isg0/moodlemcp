// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Release signing (scripts/sign.sh), the release check
// (scripts/release-check.sh) and what the launcher demands of a signature
// and of its download directory.

// needMinisign skips a test that needs the real minisign tool.
func needMinisign(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("minisign"); err != nil {
		t.Skip("minisign is not installed: the signing tests need it (https://jedisct1.github.io/minisign/)")
	}
}

// minisignKey makes a throwaway key pair without a password in a test
// directory and returns the public and the secret key file.
func minisignKey(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	pub, sec := filepath.Join(dir, "test.pub"), filepath.Join(dir, "test.key")
	cmd := exec.CommandContext(t.Context(), "minisign", "-G", "-W", "-p", pub, "-s", sec) //nolint:gosec // test: paths in the test's own temp dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("minisign -G: %v %s", err, out)
	}
	return pub, sec
}

// scriptEnv is the environment without any CI or signing variable, so a
// key or a tag of the pipeline running the tests never leaks in.
func scriptEnv(extra ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "MINISIGN_") || strings.HasPrefix(kv, "CI_") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

// runScript runs scripts/<name> of root with env and returns stdout,
// stderr and the error.
func runScript(t *testing.T, root, name string, env []string, args ...string) (string, string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{filepath.Join(root, "scripts", name)}, args...)...) //nolint:gosec // test: runs the script under test
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// scriptRoot is a temporary checkout holding the named scripts of this
// repository.
func scriptRoot(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(repoRoot(t), "scripts", n)) //nolint:gosec // test: a script of this repository
		if err != nil {
			t.Fatal(err)
		}
		if err := writeExecutable(filepath.Join(root, "scripts", n), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// signSums signs body as SHA256SUMS of version with sign.sh and returns
// the signature file's content.
func signSums(t *testing.T, sec, version, body string) string {
	t.Helper()
	root := scriptRoot(t, "sign.sh")
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, errs, err := runScript(t, root, "sign.sh", scriptEnv("MINISIGN_SECRET_KEY="+sec, "CI_COMMIT_TAG=v"+version), version); err != nil {
		t.Fatalf("sign.sh %s: %v %s %s", version, err, out, errs)
	}
	sig, err := os.ReadFile(filepath.Join(root, "dist", "SHA256SUMS.minisig")) //nolint:gosec // test: the test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	return string(sig)
}

// A valid signature of another release's SHA256SUMS must not stand in for
// this one: the signed trusted comment names the release.
func TestLauncherRequiresTheTrustedCommentOfTheRelease(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	needMinisign(t)
	pub, sec := minisignKey(t)
	name := "moodlemcp-" + plat
	sums := sumsFor(name, fakeBinary)
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sums)
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	key, err := os.ReadFile(pub) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), key, 0o600); err != nil { //nolint:gosec // test: the test's own temp dir
		t.Fatal(err)
	}

	rel.set("SHA256SUMS.minisig", signSums(t, sec, "1.2.2", sums))
	_, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "x")
	if err == nil || !strings.Contains(errs, "is not the one of release 1.2.3") {
		t.Errorf("a signature of release 1.2.2 was taken for 1.2.3: %v %s", err, errs)
	}

	rel.set("SHA256SUMS.minisig", signSums(t, sec, "1.2.3", sums))
	out, errs, err := launch(t, root, rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3"), "ok")
	if err != nil || out != "prebuilt ok\n" {
		t.Errorf("the release's own signature: %v %q %s", err, out, errs)
	}
}

// releaseDir lists the launcher's cache directory of a release.
func releaseDir(t *testing.T, data, version string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(data, "bin", "release-"+version))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	return names
}

// Downloads go into a private directory of their own in the temp
// directory: nothing half-checked is ever next to the cached binary, and
// the checked binary is moved out of the temp directory.
func TestLauncherDownloadLeavesOnlyTheCheckedBinary(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, "another binary"))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	data, tmp := t.TempDir(), t.TempDir()
	env := rel.env(root, data, "MOODLEMCP_VERSION=1.2.3", "TMPDIR="+tmp)

	if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, "does not match its SHA256SUMS") {
		t.Fatalf("a wrong digest: %v %s", err, errs)
	}
	if got := releaseDir(t, data, "1.2.3"); len(got) != 0 {
		t.Errorf("a refused download left %v", got)
	}

	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	if out, errs, err := launch(t, root, env, "y"); err != nil || out != "prebuilt y\n" {
		t.Fatalf("download: %v %q %s", err, out, errs)
	}
	if got, want := releaseDir(t, data, "1.2.3"), []string{name, name + ".sha256"}; !slices.Equal(got, want) {
		t.Errorf("release directory = %v, want %v", got, want)
	}
	// Each run removes its download directory (launch_cleanup_test.go);
	// where a sandbox forbids the removal, what stays is private and
	// never holds the checked binary.
	runs, err := filepath.Glob(filepath.Join(tmp, "*"))
	if err != nil || len(runs) > 2 {
		t.Fatalf("want at most one download directory per run in TMPDIR, got %v %v", runs, err)
	}
	for _, run := range runs {
		if info, err := os.Stat(run); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("download directory %s is not private: %v %v", run, info, err)
		}
	}
}

func TestSignScript(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := scriptRoot(t, "sign.sh")
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte("00  moodlemcp-linux-amd64\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sig := filepath.Join(root, "dist", "SHA256SUMS.minisig")

	// A tagged release without a key fails; any other run says it skips.
	if _, errs, err := runScript(t, root, "sign.sh", scriptEnv("CI_COMMIT_TAG=v1.2.3"), "1.2.3"); err == nil || !strings.Contains(errs, "a tagged release must be signed") {
		t.Errorf("tag without a key: %v %s", err, errs)
	}
	if out, errs, err := runScript(t, root, "sign.sh", scriptEnv(), "1.2.3"); err != nil || !strings.Contains(out, "stays unsigned") {
		t.Errorf("untagged without a key: %v %s %s", err, out, errs)
	}
	if _, err := os.Stat(sig); err == nil {
		t.Error("a signature without a key")
	}
	if _, _, err := runScript(t, root, "sign.sh", scriptEnv()); err == nil {
		t.Error("no version: want a usage error")
	}

	needMinisign(t)
	pub, sec := minisignKey(t)
	if out, errs, err := runScript(t, root, "sign.sh", scriptEnv("MINISIGN_SECRET_KEY="+sec, "CI_COMMIT_TAG=v1.2.3"), "1.2.3"); err != nil {
		t.Fatalf("sign: %v %s %s", err, out, errs)
	}
	cmd := exec.CommandContext(t.Context(), "minisign", "-V", "-p", pub, "-m", filepath.Join(root, "dist", "SHA256SUMS"), "-x", sig) //nolint:gosec // test
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Trusted comment: moodlemcp 1.2.3 SHA256SUMS\n") {
		t.Errorf("signature: %v %s", err, out)
	}

	// With the repository's public key of another key pair, signing fails.
	other, _ := minisignKey(t)
	key, err := os.ReadFile(other) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), key, 0o600); err != nil { //nolint:gosec // test: the test's own temp dir
		t.Fatal(err)
	}
	if _, errs, err := runScript(t, root, "sign.sh", scriptEnv("MINISIGN_SECRET_KEY="+sec), "1.2.3"); err == nil || !strings.Contains(errs, "wrong key") {
		t.Errorf("a key that does not match scripts/minisign.pub: %v %s", err, errs)
	}
}

// releaseRoot is a checkout with release-check.sh, plugin version 1.2.3
// and, when pub is true, a scripts/minisign.pub.
func releaseRoot(t *testing.T, pub bool) string {
	t.Helper()
	root := scriptRoot(t, "release-check.sh")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), []byte("{\n  \"name\": \"moodlemcp\",\n  \"version\": \"1.2.3\"\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pub {
		if err := os.WriteFile(filepath.Join(root, "scripts", "minisign.pub"), []byte("untrusted comment: test\nRWQtest\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// A tag without scripts/minisign.pub in the repository fails before
// anything is published: the launcher could not check its signature.
func TestReleaseCheckNeedsThePublicKey(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := releaseRoot(t, false)
	if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("# Changelog\n\n## [1.2.3] - 2026-12-20\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errs, err := runScript(t, root, "release-check.sh", scriptEnv(), "v1.2.3"); err == nil || !strings.Contains(errs, "scripts/minisign.pub") {
		t.Errorf("a release without the public key: %v %s", err, errs)
	}
}

func TestReleaseCheck(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := releaseRoot(t, true)
	changelog := func(body string) {
		if err := os.WriteFile(filepath.Join(root, "CHANGELOG.md"), []byte("# Changelog\n\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, tag, changelog, want string
	}{
		{"released", "v1.2.3", "## [1.2.3] - 2026-12-20\n\n## [1.2.2] - 2026-11-01\n", ""},
		{"not vX.Y.Z", "1.2.3", "## [1.2.3] - 2026-12-20\n", "the tag must be vX.Y.Z"},
		{"another plugin version", "v1.2.4", "## [1.2.4] - 2026-12-20\n", `.claude-plugin/plugin.json has version "1.2.3"`},
		{"no heading", "v1.2.3", "## [1.2.2] - 2026-11-01\n", `has no heading "## [1.2.3]"`},
		{"dots are not wildcards", "v1.2.3", "## [1x2x3] - 2026-12-20\n", `has no heading "## [1.2.3]"`},
		{"still unreleased", "v1.2.3", "## [1.2.3] - Unreleased\n", "must be \"## [1.2.3] - YYYY-MM-DD\""},
	} {
		changelog(tc.changelog)
		out, errs, err := runScript(t, root, "release-check.sh", scriptEnv(), tc.tag)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v %s", tc.name, err, errs)
			}
			continue
		}
		if err == nil || !strings.Contains(errs, tc.want) {
			t.Errorf("%s: %v %q %s, want %q", tc.name, err, out, errs, tc.want)
		}
	}
}

// The CI publish job runs the release check and the signing step before
// it uploads anything.
func TestReleaseJobChecksAndSigns(t *testing.T) {
	t.Parallel()
	ci, err := os.ReadFile(filepath.Join(repoRoot(t), ".gitlab-ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	job := string(ci)
	// The mirror starts by hand: a pipeline for every push used up its
	// compute minutes, and then every job failed without being run.
	_, rules, _ := strings.Cut(job, "\nworkflow:\n  rules:\n")
	rules, _, _ = strings.Cut(rules, "\n\n")
	if want := `    - if: $CI_PIPELINE_SOURCE == "web"`; rules != want {
		t.Errorf(".gitlab-ci.yml must start by hand only: workflow rules %q, want %q", rules, want)
	}
	i := strings.Index(job, "\nrelease:publish:")
	if i < 0 {
		t.Fatal("no release:publish job")
	}
	job = job[i:]
	check, sign, upload := strings.Index(job, "scripts/release-check.sh"), strings.Index(job, "scripts/sign.sh"), strings.Index(job, "--upload-file")
	if check < 0 || sign < 0 || upload < 0 || check > sign || sign > upload {
		t.Errorf("release:publish must run release-check.sh, then sign.sh, then upload: %d %d %d", check, sign, upload)
	}
	if strings.Contains(job[:upload], "if [ -n \"${MINISIGN_SECRET_KEY") {
		t.Error("release:publish signs only when the key exists; sign.sh must decide (and fail on a tag)")
	}
	// Both hosts sign with minisign 2 (the key is SLH-DSA), never with
	// Alpine's older package.
	gh, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	ghJob := string(gh)
	if k := strings.Index(ghJob, "\n  release-publish:"); k >= 0 {
		ghJob = ghJob[k:]
	}
	// A umask for the key file must not reach sign.sh: the upload outside
	// the container then cannot read the signature.
	if strings.Contains(ghJob, "umask 077 &&") && !strings.Contains(ghJob, "(umask 077 &&") {
		t.Error("ci.yml: the umask for the key file must stay in a subshell, or SHA256SUMS.minisig is unreadable for the upload")
	}
	for name, j := range map[string]string{".gitlab-ci.yml": job, "ci.yml": ghJob} {
		get, sign := strings.Index(j, "scripts/get-minisign.sh"), strings.Index(j, "scripts/sign.sh")
		if get < 0 || get > sign || strings.Contains(j, "apk add --no-cache minisign") || strings.Contains(j, "curl minisign") {
			t.Errorf("%s must install minisign with scripts/get-minisign.sh before sign.sh", name)
		}
		// A failed upload must not burn the version: dist/ is checked
		// after signing and before anything is sent.
		if pc := strings.Index(j, "sh scripts/publish-check.sh"); pc < sign {
			t.Errorf("%s must run scripts/publish-check.sh after sign.sh", name)
		}
	}
	// GitHub releases start by hand, and the tag comes into being only
	// when a draft holding every file is published: no tag push starts a
	// release, and the job never needs a tag that exists already.
	create, publish := strings.Index(ghJob, "gh release create"), strings.Index(ghJob, "gh release edit \"v$VERSION\" --draft=false")
	if create < 0 || publish < create || !strings.Contains(ghJob[create:publish], "--draft") || !strings.Contains(ghJob[create:publish], "--target \"$GITHUB_SHA\"") {
		t.Error("ci.yml must make the release as a draft on the built commit and publish it after the upload")
	}
	on := string(gh)[strings.Index(string(gh), "\non:"):strings.Index(string(gh), "\npermissions:")]
	if strings.Contains(on, "tags:") || !strings.Contains(on, "workflow_dispatch:") || strings.Contains(ghJob, "--verify-tag") ||
		!strings.Contains(ghJob, "if: github.event_name == 'workflow_dispatch' && github.ref == 'refs/heads/main'") {
		t.Error("ci.yml must start a release by hand on main and not from a pushed tag")
	}
}

// publish-check.sh refuses a dist/ that would fail or mislead mid-upload:
// an unreadable or empty file, a file SHA256SUMS does not list or match,
// and a missing signature or one of another release.
func TestPublishCheck(t *testing.T) {
	t.Parallel()
	root := scriptRoot(t, "publish-check.sh")
	dist := filepath.Join(root, "dist")
	write := func(name, s string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dist, name), []byte(s), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dist, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	reset := func() {
		t.Helper()
		if err := os.RemoveAll(dist); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dist, 0o750); err != nil {
			t.Fatal(err)
		}
		write("moodlemcp-linux-amd64", fakeBinary, 0o644)
		write("moodlemcp-windows-amd64.exe", "exe", 0o644)
		write("SHA256SUMS", sumsFor("moodlemcp-linux-amd64", fakeBinary)+sumsFor("moodlemcp-windows-amd64.exe", "exe"), 0o644)
		write("SHA256SUMS.minisig", "untrusted comment: x\nsig\ntrusted comment: moodlemcp 1.0.1 SHA256SUMS\nsig\n", 0o644)
	}
	check := func(what, want string) {
		t.Helper()
		out, errs, err := runScript(t, root, "publish-check.sh", scriptEnv(), "1.0.1")
		if want == "" {
			if err != nil || !strings.Contains(out, "2 files") {
				t.Errorf("%s: %v %s %s", what, err, out, errs)
			}
		} else if err == nil || !strings.Contains(errs, want) {
			t.Errorf("%s: want %q, got %v %s", what, want, err, errs)
		}
		reset()
	}
	reset()
	check("a good dist/", "")
	// The Alpine image's sha256sum is BusyBox's, which knows only short
	// options: a stand-in that refuses anything else.
	if gnu, err := exec.LookPath("sha256sum"); err == nil {
		fake := t.TempDir()
		writeExec(t, filepath.Join(fake, "sha256sum"), "#!/bin/sh\nfor a; do case $a in --*) echo \"unrecognized option: $a\" >&2; exit 1 ;; esac; done\nexec "+gnu+" \"$@\"\n")
		env := append(scriptEnv(), "PATH="+fake+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, errs, err := runScript(t, root, "publish-check.sh", env, "1.0.1"); err != nil || !strings.Contains(out, "2 files") {
			t.Errorf("BusyBox sha256sum: %v %s %s", err, out, errs)
		}
	}
	if os.Geteuid() > 0 { // root reads any file
		write("SHA256SUMS.minisig", "trusted comment: moodlemcp 1.0.1 SHA256SUMS\n", 0o200)
		check("an unreadable signature", "not readable")
	}
	write("moodlemcp-linux-amd64", "", 0o644)
	check("an empty file", "is empty")
	write("extra", "x", 0o644)
	check("a file SHA256SUMS does not list", "extra is not in SHA256SUMS")
	write("moodlemcp-linux-amd64", "changed", 0o644)
	check("a file that does not match", "does not match")
	write("SHA256SUMS", sumsFor("moodlemcp-linux-amd64", fakeBinary)+sumsFor("moodlemcp-windows-amd64.exe", "exe")+sumsFor("gone", "x"), 0o644)
	check("SHA256SUMS lists a missing file", "not in dist/")
	if err := os.Remove(filepath.Join(dist, "SHA256SUMS.minisig")); err != nil {
		t.Fatal(err)
	}
	check("no signature", "SHA256SUMS.minisig is missing")
	write("SHA256SUMS.minisig", "trusted comment: moodlemcp 1.0.0 SHA256SUMS\n", 0o644)
	check("another release's signature", "not the signature of release 1.0.1")
}
