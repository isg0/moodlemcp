// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"strings"
	"testing"
)

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestMaxOutputFlag(t *testing.T) {
	isolate(t)
	site := envOf(map[string]string{"MOODLE_URL": "https://moodle.example.org"})
	for _, v := range []string{"9999", "0", "-1", "lots"} {
		if _, err := loadConfig([]string{"--max-output", v}, site, io.Discard); err == nil || !strings.Contains(err.Error(), "max-output") {
			t.Errorf("--max-output %s: %v", v, err)
		}
	}
	c, err := loadConfig([]string{"--max-output", "120000"}, site, io.Discard)
	if err != nil || c.MaxOutput != 120_000 {
		t.Fatalf("--max-output 120000: %v", err)
	}
	if c, _ := loadConfig(nil, site, io.Discard); c.MaxOutput != 0 {
		t.Errorf("default max output %d, want 0 (the registry's default)", c.MaxOutput)
	}
}
