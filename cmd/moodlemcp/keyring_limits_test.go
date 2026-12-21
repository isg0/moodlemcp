// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// searchStandIn is a secret-tool whose search writes exactly errText to
// stderr, as secret-tool writes the entries' attributes there.
func searchStandIn(t *testing.T, errText string) *keyring {
	t.Helper()
	p := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(p, []byte(errText), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := writeStandIn(t, "secret-tool", "cat '"+p+"' >&2\n")
	return &keyring{kind: secretTool, tool: filepath.Join(dir, "secret-tool")}
}

// padTo pads text with comment lines to exactly n bytes.
func padTo(t *testing.T, text string, n int) string {
	t.Helper()
	if len(text)+2 > n {
		t.Fatalf("%d bytes do not fit in %d", len(text), n)
	}
	return text + "#" + strings.Repeat("x", n-len(text)-2) + "\n"
}

// The site search reads an attribute listing of exactly the size cap and
// refuses one byte more: a keyring whose listing just fits still names
// its site, so the user need not set it by hand, while a longer one is
// "too many entries" rather than a guess from a cut listing.
func TestKeyringSitesSizeCap(t *testing.T) {
	t.Parallel()
	const line = "attribute.service = moodlemcp\nattribute.site = https://moodle.example.org\n"
	k := searchStandIn(t, padTo(t, line, maxKeyringOut))
	sites, err := k.sites(t.Context())
	if err != nil || !slices.Equal(sites, []string{"https://moodle.example.org"}) {
		t.Errorf("a listing of exactly %d bytes: %v %v", maxKeyringOut, sites, err)
	}
	k = searchStandIn(t, padTo(t, line, maxKeyringOut+1))
	if sites, err := k.sites(t.Context()); !errors.Is(err, errKeyringMany) || sites != nil {
		t.Errorf("a listing of %d bytes: %v %v", maxKeyringOut+1, sites, err)
	}
}

// The keyring's time limits: a command the user runs waits a minute for
// an unlock dialog, and the server's start waits 20 seconds, inside the
// half minute an MCP client gives a server to start. A limit of zero
// would fail every keyring call at once, and a start limit above the
// client's would let a hidden dialog get the server killed without the
// error that says what to do.
func TestKeyringTimeouts(t *testing.T) {
	t.Parallel()
	if keyringTimeout != 60*time.Second {
		t.Errorf("keyringTimeout = %v, want 1m", keyringTimeout)
	}
	if keyringStartTimeout != 20*time.Second {
		t.Errorf("keyringStartTimeout = %v, want 20s", keyringStartTimeout)
	}
}
