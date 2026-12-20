// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// brokenTool is a keyring tool that cannot start: its interpreter does
// not exist, so exec fails before any exit code.
func brokenTool(t *testing.T) *keyring {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in keyring tools are shell scripts")
	}
	p := filepath.Join(t.TempDir(), "secret-tool")
	if err := writeExecutable(p, []byte("#!/nonexistent/interpreter\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &keyring{kind: secretTool, tool: p}
}

// An entry that holds only blanks is no token: moodlemcp must not send an
// empty token to Moodle, nor call the keyring broken.
func TestKeyringBlankEntryIsNoToken(t *testing.T) {
	t.Parallel()
	k := &keyring{kind: secretTool, tool: filepath.Join(writeStandIn(t, "secret-tool", "printf '  \\n\\t\\n'\n"), "secret-tool")}
	tok, found, err := k.get(t.Context(), "https://moodle.example.org")
	if tok != "" || found || err != nil {
		t.Errorf("a blank entry: %q %v %v", tok, found, err)
	}
}

// A keyring tool that does not start fails store and search with the fixed
// keyring error: the token given to store never shows in it, and the
// site search gives no sites rather than a guess.
func TestKeyringToolThatCannotStart(t *testing.T) {
	t.Parallel()
	k := brokenTool(t)
	err := k.set(t.Context(), "https://moodle.example.org", testmoodle.Token)
	if !errors.Is(err, errKeyringFailed) || strings.Contains(err.Error(), testmoodle.Token) {
		t.Errorf("set: %v", err)
	}
	sites, err := k.sites(t.Context())
	if !errors.Is(err, errKeyringFailed) || sites != nil {
		t.Errorf("sites: %v %v", sites, err)
	}
}

// A delete canceled while the tool clears the entry reports the entry as
// found and the cancel as the error: the caller must not tell the user the
// token is gone when it may still be there.
func TestKeyringDeleteCanceledMidway(t *testing.T) {
	t.Parallel()
	mark := filepath.Join(t.TempDir(), "clearing")
	script := `case $1 in
lookup) echo ` + testmoodle.Token + ` ;;
clear) : > '` + mark + `'; sleep 30 ;;
esac
`
	k := &keyring{kind: secretTool, tool: filepath.Join(writeStandIn(t, "secret-tool", script), "secret-tool")}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for range 500 {
			if _, err := os.Stat(mark); err == nil {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	found, err := k.del(ctx, "https://moodle.example.org")
	if !found || !errors.Is(err, errCanceled) {
		t.Errorf("a canceled delete: %v %v", found, err)
	}
}
