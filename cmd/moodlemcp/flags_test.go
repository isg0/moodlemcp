// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMaxOutputFlag(t *testing.T) {
	isolate(t)
	site := envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"})
	for _, v := range []string{"9999", "0", "-1", "lots"} {
		if _, err := loadConfig(t.Context(), []string{"--max-output", v}, site, io.Discard); err == nil || !strings.Contains(err.Error(), "max-output") {
			t.Errorf("--max-output %s: %v", v, err)
		}
	}
	c, err := loadConfig(t.Context(), []string{"--max-output", "120000"}, site, io.Discard)
	if err != nil || c.MaxOutput != 120_000 {
		t.Fatalf("--max-output 120000: %v", err)
	}
	if c, _ := loadConfig(t.Context(), nil, site, io.Discard); c.MaxOutput != 0 {
		t.Errorf("default max output %d, want 0 (the registry's default)", c.MaxOutput)
	}
}

func TestRemoteWarningNamesCleartext(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"listening beyond this computer", "cleartext", "put TLS in front"} {
		if !strings.Contains(remoteWarning, want) {
			t.Errorf("the --allow-remote warning lacks %q: %s", want, remoteWarning)
		}
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestConfigDecodeErrorsAreFixedTexts(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "c.json")
	for body, want := range map[string]string{
		`{"site":"https://x.example.org",`: "is not valid JSON",
		`[1,2]`:                            "is not a JSON object",
		`{"site":"https://x.example.org","allowWrite":"MARKEDVAL"}`: `"allowWrite" must be true or false`,
		`{"site":"https://x.example.org","courses":"MARKEDVAL"}`:    `"courses" must be a list of course ids`,
		`{"site":"https://x.example.org","courses":[1.5]}`:          `"courses" must be a list of course ids`,
		`{"site":["MARKEDVAL"]}`:                                    `"site" must be a text`,
		`{"site":"https://x.example.org","ratePerMinute":"MARKED"}`: `"ratePerMinute" must be a whole number`,
		`{"site":"https://x.example.org","MARKEDVAL":1}`:            "has an unknown key; the keys are site, tokenFile",
	} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		_, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "MARKED") || strings.Contains(err.Error(), "Go ") {
			t.Errorf("%s: %v, want %q", body, err, want)
		}
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestAllowedHostFlag(t *testing.T) {
	isolate(t)
	site := envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"})
	c, err := loadConfig(t.Context(), []string{"--allowed-host", "mcp.example.org", "--allowed-host", "Box.Local"}, site, io.Discard)
	if err != nil || strings.Join(c.AllowedHosts, ",") != "mcp.example.org,box.local" {
		t.Fatalf("--allowed-host: %v %v", c, err)
	}
	for _, bad := range []string{"", "a b", "x:80", "http://x"} {
		if _, err := loadConfig(t.Context(), []string{"--allowed-host", bad}, site, io.Discard); err == nil || !strings.Contains(err.Error(), "--allowed-host") {
			t.Errorf("--allowed-host %q: %v", bad, err)
		}
	}
	for _, tc := range []struct {
		addr  string
		extra []string
		want  string
	}{
		{"127.0.0.1:8765", []string{"mcp.example.org"}, "127.0.0.1,localhost,::1,mcp.example.org"},
		{"127.0.0.1:8765", nil, "127.0.0.1,localhost,::1"},
		{"0.0.0.0:8765", nil, ""},
		{"0.0.0.0:8765", []string{"mcp.example.org"}, "mcp.example.org,localhost,127.0.0.1,::1"},
	} {
		if got := strings.Join(hostAllowlist(tc.addr, tc.extra), ","); got != tc.want {
			t.Errorf("%s %v: %s, want %s", tc.addr, tc.extra, got, tc.want)
		}
	}
	if !strings.Contains(hostHint, "--allowed-host") {
		t.Errorf("the 403 hint does not name the flag: %s", hostHint)
	}
}
