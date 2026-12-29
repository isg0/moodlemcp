// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// The token stores "moodlemcp token" and "moodlemcp login" write to.
const (
	storeKeyring = "keyring"
	storeFile    = "file"
	storeAll     = "all"
)

// errCanceled ends a prompt that was interrupted.
var errCanceled = errors.New("canceled")

// commandError is a command's error and its exit code.
type commandError struct {
	code int
	err  error
}

func (e *commandError) Error() string { return e.err.Error() }

// usageErr is a command-line error (exit 2).
func usageErr(format string, a ...any) error {
	return &commandError{code: 2, err: fmt.Errorf(format, a...)}
}

// exitCode prints err and returns its exit code (0 for nil).
func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, errCanceled) {
		_, _ = fmt.Fprintln(stderr, "\nmoodlemcp: canceled")
		return 130
	}
	if ce, ok := errors.AsType[*commandError](err); ok {
		_, _ = fmt.Fprintln(stderr, "moodlemcp:", ce.err)
		return ce.code
	}
	_, _ = fmt.Fprintln(stderr, "moodlemcp:", err)
	return 1
}

// loginFlags are the flags only login has.
type loginFlags struct {
	username *string
	browser  *bool
	noOpen   *bool
	paste    *bool
}

// storeConfig reads the settings of a token command (the serve flags
// plus --store and --force, and login's --username and --browser).
func storeConfig(ctx context.Context, args []string, getenv env, store *string, lf *loginFlags) (*config, error) {
	var force bool
	cfg, err := loadConfigWith(ctx, args, getenv, func(fs *flag.FlagSet) {
		fs.StringVar(store, "store", "", "where the token goes: keyring or file (default: the keyring when this system has one, else the default token file)")
		fs.BoolVar(&force, "force", false, "token set and login: replace a token file that holds the token of another Moodle site")
		if lf != nil {
			fs.StringVar(lf.username, "username", "", "login: your Moodle user name (default: asked)")
			fs.BoolVar(lf.browser, "browser", false, "login: sign in on Moodle's page in your browser, as the Moodle app does (for single sign-on), and paste the link it shows")
			fs.BoolVar(lf.noOpen, "no-open", false, "login --browser: only print the sign-in address, do not open the browser")
			fs.BoolVar(lf.paste, "paste", false, "login --browser: take only the pasted link; register no moodlemcp:// link handler and wait for no click")
		}
	})
	if err != nil {
		if perr, ok := errors.AsType[*parseError](err); ok {
			return nil, usageErr("%v (run \"moodlemcp help\")", perr.err)
		}
		return nil, &commandError{code: 2, err: err}
	}
	cfg.force = force
	return cfg, nil
}

// tokenCommand is "moodlemcp token set|status|delete".
func tokenCommand(ctx context.Context, args []string, getenv env, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return exitCode(usageErr("token needs set, status or delete (run \"moodlemcp help\")"), stderr)
	}
	sub, args := args[0], args[1:]
	var store string
	cfg, err := storeConfig(ctx, args, getenv, &store, nil)
	if err != nil {
		return exitCode(err, stderr)
	}
	switch sub {
	case "set":
		err = tokenSet(ctx, cfg, store, stdin, stdout, stderr)
	case "status":
		err = tokenStatus(ctx, cfg, stdout)
	case "delete":
		err = tokenDelete(ctx, cfg, store, stdout)
	default:
		err = usageErr("token needs set, status or delete (run \"moodlemcp help\")")
	}
	return exitCode(err, stderr)
}

// target is where a token command writes: the keyring or a token file.
// bind is the site a token file is for, written on its second line ("" on
// a delete of a token file the user names, which is removed whatever
// site it names).
type target struct {
	kr   *keyring
	site string
	file string
	bind string
}

func (t target) String() string {
	if t.kr != nil {
		return t.kr.String() + ", entry for " + t.site
	}
	return "the token file " + t.file
}

// source is the label tokenWithSource gives a token from this target.
func (t target) source(c *config) string {
	if t.kr != nil {
		return srcKeyring
	}
	if c.TokenFile != "" {
		return c.tokenFileFrom
	}
	return srcDefaultFile
}

// otherSiteError: the token file holds another site's token, and set,
// login and moodle_login do not replace it without --force.
type otherSiteError struct{ file string }

func (e *otherSiteError) Error() string {
	return "the token file " + e.file + " holds the token of another Moodle site; pass --force to replace it, or keep this site's token in a file of its own with --token-file"
}

// targets resolves --store: keyring, file, all (delete only) or "".
// set and login never replace a token file of another site without
// --force (keep).
// set without --store: the keyring when it is there and can be read,
// else the token file (the note says why). delete without --store, or
// with all: the keyring and the default token file; a token file the
// user names is removed only with --store file (the note says so). The
// keyring is tried before anything is asked, so login never asks for a
// password it cannot store.
func targets(ctx context.Context, c *config, store string, forDelete bool) ([]target, string, error) {
	named := expandHome(c.TokenFile)
	kr, krErr := c.keyring()
	site := c.siteKey()
	if site == "" && krErr == nil {
		krErr = errors.New("the keyring needs the Moodle site: pass --site or set MOODLE_URL")
	}
	krT := target{kr: kr, site: site}
	// The default token file, bound to the site; "" when there is none.
	def := target{file: c.defaultTokenPath(), bind: site}
	if site == "" {
		def.file = ""
	}
	usable := func() error {
		if krErr != nil {
			return krErr
		}
		_, _, err := kr.get(ctx, site)
		return err
	}
	// olderEntry is the entry an older moodlemcp stored under the site as
	// typed (olderSiteKey), when there is one: delete removes it too.
	olderEntry := func() []target {
		if old := c.olderSiteKey(); old != "" && forDelete {
			if _, found, err := kr.get(ctx, old); err == nil && found {
				return []target{{kr: kr, site: old}}
			}
		}
		return nil
	}
	// keep refuses to replace a token file that holds the token of
	// another site, unless --force: that site would lose its token
	// without a word.
	keep := func(t target) ([]target, string, error) {
		if !c.force && otherSite(c, t.file) {
			return nil, "", &otherSiteError{file: t.file}
		}
		return []target{t}, "", nil
	}
	switch store {
	case storeKeyring:
		if err := usable(); err != nil {
			return nil, "", err
		}
		return append([]target{krT}, olderEntry()...), "", nil
	case storeFile:
		if named != "" {
			t := target{file: named}
			if !forDelete {
				t.bind = site
			}
			return keep(t)
		}
		if c.defaultTokenPath() == "" {
			return nil, "", errors.New("no user config directory for the default token file: pass --token-file")
		}
		if def.file == "" {
			return nil, "", errors.New("the default token file needs the Moodle site it is for: pass --site or set MOODLE_URL")
		}
		if forDelete {
			return []target{def}, "", nil
		}
		return keep(def)
	case "":
		if forDelete {
			break
		}
		fileT := def
		if named != "" {
			fileT = target{file: named, bind: site}
		}
		err := usable()
		switch {
		case err == nil:
			return []target{krT}, "", nil
		case errors.Is(err, errCanceled):
			return nil, "", err
		case fileT.file == "":
			return nil, "", err
		case krErr == nil:
			if _, _, kerr := keep(fileT); kerr != nil {
				return nil, "", kerr
			}
			return []target{fileT}, "Note: " + err.Error() + "\nThe token goes to " + fileT.String() + " instead.", nil
		}
		return keep(fileT)
	case storeAll:
		if !forDelete {
			return nil, "", usageErr("--store takes keyring or file")
		}
	default:
		if forDelete {
			return nil, "", usageErr("--store takes keyring, file or all")
		}
		return nil, "", usageErr("--store takes keyring or file")
	}
	// delete without --store, or --store all.
	var out []target
	if krErr == nil {
		out = append(out, krT)
		out = append(out, olderEntry()...)
	}
	if def.file != "" {
		out = append(out, def)
	}
	note := ""
	if named != "" {
		note = "Note: the token file " + named + " that you named is left in place; remove it with --store file."
	}
	if len(out) == 0 {
		return nil, "", krErr
	}
	return out, note, nil
}

// tokenSet reads a token from stdin (without echo on a terminal) and
// stores it.
func tokenSet(ctx context.Context, cfg *config, store string, stdin io.Reader, stdout, stderr io.Writer) error {
	ts, note, err := targets(ctx, cfg, store, false)
	if err != nil {
		return err
	}
	if note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	tok, err := readSecret(ctx, bufio.NewReader(stdin), stdin, "Moodle token (Moodle: profile, Preferences, Security keys; not shown): ", stderr)
	if err != nil {
		return err
	}
	tok, err = checkToken(tok)
	if err != nil {
		return err
	}
	return save(ctx, cfg, ts[0], tok, false, stdout)
}

// save stores a token in t and says where; a note follows when another
// source comes first. signedIn: the token came from a sign-in at the site
// (rememberTokenSite).
func save(ctx context.Context, cfg *config, t target, tok string, signedIn bool, stdout io.Writer) error {
	if t.kr != nil {
		if err := t.kr.set(ctx, t.site, tok); err != nil {
			return err
		}
	} else if err := writeTokenFile(t.file, tok, t.bind); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Saved the token in %s.\n", t)
	switch wrote, err := rememberTokenSite(ctx, cfg, signedIn); {
	case err != nil:
		_, _ = fmt.Fprintf(stdout, "Note: the site is not saved (%v): name it with --site, MOODLE_URL or the plugin's site setting.\n", err)
	case wrote:
		_, _ = fmt.Fprintf(stdout, "Saved the site in %s, so moodlemcp and the plugin need no site setting.\n", cfg.lastSitePath())
	}
	if _, used, err := cfg.tokenWithSource(ctx); err == nil && used != t.source(cfg) {
		_, _ = fmt.Fprintf(stdout, "Note: %s is set and comes first; moodlemcp uses that token until you remove it.\n", used)
	}
	return nil
}

// tokenDelete removes the token from the keyring and the default token
// file (see targets). A store that fails does not stop the others; its
// error comes at the end.
func tokenDelete(ctx context.Context, cfg *config, store string, stdout io.Writer) error {
	ts, note, err := targets(ctx, cfg, store, true)
	if err != nil {
		return err
	}
	var failed []error
	for _, t := range ts {
		found := false
		switch {
		case t.kr != nil:
			if found, err = t.kr.del(ctx, t.site); err != nil {
				failed = append(failed, err)
				continue
			}
		case t.bind != "" && otherSite(cfg, t.file):
			_, _ = fmt.Fprintf(stdout, "Left %s in place: it holds the token of another Moodle site.\n", t)
			continue
		default:
			switch err := os.Remove(t.file); {
			case err == nil:
				found = true
			case !absent(err):
				failed = append(failed, fmt.Errorf("cannot remove the token file %s", t.file))
				continue
			}
		}
		if found {
			_, _ = fmt.Fprintf(stdout, "Removed the token from %s.\n", t)
		} else {
			_, _ = fmt.Fprintf(stdout, "There is no token in %s.\n", t)
		}
	}
	if note != "" {
		_, _ = fmt.Fprintln(stdout, note)
	}
	if slices.Contains(cfg.tokenGiven, srcEnv) {
		_, _ = fmt.Fprintln(stdout, "Note: MOODLE_TOKEN is still set in the environment; unset it yourself.")
	}
	return errors.Join(failed...)
}

// otherSite tells whether the default token file at p holds the token
// of another site, which a delete for this site leaves alone.
func otherSite(cfg *config, p string) bool {
	_, site, err := readTokenFile(p)
	return err == nil && site != "" && !sameSite(site, cfg.siteKey())
}

// tokenStatus lists every source and the one in use, never a token.
func tokenStatus(ctx context.Context, cfg *config, stdout io.Writer) error {
	_, used, err := cfg.tokenWithSource(ctx)
	inUse := used
	if err != nil {
		inUse = "none (" + err.Error() + ")"
	}
	w := func(label, state string) { _, _ = fmt.Fprintf(stdout, "  %-30s %s\n", label, state) }
	_, _ = fmt.Fprintf(stdout, "Site:      %s\nIn use:    %s\nSources, the first that holds a token wins:\n", cfg.siteKey(), inUse)
	fileState := func(from string) string {
		switch {
		case !slices.Contains(cfg.tokenGiven, from):
			return "not set"
		case cfg.tokenFileFrom != from:
			return "set, but " + cfg.tokenFileFrom + " comes first"
		case cfg.tokenValue != "":
			return "set, but " + srcEnv + " comes first"
		}
		p := expandHome(cfg.TokenFile)
		if _, err := cfg.tokenFromFile(); err != nil {
			return err.Error()
		}
		return p + ": holds a token"
	}
	w(srcFlagFile, fileState(srcFlagFile))
	env := "not set"
	switch {
	case cfg.tokenValue != "":
		env = "set"
	case slices.Contains(cfg.tokenGiven, srcEnv):
		env = "set, but " + srcFlagFile + " comes first"
	}
	w(srcEnv, env)
	w(srcEnvFile, fileState(srcEnvFile))
	w(srcConfigFile, fileState(srcConfigFile))
	kr, krErr := cfg.keyring()
	switch site := cfg.siteKey(); {
	case krErr != nil:
		w(srcKeyring, krErr.Error())
	case site == "":
		w(srcKeyring, "no valid site to look up")
	default:
		_, found, err := cfg.keyringToken(ctx, kr)
		switch {
		case err != nil:
			w(srcKeyring, kr.String()+": "+err.Error())
		case found:
			w(srcKeyring, kr.String()+": holds a token for "+site)
		default:
			w(srcKeyring, kr.String()+": no token for "+site)
		}
	}
	if p := cfg.defaultTokenPath(); p != "" {
		state := p + ": none"
		if _, err := os.Stat(p); !absent(err) { //nolint:gosec // the account's default token file; checkAccount allows no path characters
			if _, err := cfg.defaultFileToken(p); err != nil {
				state = err.Error()
			} else {
				state = p + ": holds a token"
			}
		}
		w(srcDefaultFile, state)
	}
	return nil
}

// readSecret prompts on stderr and reads one line from r; on a terminal
// (in, when it is one) the typing is not shown. ctx ends the wait, and so
// do a hang-up and Ctrl+\ (SIGHUP, SIGQUIT): the terminal is set back as
// it was (stty -g) on every way out.
func readSecret(ctx context.Context, r *bufio.Reader, in io.Reader, prompt string, stderr io.Writer) (string, error) {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGHUP, syscall.SIGQUIT)
	defer stop()
	_, _ = fmt.Fprint(stderr, prompt)
	restore := func() {}
	if f, ok := terminal(in); ok {
		if runtime.GOOS == "windows" {
			_, _ = fmt.Fprint(stderr, "\n(Windows: the typing shows on the screen; moodlemcp cannot hide it without extra code) ")
		} else if stty := sttyPath(); stty != "" {
			// A signal may end ctx while stty runs: the state is set
			// back whenever it was read, whether -echo finished or not.
			bg := context.WithoutCancel(ctx)
			saved, err := runStty(bg, stty, f, "-g")
			if state := strings.TrimSpace(saved); err == nil && state != "" && !strings.ContainsAny(state, " \t\n") {
				restore = func() { _, _ = runStty(bg, stty, f, state) }
				_, _ = runStty(bg, stty, f, "-echo")
			}
		}
	}
	line, err := readLine(ctx, r)
	restore()
	if _, ok := terminal(in); ok {
		_, _ = fmt.Fprintln(stderr)
	}
	return line, err
}

// readLine reads one line (without its end), at most maxTokenFile bytes,
// or returns when ctx ends. A longer line is refused without being read
// to its end.
func readLine(ctx context.Context, r *bufio.Reader) (string, error) {
	type res struct {
		s   string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var line []byte
		for {
			chunk, err := r.ReadSlice('\n')
			line = append(line, chunk...)
			if len(line) > maxTokenFile+2 { // the token, \r\n
				ch <- res{err: errLineTooLong}
				return
			}
			if !errors.Is(err, bufio.ErrBufferFull) {
				ch <- res{string(line), err}
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return "", errCanceled
	case got := <-ch:
		if errors.Is(got.err, errLineTooLong) {
			return "", got.err
		}
		if got.err != nil && !errors.Is(got.err, io.EOF) {
			return "", errors.New("cannot read the input")
		}
		return strings.TrimRight(got.s, "\r\n"), nil
	}
}

// errLineTooLong is a prompt's input line longer than a token.
var errLineTooLong = errors.New("the input line is too long")

// terminal tells whether r is a terminal.
func terminal(r io.Reader) (*os.File, bool) {
	f, ok := r.(*os.File)
	if !ok {
		return nil, false
	}
	st, err := f.Stat()
	return f, err == nil && st.Mode()&os.ModeCharDevice != 0
}

// sttyDirs are where the system's stty lives; it is never taken from the
// PATH.
var sttyDirs = []string{"/bin", "/usr/bin"}

// sttyPath is the system's stty, or "" (Unix only).
func sttyPath() string {
	for _, d := range sttyDirs {
		if p := lookPath("stty", d); p != "" {
			return p
		}
	}
	return ""
}

// sttyCmd is stty with arg on the terminal tty: the process's environment
// without the variables that hold tokens (childEnv), its stdout captured.
func sttyCmd(ctx context.Context, stty string, tty *os.File, arg string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, stty, arg) //nolint:gosec // the system's stty, a fixed or saved setting
	cmd.Env = childEnv()
	cmd.Stdin = tty
	return cmd
}

// runStty runs stty with arg on tty and returns what it printed.
func runStty(ctx context.Context, stty string, tty *os.File, arg string) (string, error) {
	out, err := sttyCmd(ctx, stty, tty, arg).Output()
	return string(out), err
}
