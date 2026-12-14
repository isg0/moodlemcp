// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

func TestSettingsAreValidated(t *testing.T) {
	isolate(t)
	site := map[string]string{"MOODLE_URL": "https://moodle.example.org"}
	for _, args := range [][]string{{"--rate", "0"}, {"--rate", "-5"}, {"--log-level", "verbose"}, {"--log-level", "warning"}} {
		if _, err := loadConfig(args, envOf(site), io.Discard); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	if c, err := loadConfig([]string{"--log-level", "DEBUG", "--rate", "1"}, envOf(site), io.Discard); err != nil || c.RatePerMinute != 1 {
		t.Errorf("good settings refused: %v", err)
	}
	for _, v := range []string{"ture", "yes please", "2"} {
		e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLEMCP_ALLOW_WRITE": v}
		if _, err := loadConfig(nil, envOf(e), io.Discard); err == nil || !strings.Contains(err.Error(), "MOODLEMCP_ALLOW_WRITE") {
			t.Errorf("MOODLEMCP_ALLOW_WRITE=%q: %v", v, err)
		}
	}
	for v, want := range map[string]bool{"true": true, "TRUE": true, "1": true, "false": false, "0": false, "": false, " false ": false} {
		e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLEMCP_ALLOW_WRITE": v}
		if c, err := loadConfig(nil, envOf(e), io.Discard); err != nil || c.AllowWrite != want {
			t.Errorf("MOODLEMCP_ALLOW_WRITE=%q: %v %v", v, c, err)
		}
	}
}

func TestConfigFileSettingsAreValidated(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "c.json")
	for _, body := range []string{
		`{"site":"https://x.example.org","ratePerMinute":0}`,
		`{"site":"https://x.example.org","ratePerMinute":-1}`,
		`{"site":"https://x.example.org","logLevel":"loud"}`,
	} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		if _, err := loadConfig([]string{"--config", path}, envOf(nil), io.Discard); err == nil {
			t.Errorf("%s accepted", body)
		}
	}
	missing := filepath.Join(dir, "nope", "config.json")
	_, err := loadConfig([]string{"--config", missing}, envOf(nil), io.Discard)
	if err == nil || err.Error() != "the config file "+missing+" does not exist (--config)" {
		t.Errorf("missing config: %v", err)
	}
}

func TestStartupErrorsNameThePluginSetting(t *testing.T) {
	isolate(t)
	_, _, errs := runCmd(t, []string{"check"}, nil, "")
	if !strings.Contains(errs, "(plugin: the Moodle site URL setting)") {
		t.Errorf("no site: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, map[string]string{"MOODLE_URL": "https://moodle.example.org"}, "")
	if !strings.Contains(errs, "(plugin: the Moodle token setting)") {
		t.Errorf("no token: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN": "short"}, "")
	if !strings.Contains(errs, "(plugin: the Moodle token setting)") {
		t.Errorf("bad token: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN_FILE": "/does/not/exist"}, "")
	if !strings.Contains(errs, "(plugin: the Moodle token file setting)") {
		t.Errorf("bad token file: %s", errs)
	}
	_, _, errs = runCmd(t, []string{"check"}, map[string]string{"MOODLE_URL": "ftp://moodle.example.org", "MOODLE_TOKEN": testmoodle.Token}, "")
	if !strings.Contains(errs, "(plugin: the Moodle site URL setting)") {
		t.Errorf("bad site: %s", errs)
	}
}

func TestOneHelpScreen(t *testing.T) {
	isolate(t)
	code, help, _ := runCmd(t, []string{"help"}, nil, "")
	if code != 0 {
		t.Fatalf("help: %d", code)
	}
	for _, want := range []string{"serve", "check", "version", "-site", "-courses", "-allow-write", "MOODLE_URL", "MOODLE_TOKEN",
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
}

func TestCheckReport(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "Batching:  on\n") || strings.Contains(out, "Missing") {
		t.Errorf("check: %d %s %s", code, out, errs)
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
