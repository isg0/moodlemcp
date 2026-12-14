// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The keyring is the operating system's credential store, reached through
// its own command-line tool (no Go dependency):
//
//   - Linux and the BSDs: the Secret Service (GNOME Keyring, KWallet) with
//     secret-tool from libsecret. The token goes to "secret-tool store" on
//     stdin and comes back on the stdout of "secret-tool lookup".
//   - macOS: the login Keychain with /usr/bin/security. Storing runs
//     "security -i" and writes the command (with the token) to its stdin,
//     so the token is never an argument other programs see in the process
//     list; "find-generic-password -w" prints it back.
//   - Windows: not supported. cmdkey stores credentials but cannot read
//     them back, and reading one needs the Win32 CredRead call or the WinRT
//     PasswordVault, neither reachable from the standard library or a
//     stock command without compiling code at run time. Use the token file
//     (moodlemcp token set --store file) or MOODLE_TOKEN there.
//
// An entry belongs to one site: its attributes are service "moodlemcp" and
// the site's base URL. The token never passes through a program's
// arguments; the tool runs with this process's environment minus the
// variables that hold tokens.

// keyringService is the service attribute of every entry.
const keyringService = "moodlemcp"

// keyringTimeout bounds one call of the keyring tool (an unlock dialog
// may wait for the user).
const keyringTimeout = 60 * time.Second

// maxKeyringOut caps what the keyring tool may print.
const maxKeyringOut = 4096

// keyringKind is the keyring tool.
type keyringKind int

const (
	secretTool keyringKind = iota + 1
	macSecurity
)

// keyring is the OS credential store of this system.
type keyring struct {
	kind keyringKind
	tool string // absolute path of the tool
}

// Fixed errors of the keyring.
var (
	errKeyringWindows = errors.New("the keyring is not supported on Windows: use a token file (moodlemcp token set --store file) or MOODLE_TOKEN")
	errKeyringMissing = errors.New("no keyring tool found: install secret-tool (libsecret; Debian and Ubuntu: libsecret-tools) or use a token file (--store file)")
	errKeyringFailed  = errors.New("the keyring tool failed: is the keyring unlocked and its service running? Or use a token file (--store file)")
	errKeyringCheck   = errors.New("the keyring did not give the stored token back: it was not saved; use a token file (--store file)")
	errKeyringShape   = errors.New("the token holds characters the macOS keyring command cannot take: use a token file (--store file)")
)

// findKeyring finds the keyring tool of goos on the search path (the PATH
// of the run's environment, so a test sees its stand-in only).
func findKeyring(goos, path string) (*keyring, error) {
	switch goos {
	case "windows":
		return nil, errKeyringWindows
	case "darwin":
		if p := lookPath("security", path); p != "" {
			return &keyring{kind: macSecurity, tool: p}, nil
		}
		return nil, errKeyringMissing
	}
	if p := lookPath("secret-tool", path); p != "" {
		return &keyring{kind: secretTool, tool: p}, nil
	}
	return nil, errKeyringMissing
}

// lookPath finds an executable on a search path, or "".
func lookPath(name, path string) string {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" || !filepath.IsAbs(dir) {
			continue // the current directory is never searched
		}
		p := filepath.Join(dir, name)
		st, err := os.Stat(p) //nolint:gosec // a directory of the user's own PATH
		if err == nil && st.Mode().IsRegular() && st.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// String names the keyring for the user.
func (k *keyring) String() string {
	if k.kind == macSecurity {
		return "the macOS Keychain (security)"
	}
	return "the Secret Service keyring (secret-tool)"
}

// childEnv is this process's environment without the variables that hold
// tokens: the keyring tool needs the session (D-Bus, HOME), nothing more.
func childEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "MOODLE_TOKEN", "MOODLEMCP_HTTP_TOKEN", "MOODLEMCP_GITLAB_TOKEN":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// run runs the keyring tool with stdin and returns its stdout (capped),
// its exit code and whether it ran at all. Its stderr is dropped: it is
// never shown.
func (k *keyring) run(ctx context.Context, stdin string, args ...string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, keyringTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.tool, args...) //nolint:gosec // a fixed tool found on the user's PATH, fixed arguments
	cmd.Env = childEnv()
	cmd.Stdin = strings.NewReader(stdin)
	var out capped
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return out.Bytes(), ee.ExitCode(), nil
	}
	if err != nil {
		return nil, -1, errKeyringFailed
	}
	return out.Bytes(), 0, nil
}

// capped keeps the first maxKeyringOut+1 bytes written to it. The buffer
// is a field, not embedded: an embedded bytes.Buffer's ReadFrom would let
// io.Copy pass the cap by.
type capped struct{ buf bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := maxKeyringOut + 1 - c.buf.Len(); room > 0 {
		_, _ = c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// Bytes is what was kept.
func (c *capped) Bytes() []byte { return c.buf.Bytes() }

// macNotFound is the exit code of security when no entry matches.
const macNotFound = 44

// get reads the site's token: found false when there is none.
func (k *keyring) get(ctx context.Context, site string) (string, bool, error) {
	var out []byte
	var code int
	var err error
	if k.kind == macSecurity {
		out, code, err = k.run(ctx, "", "find-generic-password", "-s", keyringService, "-a", site, "-w")
		if code == macNotFound {
			return "", false, nil
		}
	} else {
		out, code, err = k.run(ctx, "", "lookup", "service", keyringService, "site", site)
		// secret-tool lookup exits 1 and prints nothing when no entry
		// matches; a broken keyring exits 1 too, with a message on
		// stderr, and is taken as no entry.
		if code == 1 && len(bytes.TrimSpace(out)) == 0 {
			return "", false, nil
		}
	}
	if err != nil {
		return "", false, err
	}
	if code != 0 || len(out) > maxKeyringOut {
		return "", false, errKeyringFailed
	}
	tok := strings.TrimSpace(string(out))
	if tok == "" {
		return "", false, nil
	}
	return tok, true, nil
}

// reMacToken is what "security -i" takes as one word without quoting.
var reMacToken = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// set stores the site's token (replacing one) and reads it back.
func (k *keyring) set(ctx context.Context, site, tok string) error {
	var code int
	var err error
	if k.kind == macSecurity {
		if !reMacToken.MatchString(tok) || strings.ContainsAny(site, " \t\r\n\"'\\") {
			return errKeyringShape
		}
		// security -i reads commands from stdin, one per line, words split
		// at spaces: the token never reaches the argument list.
		cmd := "add-generic-password -U -s " + keyringService + " -a " + site + " -w " + tok + "\n"
		_, code, err = k.run(ctx, cmd, "-i")
	} else {
		_, code, err = k.run(ctx, tok, "store", "--label=moodlemcp: Moodle token for "+site, "service", keyringService, "site", site)
	}
	if err != nil {
		return err
	}
	if code != 0 {
		return errKeyringFailed
	}
	back, found, err := k.get(ctx, site)
	if err != nil || !found || back != tok {
		return errKeyringCheck
	}
	return nil
}

// del removes the site's token: found false when there was none.
func (k *keyring) del(ctx context.Context, site string) (bool, error) {
	if _, found, err := k.get(ctx, site); err != nil || !found {
		return false, err
	}
	var code int
	var err error
	if k.kind == macSecurity {
		_, code, err = k.run(ctx, "", "delete-generic-password", "-s", keyringService, "-a", site)
	} else {
		_, code, err = k.run(ctx, "", "clear", "service", keyringService, "site", site)
	}
	if err != nil {
		return true, err
	}
	if code != 0 {
		return true, errKeyringFailed
	}
	if _, still, err := k.get(ctx, site); err != nil || still {
		return true, errKeyringFailed
	}
	return true, nil
}
