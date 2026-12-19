// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// standIn is a stand-in keyring tool on a PATH of its own: it keeps the
// entries in files under its directory and logs its arguments and
// environment, so a test checks that the token never passes through
// either. The real keyring is never touched.
type standIn struct {
	dir, store, argv, env string
}

// secretToolScript stands in for libsecret's secret-tool: store reads the
// secret from stdin, lookup prints it (exit 1 when there is none), clear
// empties the entry.
//
//nolint:gosec // a stand-in script, no credential
const secretToolScript = `#!/bin/sh
printf '%s\n' "$*" >> "$ARGV"
env >> "$ENVLOG"
cmd=$1; shift
key=
while [ $# -gt 0 ]; do
	case $1 in
	site) shift; key=$1 ;;
	esac
	shift
done
f="$STORE/$(printf %s "$key" | od -An -tx1 | tr -d ' \n')"
case $cmd in
store) cat > "$f"; printf '%s' "$key" > "$f.site" ;;
lookup) [ -s "$f" ] || exit 1; cat "$f" ;;
search)
	for s in "$STORE"/*.site; do
		[ -s "${s%.site}" ] || continue
		printf '[/org/freedesktop/secrets/collection/login/1]\nlabel = moodlemcp\nsecret = %s\n' "$(cat "${s%.site}")"
		printf 'attribute.service = moodlemcp\nattribute.site = %s\n' "$(cat "$s")" >&2
	done ;;
clear) : > "$f" ;;
*) exit 2 ;;
esac
`

// securityScript stands in for macOS's security: -i reads one command
// from stdin, find-generic-password -w prints the password (exit 44 when
// there is none).
const securityScript = `#!/bin/sh
printf '%s\n' "$*" >> "$ARGV"
cmd=$1; shift
if [ "$cmd" = "-i" ]; then
	read -r line
	set -- $line
	cmd=$1; shift
fi
acct=; pw=
while [ $# -gt 0 ]; do
	case $1 in
	-a) shift; acct=$1 ;;
	-w) if [ $# -gt 1 ]; then shift; pw=$1; fi ;;
	esac
	shift
done
f="$STORE/$(printf %s "$acct" | od -An -tx1 | tr -d ' \n')"
case $cmd in
add-generic-password) printf %s "$pw" > "$f" ;;
find-generic-password) [ -s "$f" ] || exit 44; cat "$f"; echo ;;
delete-generic-password) [ -s "$f" ] || exit 44; : > "$f" ;;
*) exit 2 ;;
esac
`

// newStandIn writes a stand-in tool under name with script.
func newStandIn(t *testing.T, name, script string) *standIn {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in keyring tools are shell scripts")
	}
	root := t.TempDir()
	s := &standIn{dir: filepath.Join(root, "bin"), store: filepath.Join(root, "store"),
		argv: filepath.Join(root, "argv.log"), env: filepath.Join(root, "env.log")}
	for _, d := range []string{s.dir, s.store} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	head := "#!/bin/sh\nARGV='" + s.argv + "'\nENVLOG='" + s.env + "'\nSTORE='" + s.store + "'\nexport PATH=/usr/bin:/bin\n"
	body := strings.TrimPrefix(script, "#!/bin/sh\n")
	if err := writeExecutable(filepath.Join(s.dir, name), []byte(head+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return s
}

// logs is what the stand-in saw: its arguments and environment.
func (s *standIn) logs(t *testing.T) string {
	t.Helper()
	var all strings.Builder
	for _, p := range []string{s.argv, s.env} {
		b, err := os.ReadFile(p) //nolint:gosec // the test's own log
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		all.Write(b)
	}
	return all.String()
}

func TestTokenSetStatusDeleteWithTheKeyring(t *testing.T) {
	isolate(t)
	// A token in this process's environment never reaches the keyring tool.
	t.Setenv("MOODLE_TOKEN", "process-env-token-0123")
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}

	code, out, errs := runCmd(t, []string{"token", "set", "--allow-private-site"}, e, testmoodle.Token+"\n")
	if code != 0 || !strings.Contains(out, "Secret Service") {
		t.Fatalf("token set: %d %s %s", code, out, errs)
	}
	code, out, errs = runCmd(t, []string{"token", "status", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "In use:    the keyring") {
		t.Errorf("token status: %d %s %s", code, out, errs)
	}
	code, out, errs = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "Token:     the keyring") {
		t.Errorf("check with the keyring's token: %d %s %s", code, out, errs)
	}
	code, out, errs = runCmd(t, []string{"token", "delete", "--allow-private-site"}, e, "")
	if code != 0 || !strings.Contains(out, "Removed the token") {
		t.Errorf("token delete: %d %s %s", code, out, errs)
	}
	code, _, errs = runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 2 || !strings.Contains(errs, "no Moodle token") || !strings.Contains(errs, "moodlemcp login") {
		t.Errorf("check after delete: %d %s", code, errs)
	}
	if code, out, _ := runCmd(t, []string{"token", "delete", "--allow-private-site"}, e, ""); code != 0 || !strings.Contains(out, "no token") {
		t.Errorf("second delete: %d %s", code, out)
	}
	seen := k.logs(t)
	if strings.Contains(seen, testmoodle.Token) || strings.Contains(seen, "process-env-token") {
		t.Errorf("the keyring tool saw the token in its arguments or environment:\n%s", seen)
	}
	if !strings.Contains(seen, "store") || !strings.Contains(seen, "service moodlemcp site "+f.URL()) {
		t.Errorf("the keyring tool was not asked as expected:\n%s", seen)
	}
}

// The token comes from, in order: --token-file, MOODLE_TOKEN,
// MOODLE_TOKEN_FILE, the config file's tokenFile, the keyring, the
// default token file.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSourcesInOrder(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	status := func(env map[string]string) string {
		t.Helper()
		code, out, errs := runCmd(t, []string{"token", "status", "--allow-private-site"}, env, "")
		if code != 0 {
			t.Fatalf("token status: %d %s %s", code, out, errs)
		}
		return out
	}
	if out := status(e); !strings.Contains(out, "In use:    none") {
		t.Errorf("no token anywhere: %s", out)
	}
	// The default token file.
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "file", "--allow-private-site"}, e, testmoodle.Token); code != 0 || !strings.Contains(out, filepath.Join(dir, "moodlemcp", "token")) {
		t.Fatalf("token set --store file: %d %s %s", code, out, errs)
	}
	st, err := os.Stat(filepath.Join(dir, "moodlemcp", "token"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("default token file: %v %v", st, err)
	}
	if out := status(e); !strings.Contains(out, "In use:    the default token file") {
		t.Errorf("default file: %s", out)
	}
	if code, out, _ := runCmd(t, []string{"check", "--allow-private-site"}, e, ""); code != 0 || !strings.Contains(out, "Token:     the default token file") {
		t.Errorf("check with the default file: %d %s", code, out)
	}
	// The keyring wins over the default file.
	if code, _, errs := runCmd(t, []string{"token", "set", "--allow-private-site"}, e, testmoodle.Token); code != 0 {
		t.Fatalf("token set: %s", errs)
	}
	if out := status(e); !strings.Contains(out, "In use:    the keyring") {
		t.Errorf("keyring over the default file: %s", out)
	}
	// A token file setting wins over the keyring.
	tf := tokenFile(t, t.TempDir(), 0o600)
	e2 := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "MOODLE_TOKEN_FILE": tf, "DBUS_SESSION_BUS_ADDRESS": testBus}
	if out := status(e2); !strings.Contains(out, "In use:    MOODLE_TOKEN_FILE") {
		t.Errorf("token file over the keyring: %s", out)
	}
	// MOODLE_TOKEN wins over MOODLE_TOKEN_FILE, --token-file over both.
	e2["MOODLE_TOKEN"] = "envtoken-123456"
	if out := status(e2); !strings.Contains(out, "In use:    MOODLE_TOKEN") || strings.Contains(out, "envtoken") {
		t.Errorf("MOODLE_TOKEN first: %s", out)
	}
	code, out, _ := runCmd(t, []string{"token", "status", "--allow-private-site", "--token-file", tf}, e2, "")
	if code != 0 || !strings.Contains(out, "In use:    --token-file") {
		t.Errorf("--token-file first: %s", out)
	}
	// A note when a store that was just written is not the one in use.
	code, out, _ = runCmd(t, []string{"token", "set", "--allow-private-site"}, e2, testmoodle.Token)
	if code != 0 || !strings.Contains(out, "MOODLE_TOKEN is set and comes first") {
		t.Errorf("set while MOODLE_TOKEN wins: %d %s", code, out)
	}
	// delete --store file removes the default file; all removes both.
	if code, out, _ := runCmd(t, []string{"token", "delete", "--store", "all", "--allow-private-site"}, e, ""); code != 0 || strings.Count(out, "Removed the token") != 2 {
		t.Errorf("delete all: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "moodlemcp", "token")); !os.IsNotExist(err) {
		t.Errorf("the default token file is still there: %v", err)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenSetRefusesBadInput(t *testing.T) {
	dir := isolate(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	for _, in := range []string{"", "short", "two words here"} {
		if code, _, errs := runCmd(t, []string{"token", "set"}, e, in); code != 1 || !strings.Contains(errs, "looks wrong") {
			t.Errorf("token %q: %d %s", in, code, errs)
		}
	}
	for _, args := range [][]string{{"token"}, {"token", "show"}, {"token", "set", "--store", "cloud"}, {"token", "set", "extra"}} {
		if code, _, errs := runCmd(t, args, e, testmoodle.Token); code != 2 {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
	// No keyring tool: the keyring store says what to install; without
	// --store the token goes to the default file.
	bare := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": t.TempDir()}
	if code, _, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, bare, testmoodle.Token); code != 1 || !strings.Contains(errs, "secret-tool") {
		t.Errorf("keyring without a tool: %d %s", code, errs)
	}
	if code, out, errs := runCmd(t, []string{"token", "set"}, bare, testmoodle.Token); code != 0 || !strings.Contains(out, filepath.Join(dir, "moodlemcp", "token")) {
		t.Errorf("default store without a keyring: %d %s %s", code, out, errs)
	}
	// A broken keyring tool: a fixed text, the tool's output never shown.
	broken := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeExecutable(filepath.Join(broken, "secret-tool"), []byte("#!/bin/sh\necho 'SECRET-LEAK' >&2\necho 'SECRET-LEAK'\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	be := map[string]string{"MOODLE_URL": "https://moodle.example.org", "PATH": broken, "DBUS_SESSION_BUS_ADDRESS": testBus}
	if code, out, errs := runCmd(t, []string{"token", "set", "--store", "keyring"}, be, testmoodle.Token); code != 1 || !strings.Contains(errs, "keyring tool failed") || strings.Contains(out+errs, "SECRET-LEAK") {
		t.Errorf("broken keyring: %d %s %s", code, out, errs)
	}
	if code, out, errs := runCmd(t, []string{"token", "status"}, be, ""); code != 0 || !strings.Contains(out, "keyring tool failed") || strings.Contains(out+errs, "SECRET-LEAK") {
		t.Errorf("status with a broken keyring: %d %s %s", code, out, errs)
	}
}

// The macOS backend: the token goes to "security -i" on stdin, never as
// an argument.
func TestMacKeyringTakesTheTokenOnStdin(t *testing.T) {
	t.Parallel()
	k := newStandIn(t, "security", securityScript)
	kr, err := findKeyring("darwin", k.dir, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const site = "https://moodle.example.org/sub"
	if _, found, err := kr.get(ctx, site); err != nil || found {
		t.Fatalf("empty keychain: %v %v", found, err)
	}
	if err := kr.set(ctx, site, testmoodle.Token); err != nil {
		t.Fatal(err)
	}
	if tok, found, err := kr.get(ctx, site); err != nil || !found || tok != testmoodle.Token {
		t.Errorf("get: %v %v", found, err)
	}
	if found, err := kr.del(ctx, site); err != nil || !found {
		t.Errorf("del: %v %v", found, err)
	}
	if _, found, _ := kr.get(ctx, site); found {
		t.Error("deleted entry still found")
	}
	if strings.Contains(k.logs(t), testmoodle.Token) {
		t.Errorf("the token was an argument:\n%s", k.logs(t))
	}
	if err := kr.set(ctx, site, "token with space"); err == nil {
		t.Error("a token security -i would split was taken")
	}
	if !strings.Contains(kr.String(), "Keychain") {
		t.Error(kr.String())
	}
}

func TestKeyringPerSystem(t *testing.T) {
	t.Parallel()
	if _, err := findKeyring("windows", "", ""); err == nil || !strings.Contains(err.Error(), "not supported on Windows") {
		t.Errorf("windows: %v", err)
	}
	for _, goos := range []string{"linux", "darwin", "freebsd"} {
		if _, err := findKeyring(goos, "", t.TempDir()+string(os.PathListSeparator)+"relative/bin"); err == nil {
			t.Errorf("%s: a keyring without a tool", goos)
		}
	}
}

// moodle_list_functions names the token's source in its setup part, and
// the write mode the flags chose.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestListFunctionsNamesTheTokenSource(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	if code, _, errs := runCmd(t, []string{"token", "set", "--allow-private-site"}, e, testmoodle.Token); code != 0 {
		t.Fatal(errs)
	}
	c, err := loadConfig(t.Context(), []string{"--allow-private-site", "--allow-write", "--deny-tools", "moodle_forum_post"}, envOf(e), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(t.Context(), c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ans, err := a.reg.Call(t.Context(), a.sess, a.pol, tools.ToolListFunctions, json.RawMessage(`{"filter":"site_info"}`), tools.Confirm{})
	if err != nil || ans.Err != "" {
		t.Fatalf("list_functions: %v %v", err, ans)
	}
	if strings.Contains(string(ans.Value), testmoodle.Token) {
		t.Fatal("the answer holds the token")
	}
	var v struct {
		Setup map[string]any `json:"setup"`
	}
	if err := json.Unmarshal(ans.Value, &v); err != nil {
		t.Fatal(err)
	}
	if v.Setup["credentialSource"] != srcKeyring || v.Setup["writes"] != "on: every write asks for confirmation" ||
		v.Setup["tools"] != float64(len(a.reg.Allowed(a.pol))) {
		t.Errorf("setup: %v", v.Setup)
	}
}
