// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// startLog builds the app from args (with a token file and an empty
// config file of the test's own) and returns what it logged.
func startLog(t *testing.T, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok := tokenFile(t, dir, 0o600)
	e := envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"})
	c, err := loadConfig(t.Context(), append([]string{"--config", cfgPath, "--token-file", tok}, args...), e, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	if _, err := newApp(t.Context(), c, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), testmoodle.Token) {
		t.Fatal("the log holds the token")
	}
	return logs.String()
}

// The start warns only where a warning applies: the data folder note
// only when a data folder is set and the server runs over HTTP (where it
// is not used), and the token file permission note only on Windows. A
// warning in every log teaches users to skip the one that matters.
func TestStartWarnsOnlyWhereItApplies(t *testing.T) {
	t.Parallel()
	const dataNote = "the data folder is not used in HTTP mode"
	const winNote = "on Windows the token file's permissions and owner are not checked"
	data := t.TempDir()
	stdio := startLog(t, "--data-dir", data)
	if strings.Contains(stdio, dataNote) {
		t.Errorf("stdio with a data folder: %s", stdio)
	}
	if got := strings.Contains(stdio, winNote); got != (runtime.GOOS == "windows") {
		t.Errorf("token file note on %s: %v", runtime.GOOS, got)
	}
	if logs := startLog(t, "--http", "127.0.0.1:0"); strings.Contains(logs, dataNote) {
		t.Errorf("HTTP without a data folder: %s", logs)
	}
	if logs := startLog(t, "--http", "127.0.0.1:0", "--data-dir", data); !strings.Contains(logs, dataNote) {
		t.Errorf("HTTP with a data folder: %s", logs)
	}
}

// Saving settings logs "saved settings" only when a setting was written:
// a start whose settings are in the file already must not claim to have
// changed the user's config file.
func TestRememberLogsOnlyWhatItSaved(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"dataDir":"/data"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	a := &app{cfg: &config{cfgPath: path}, log: slog.New(slog.NewTextHandler(&logs, nil))}
	a.remember(t.Context(), setting{"dataDir", "/data"})
	if strings.Contains(logs.String(), "saved settings") {
		t.Errorf("nothing new: %s", logs.String())
	}
	a.remember(t.Context(), setting{"dataDir", "/other"})
	if !strings.Contains(logs.String(), "saved settings") {
		t.Errorf("a new data folder: %s", logs.String())
	}
}

// A bad account name names the plugin's Account setting only when
// moodlemcp runs from the Claude Code plugin (CLAUDE_PLUGIN_ROOT): a
// user who started it by hand must not be sent to a plugin setting.
func TestAccountErrorNamesThePluginSettingOnlyInThePlugin(t *testing.T) {
	t.Parallel()
	bad := map[string]string{"MOODLEMCP_ACCOUNT": "Bad Name"}
	if _, err := loadConfig(t.Context(), nil, envOf(bad), io.Discard); err == nil || strings.Contains(err.Error(), pluginAccount) {
		t.Errorf("by hand: %v", err)
	}
	bad["CLAUDE_PLUGIN_ROOT"] = "/plugin"
	if _, err := loadConfig(t.Context(), nil, envOf(bad), io.Discard); err == nil || !strings.Contains(err.Error(), pluginAccount) {
		t.Errorf("in the plugin: %v", err)
	}
}
