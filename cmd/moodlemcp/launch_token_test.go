// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MOODLEMCP_GITLAB_TOKEN goes only to another GitLab (a private fork),
// never to the default one. The test points the launcher's default GitLab
// at the local registry and leaves MOODLEMCP_GITLAB_URL unset.
func TestLauncherKeepsTheTokenFromTheDefaultGitLab(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	needCurl(t)
	name := "moodlemcp-" + plat
	const tok = "glpat-default-0123456789"
	rel := newRelease(t, "1.2.3", "")
	rel.set("SHA256SUMS", sumsFor(name, fakeBinary))
	rel.set(name, fakeBinary)
	root := fakeRoot(t)
	script := filepath.Join(root, "scripts", "launch.sh")
	b, err := os.ReadFile(script) //nolint:gosec // test: the launcher copy of this test
	if err != nil {
		t.Fatal(err)
	}
	const line = "default_gitlab=https://gitlab.com\n"
	if !strings.Contains(string(b), line) {
		t.Fatalf("the launcher no longer sets %q", line)
	}
	b = []byte(strings.Replace(string(b), line, "default_gitlab="+rel.srv.URL+"\n", 1))
	if err := writeExecutable(script, b, 0o755); err != nil { //nolint:gosec // executable script
		t.Fatal(err)
	}
	env := rel.env(root, t.TempDir(), "MOODLEMCP_VERSION=1.2.3", "MOODLEMCP_GITLAB_URL=", "MOODLEMCP_GITLAB_TOKEN="+tok)
	out, errs, err := launch(t, root, env, "p")
	if err != nil || out != "prebuilt p\n" {
		t.Fatalf("download from the default GitLab: %v %q %s", err, out, errs)
	}
	if !strings.Contains(errs, "MOODLEMCP_GITLAB_TOKEN is only sent to the GitLab in MOODLEMCP_GITLAB_URL") {
		t.Errorf("no notice: %s", errs)
	}
	_, tokens := rel.seen()
	if len(tokens) == 0 {
		t.Fatal("no request reached the registry")
	}
	for _, h := range tokens {
		if h != "" {
			t.Fatalf("the default GitLab got a PRIVATE-TOKEN header")
		}
	}
}
