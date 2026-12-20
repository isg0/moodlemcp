// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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
// An entry belongs to one site and one account: its attributes are the
// service, "moodlemcp" or "moodlemcp/<account>" (svc), and the site's base
// URL. The token never passes through a program's
// arguments; the tool runs with this process's environment minus the
// variables that hold tokens.

// keyringService is the service attribute of the default account's
// entries; a named account's add "/<name>" (svc).
const keyringService = "moodlemcp"

// keyringTimeout bounds one call of the keyring tool in a command the
// user runs (check, login, token): an unlock dialog may wait for the
// user.
const keyringTimeout = 60 * time.Second

// keyringStartTimeout bounds the keyring at the start of the server: an
// MCP client gives a server about half a minute to start, so a dialog
// nobody sees must not hold the start longer; the error then says what
// to do (newApp).
const keyringStartTimeout = 20 * time.Second

// keyringWaitDelay bounds the wait for the tool's output after it was
// stopped (a child it started may still hold the pipe).
const keyringWaitDelay = time.Second

// systemToolDir is where the system's own tools live: the keyring tools
// and the desktop's (desktop). macOS's security is only taken from there;
// secret-tool from there first, then from the PATH (the BSDs and Nix keep
// it elsewhere). On Windows it is System32. The tests point it at
// nothing, so they never reach a real keyring, browser or registry.
var systemToolDir = defaultSystemToolDir(runtime.GOOS)

// defaultSystemToolDir is the system tool directory of goos.
func defaultSystemToolDir(goos string) string {
	if goos == "windows" {
		return `C:\Windows\System32`
	}
	return "/usr/bin"
}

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
	// account is the login the entries belong to ("" the default one):
	// a named account's entries have a service of their own (svc).
	account string
}

// svc is the service attribute of the keyring's entries: keyringService
// for the default account, keyringService/<name> for a named one. A
// lookup by service and site so never finds another account's token.
func (k *keyring) svc() string {
	if k.account == "" {
		return keyringService
	}
	return keyringService + "/" + k.account
}

// Fixed errors of the keyring.
var (
	errKeyringWindows = errors.New("the keyring is not supported on Windows: use a token file (moodlemcp token set --store file) or MOODLE_TOKEN")
	errKeyringMissing = errors.New("no keyring tool found: install secret-tool (libsecret; Debian and Ubuntu: libsecret-tools) or use a token file (--store file)")
	errKeyringFailed  = errors.New("the keyring tool failed: is the keyring unlocked and its service running? Or use a token file (--store file)")
	// errKeyringLocked is a keyring tool that ran but could not read the
	// keyring: not the same as "no token".
	errKeyringLocked = errors.New("the keyring could not be read: it may be locked, or its service is not running; unlock it (log in to the desktop session) and try again, or use a token file (moodlemcp token set --store file)")
	// errKeyringTimeout is a keyring tool that did not answer in time.
	errKeyringTimeout = errors.New("the keyring did not answer in time: an unlock dialog may be waiting; unlock the keyring and try again, or use a token file (moodlemcp token set --store file)")
	// errKeyringNoSession is a Linux or BSD run without a session bus,
	// where secret-tool cannot reach a keyring: the keyring is skipped.
	errKeyringNoSession = errors.New("no desktop session (no D-Bus session bus), so the keyring is skipped: use a token file (moodlemcp token set --store file) or MOODLE_TOKEN")
	errKeyringCheck     = errors.New("the keyring did not give the stored token back: it was not saved; use a token file (--store file)")
	errKeyringShape     = errors.New("the token holds characters the macOS keyring command cannot take: use a token file (--store file)")
)

// findKeyring finds the keyring tool of goos: macOS's security in the
// system directory sys only, secret-tool in sys first, then on the search
// path (the PATH of the run's environment, so a test sees its stand-in
// only).
func findKeyring(goos, sys, path string) (*keyring, error) {
	switch goos {
	case "windows":
		return nil, errKeyringWindows
	case "darwin":
		if p := lookPath("security", sys); p != "" {
			return &keyring{kind: macSecurity, tool: p}, nil
		}
		return nil, errKeyringMissing
	}
	for _, dirs := range []string{sys, path} {
		if p := lookPath("secret-tool", dirs); p != "" {
			return &keyring{kind: secretTool, tool: p}, nil
		}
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
		case "MOODLE_TOKEN", "MOODLEMCP_HTTP_TOKEN", "MOODLEMCP_GITHUB_TOKEN":
			continue
		}
		out = append(out, kv)
	}
	return out
}

// ran is what one run of the keyring tool gave: its stdout (capped), its
// exit code, and whether it wrote to stderr. The stderr text is kept
// (capped) only for sites, which reads entry attributes from it; it is
// never shown.
type ran struct {
	out     []byte
	code    int
	stderr  bool
	errText []byte
}

// run runs the keyring tool with stdin. The error is a fixed one when the
// tool did not run or did not end in time.
func (k *keyring) run(ctx context.Context, stdin string, args ...string) (ran, error) {
	ctx, cancel := context.WithTimeout(ctx, keyringTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, k.tool, args...) //nolint:gosec // a fixed system tool, fixed arguments
	cmd.Env = childEnv()
	cmd.Stdin = strings.NewReader(stdin)
	cmd.WaitDelay = keyringWaitDelay
	var out, errOut capped
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return ran{code: -1}, errKeyringTimeout
	case ctx.Err() != nil:
		return ran{code: -1}, errCanceled
	}
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		return ran{out: out.Bytes(), code: ee.ExitCode(), stderr: errOut.buf.Len() > 0, errText: errOut.Bytes()}, nil
	}
	if err != nil {
		return ran{code: -1}, errKeyringFailed
	}
	return ran{out: out.Bytes(), stderr: errOut.buf.Len() > 0, errText: errOut.Bytes()}, nil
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
	var r ran
	var err error
	if k.kind == macSecurity {
		r, err = k.run(ctx, "", "find-generic-password", "-s", k.svc(), "-a", site, "-w")
		if err == nil && r.code == macNotFound {
			return "", false, nil
		}
	} else {
		r, err = k.run(ctx, "", "lookup", "service", k.svc(), "site", site)
		// secret-tool lookup exits 1 and prints nothing when no entry
		// matches. A keyring it cannot read (locked, no service) exits 1
		// too, but with a message on stderr: that is not "no entry". A
		// closed unlock prompt may end the same silent way, which nothing
		// here can tell apart: the "no token" error names the keyring and
		// says to unlock it (tokenWithSource).
		if err == nil && r.code == 1 && len(bytes.TrimSpace(r.out)) == 0 {
			if r.stderr {
				return "", false, errKeyringLocked
			}
			return "", false, nil
		}
	}
	if err != nil {
		return "", false, err
	}
	if r.code != 0 || len(r.out) > maxKeyringOut {
		return "", false, errKeyringFailed
	}
	tok := strings.TrimSpace(string(r.out))
	if tok == "" {
		return "", false, nil
	}
	return tok, true, nil
}

// labelNote names a named account in the entry's label.
func (k *keyring) labelNote() string {
	if k.account == "" {
		return ""
	}
	return " (account " + k.account + ")"
}

// reMacToken is what "security -i" takes as one word without quoting.
var reMacToken = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// set stores the site's token (replacing one) and reads it back.
func (k *keyring) set(ctx context.Context, site, tok string) error {
	var r ran
	var err error
	if k.kind == macSecurity {
		if !reMacToken.MatchString(tok) || strings.ContainsAny(site, " \t\r\n\"'\\") {
			return errKeyringShape
		}
		// security -i reads commands from stdin, one per line, words split
		// at spaces: the token never reaches the argument list.
		cmd := "add-generic-password -U -s " + k.svc() + " -a " + site + " -w " + tok + "\n"
		r, err = k.run(ctx, cmd, "-i")
	} else {
		r, err = k.run(ctx, tok, "store", "--label=moodlemcp: Moodle token for "+site+k.labelNote(), "service", k.svc(), "site", site)
	}
	if err != nil {
		return err
	}
	if r.code != 0 {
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
	var r ran
	var err error
	if k.kind == macSecurity {
		r, err = k.run(ctx, "", "delete-generic-password", "-s", k.svc(), "-a", site)
	} else {
		r, err = k.run(ctx, "", "clear", "service", k.svc(), "site", site)
	}
	if err != nil {
		return true, err
	}
	if r.code != 0 {
		return true, errKeyringFailed
	}
	if _, still, err := k.get(ctx, site); err != nil || still {
		return true, errKeyringFailed
	}
	return true, nil
}
