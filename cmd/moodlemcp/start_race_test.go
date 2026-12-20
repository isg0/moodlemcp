// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// A sign-in may set the site in the config while the start still asks
// the site in the background: the two must not share it (the race
// detector fails this test when they do).
func TestStartSavesTheSiteWithoutSharingTheConfig(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--allow-private-site", "--config", cfgPath, "--token-file", tokenFile(t, dir, 0o600), "--site", f.URL()}
	c, err := loadConfig(t.Context(), args, envOf(nil), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(t.Context(), c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	a.rememberStart(t.Context())
	a.cfg.Site = "https://changed.example.org"
	a.bg.Wait()
	raw, err := os.ReadFile(cfgPath) //nolint:gosec // the test's own file
	if err != nil || !strings.Contains(string(raw), f.URL()) {
		t.Errorf("the site the start had is not saved: %v %s", err, raw)
	}
}
