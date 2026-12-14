// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A prebuilt binary in dist/ runs only when it is the version this start
// wants: a leftover build of another version (or of a commit) must not
// stand in for the plugin's release or for the source.

// distBinary is a stand-in prebuilt that reports version v.
func distBinary(v string) string {
	return "#!/bin/sh\nif [ \"$1\" = version ]; then echo \"moodlemcp " + v + "\"; exit 0; fi\necho prebuilt \"$@\"\n"
}

// distRoot is a plugin root with a checked dist/ binary reporting have
// and, unless plugin is "", a plugin manifest of version plugin.
func distRoot(t *testing.T, name, have, plugin string) string {
	t.Helper()
	root := fakeRoot(t)
	body := distBinary(have)
	if err := os.MkdirAll(filepath.Join(root, "dist"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(filepath.Join(root, "dist", name), []byte(body), 0o755); err != nil { //nolint:gosec // executable
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "SHA256SUMS"), []byte(sumsFor(name, body)), 0o600); err != nil {
		t.Fatal(err)
	}
	if plugin != "" {
		_ = os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o750)
		manifest := "{\n  \"name\": \"moodlemcp\",\n  \"version\": \"" + plugin + "\"\n}\n"
		if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLauncherRunsDistOnlyForTheWantedVersion(t *testing.T) {
	t.Parallel()
	plat := launcherOS(t)
	name := "moodlemcp-" + plat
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
			root := distRoot(t, name, c.have, c.plugin)
			env := cleanEnv("CLAUDE_PLUGIN_ROOT="+root, "CLAUDE_PLUGIN_DATA="+t.TempDir(), "TMPDIR="+t.TempDir())
			if c.env != "" {
				env = append(env, c.env)
			}
			out, errs, err := launch(t, root, env, "serve")
			if c.runs {
				if err != nil || out != "prebuilt serve\n" || errs != "" {
					t.Errorf("dist did not run: %v %q %s", err, out, errs)
				}
				return
			}
			if strings.Contains(out, "prebuilt") {
				t.Errorf("dist of version %q ran: %q", c.have, out)
			}
			// One line says why dist/ is passed over; the start then goes
			// on (here it ends without a release and without source).
			if n := strings.Count(errs, "dist/"+name); n != 1 || !strings.Contains(errs, "not using it") {
				t.Errorf("want one note about dist/%s, got %d:\n%s", name, n, errs)
			}
			if strings.Contains(errs, "refusing") {
				t.Errorf("a version mismatch is not a refusal:\n%s", errs)
			}
		})
	}
}
