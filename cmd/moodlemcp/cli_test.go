// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestSettingsAreValidated(t *testing.T) {
	isolate(t)
	site := map[string]string{"MOODLE_URL": "https://moodle.example.org"}
	for _, args := range [][]string{{"--rate", "0"}, {"--rate", "-5"}, {"--log-level", "verbose"}, {"--log-level", "warning"}} {
		if _, err := loadConfig(t.Context(), args, envOf(site), io.Discard); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	if c, err := loadConfig(t.Context(), []string{"--log-level", "DEBUG", "--rate", "1"}, envOf(site), io.Discard); err != nil || c.RatePerMinute != 1 {
		t.Errorf("good settings refused: %v", err)
	}
	for _, v := range []string{"ture", "yes please", "2"} {
		e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLEMCP_ALLOW_WRITE": v}
		if _, err := loadConfig(t.Context(), nil, envOf(e), io.Discard); err == nil || !strings.Contains(err.Error(), "MOODLEMCP_ALLOW_WRITE") {
			t.Errorf("MOODLEMCP_ALLOW_WRITE=%q: %v", v, err)
		}
	}
	//nolint:gocritic // mapKey: " false " tests that surrounding spaces are trimmed.
	for v, want := range map[string]bool{"true": true, "TRUE": true, "1": true, "false": false, "0": false, "": false, " false ": false} {
		e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLEMCP_ALLOW_WRITE": v}
		if c, err := loadConfig(t.Context(), nil, envOf(e), io.Discard); err != nil || c.AllowWrite != want {
			t.Errorf("MOODLEMCP_ALLOW_WRITE=%q: %v %v", v, c, err)
		}
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestConfigFileSettingsAreValidated(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "c.json")
	for _, body := range []string{
		`{"site":"https://x.example.org","ratePerMinute":0}`,
		`{"site":"https://x.example.org","ratePerMinute":-1}`,
		`{"site":"https://x.example.org","logLevel":"loud"}`,
	} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		if _, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard); err == nil {
			t.Errorf("%s accepted", body)
		}
	}
	missing := filepath.Join(dir, "nope", "config.json")
	_, err := loadConfig(t.Context(), []string{"--config", missing}, envOf(nil), io.Discard)
	if err == nil || err.Error() != "the config file "+missing+" does not exist (--config)" {
		t.Errorf("missing config: %v", err)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestStartupErrorsNameThePluginSetting(t *testing.T) {
	isolate(t)
	plugin := func(e map[string]string) map[string]string {
		if e == nil {
			e = map[string]string{}
		}
		e["CLAUDE_PLUGIN_ROOT"] = "/plugin"
		return e
	}
	_, _, errs := runCmd(t, []string{"check"}, plugin(nil), "")
	if !strings.Contains(errs, "(plugin: fill in the Moodle site URL setting, or run \"moodlemcp login --site URL\" once") {
		t.Errorf("no site: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, plugin(map[string]string{"MOODLE_URL": "https://moodle.example.org"}), "")
	if !strings.Contains(errs, "(plugin: the Moodle token setting)") {
		t.Errorf("no token: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, plugin(map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN": "short"}), "")
	if !strings.Contains(errs, "(plugin: the Moodle token setting)") {
		t.Errorf("bad token: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, plugin(map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN_FILE": "/does/not/exist"}), "")
	if !strings.Contains(errs, "(plugin: the Moodle token file setting)") {
		t.Errorf("bad token file: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, plugin(map[string]string{"MOODLE_URL": "ftp://moodle.example.org", "MOODLE_TOKEN": testmoodle.Token}), "")
	if !strings.Contains(errs, "(plugin: the Moodle site URL setting)") {
		t.Errorf("bad site: %s", errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestOneHelpScreen(t *testing.T) {
	isolate(t)
	code, help, _ := runCmd(t, []string{"help"}, nil, "")
	if code != 0 {
		t.Fatalf("help: %d", code)
	}
	for _, want := range []string{"serve", "check", "version", "-site", "-courses", "-allow-write", "-allow-remote", "MOODLE_URL", "MOODLE_TOKEN",
		"MOODLE_TOKEN_FILE", "MOODLEMCP_ALLOW_WRITE", "MOODLEMCP_HTTP_TOKEN", "config.json"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q", want)
		}
	}
	for _, args := range [][]string{{"--help"}, {"-h"}, {"serve", "--help"}, {"check", "-h"}} {
		code, out, errs := runCmd(t, args, nil, "")
		if code != 0 || out != help || errs != "" {
			t.Errorf("%v: %d, same screen %v, stderr %q", args, code, out == help, errs)
		}
	}
	code, _, errs := runCmd(t, []string{"--nope"}, nil, "")
	if code != 2 || !strings.Contains(errs, "moodlemcp help") {
		t.Errorf("unknown flag: %d %q", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"serve", "--releases"}, nil, ""); code != 2 || !strings.Contains(errs, "releases") {
		t.Errorf("a flag of check given to serve: %d %q", code, errs)
	}
	if code, out, _ := runCmd(t, []string{"version"}, nil, ""); code != 0 || !strings.HasPrefix(out, "moodlemcp ") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, _, errs := runCmd(t, []string{"bogus"}, nil, ""); code != 2 || !strings.Contains(errs, "unknown command") {
		t.Errorf("bogus: %d %q", code, errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheckReport(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "Batching:  on\n") || strings.Contains(out, "Missing") {
		t.Errorf("check: %d %s %s", code, out, errs)
	}
	for _, want := range []string{"Fake Moodle", "Sam Student", strconv.Itoa(len(testmoodle.AllFunctions())) + " available", "Writes:    off"} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
	bad := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": "wrong-token-000"}
	if code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, bad, ""); code != 1 || !strings.Contains(errs, "refused the token") {
		t.Errorf("bad token: %d %s", code, errs)
	}
	// Without --allow-private-site plain http is refused, and so is the
	// fake's loopback address over https, each with its reason.
	if code, _, errs := runCmd(t, []string{"check"}, e, ""); code != 2 || !strings.Contains(errs, "must use https://") {
		t.Errorf("http site: %d %s", code, errs)
	}
	loop := map[string]string{"MOODLE_URL": strings.Replace(f.URL(), "http://", "https://", 1), "MOODLE_TOKEN": testmoodle.Token}
	if code, _, errs := runCmd(t, []string{"check"}, loop, ""); code != 1 || !strings.Contains(errs, "private or reserved") {
		t.Errorf("private site: %d %s", code, errs)
	}
	if !strings.Contains(out, "Allow writes") {
		t.Errorf("no plugin write hint: %s", out)
	}
	f.Offer("tool_mobile_call_external_functions", false)
	f.Offer("core_calendar_get_calendar_events", false)
	code, out, _ = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "Batching:  off (slower)") ||
		!strings.Contains(out, "core_calendar_get_calendar_events") {
		t.Errorf("check without batching: %d %s", code, out)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestHTTPBindIsLocalUnlessAllowed(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token,
		"MOODLEMCP_HTTP_TOKEN": strings.Repeat("b", 32)}
	for _, addr := range []string{"0.0.0.0:0", "[::]:0", ":0", "192.0.2.1:0", "example.org:0"} {
		code, _, errs := runCmd(t, []string{"--allow-private-site", "--http", addr}, e, "")
		if code != 2 || !strings.Contains(errs, "--allow-remote") {
			t.Errorf("%s: %d %s", addr, code, errs)
		}
	}
	e["MOODLEMCP_HTTP_TOKEN"] = strings.Repeat("b", 31)
	if code, _, errs := runCmd(t, []string{"--allow-private-site", "--http", "127.0.0.1:0"}, e, ""); code != 2 || !strings.Contains(errs, "at least 32 characters") {
		t.Errorf("short bearer: %d %s", code, errs)
	}
}

func TestAllowedHosts(t *testing.T) {
	t.Parallel()
	for addr, want := range map[string][]string{
		"127.0.0.1:8765": {"127.0.0.1", "localhost", "::1"},
		"localhost:8765": {"localhost", "127.0.0.1", "::1"},
		"[::1]:8765":     {"::1", "localhost", "127.0.0.1"},
		"192.0.2.1:8765": {"192.0.2.1", "localhost", "127.0.0.1", "::1"},
		"0.0.0.0:8765":   nil,
		":8765":          nil,
		"[::]:8765":      nil,
	} {
		got := allowedHosts(addr)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}
