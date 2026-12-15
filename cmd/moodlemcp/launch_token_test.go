// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"
)

// MOODLEMCP_GITHUB_TOKEN goes only to the API of a fork named in
// MOODLEMCP_GITHUB_REPO, never with the project's own public repository,
// whether that is left unset or named.
func TestLauncherKeepsTheTokenFromTheDefaultRepository(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	const tok = "ghp_default0123456789"
	for _, repo := range []string{"", "isg0/moodlemcp"} {
		rel := newRelease(t, "1.2.3", "")
		rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
		rel.set(name, fakeBinary)
		root := fakeRoot(t)
		env := rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITHUB_REPO="+repo, "MOODLEMCP_GITHUB_TOKEN="+tok)
		out, errs, err := launch(t, root, env, "p")
		if err != nil || out != "prebuilt p\n" {
			t.Fatalf("repo %q: download from the default repository: %v %q %s", repo, err, out, errs)
		}
		if !strings.Contains(errs, "MOODLEMCP_GITHUB_TOKEN is only sent for a fork in MOODLEMCP_GITHUB_REPO") {
			t.Errorf("repo %q: no notice: %s", repo, errs)
		}
		_, auths := rel.seen()
		if len(auths) == 0 {
			t.Fatal("no request reached the release server")
		}
		for _, h := range auths {
			if h != "" {
				t.Fatalf("repo %q: the default repository got an Authorization header", repo)
			}
		}
	}
}

// The GitHub addresses must be https and the repository owner/name, with
// fixed texts, before anything is downloaded or built.
func TestLauncherRefusesBadGitHubSettings(t *testing.T) {
	t.Parallel()
	launcherOS(t)
	root := fakeRoot(t)
	for _, tc := range []struct{ kv, want string }{
		{"MOODLEMCP_GITHUB_URL=http://127.0.0.1:9", "MOODLEMCP_GITHUB_URL must start with https://"},
		{"MOODLEMCP_GITHUB_API_URL=http://127.0.0.1:9", "MOODLEMCP_GITHUB_API_URL must start with https://"},
		{"MOODLEMCP_GITHUB_REPO=../../x", "MOODLEMCP_GITHUB_REPO must be owner/name"},
		{"MOODLEMCP_GITHUB_REPO=a/b/c", "MOODLEMCP_GITHUB_REPO must be owner/name"},
		{"MOODLEMCP_GITHUB_REPO=a/..", "MOODLEMCP_GITHUB_REPO must be owner/name"},
		{"MOODLEMCP_GITHUB_REPO=a b/c", "MOODLEMCP_GITHUB_REPO must be owner/name"},
	} {
		env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "MOODLEMCP_VERSION=1.2.3", tc.kv)
		if _, errs, err := launch(t, root, env, "x"); err == nil || !strings.Contains(errs, tc.want) {
			t.Errorf("%s: %v %s", tc.kv, err, errs)
		}
	}
}
