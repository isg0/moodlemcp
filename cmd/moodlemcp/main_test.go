// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

func envOf(m map[string]string) env {
	return func(k string) string { return m[k] }
}

// isolate points the user config dir at an empty temp dir.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	return dir
}

func tokenFile(t *testing.T, dir string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, "moodle.token")
	if err := os.WriteFile(p, []byte(testmoodle.Token+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func runCmd(t *testing.T, args []string, e map[string]string, stdin string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(t.Context(), args, envOf(e), strings.NewReader(stdin), &out, &errb)
	all := out.String() + errb.String()
	if strings.Contains(all, testmoodle.Token) {
		t.Fatalf("the output holds the token: %s", all)
	}
	return code, out.String(), errb.String()
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestVersionAndHelp(t *testing.T) {
	isolate(t)
	if code, out, _ := runCmd(t, []string{"version"}, nil, ""); code != 0 || !strings.HasPrefix(out, "moodlemcp ") {
		t.Errorf("version: %d %q", code, out)
	}
	if code, out, _ := runCmd(t, []string{"help"}, nil, ""); code != 0 || !strings.Contains(out, "check") {
		t.Errorf("help: %d", code)
	}
	if code, _, _ := runCmd(t, []string{"serve", "-h"}, nil, ""); code != 0 {
		t.Errorf("-h: %d", code)
	}
	if code, _, errs := runCmd(t, []string{"bogus"}, nil, ""); code != 2 || !strings.Contains(errs, "unknown command") {
		t.Errorf("bogus: %d", code)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCheck(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 0 {
		t.Fatalf("check: %d %s", code, errs)
	}
	for _, want := range []string{"Fake Moodle", "Sam Student", strconv.Itoa(len(testmoodle.AllFunctions())) + " available", "Writes:    off"} {
		if !strings.Contains(out, want) {
			t.Errorf("check output lacks %q:\n%s", want, out)
		}
	}
	code, _, errs = runCmd(t, []string{"check", "--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": "wrong-token-000"}, "")
	if code != 1 || !strings.Contains(errs, "refused the token") {
		t.Errorf("bad token: %d %s", code, errs)
	}
	// Without --allow-private-site a local address is refused.
	code, _, errs = runCmd(t, []string{"check"}, e, "")
	if code == 0 {
		t.Errorf("private site allowed: %s", errs)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestConfigPrecedence(t *testing.T) {
	dir := isolate(t)
	tf := tokenFile(t, dir, 0o600)
	cfgDir := filepath.Join(dir, "moodlemcp")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	write := func(s string) {
		if err := os.WriteFile(cfgPath, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"site":"https://file.example.org","tokenFile":"` + filepath.ToSlash(tf) + `","allowWrite":true,"courses":[12],"ratePerMinute":5}`)
	c, err := loadConfig([]string{"--config", cfgPath}, envOf(nil), io.Discard)
	if err != nil || c.Site != "https://file.example.org" || !c.AllowWrite || c.RatePerMinute != 5 || len(c.Courses) != 1 {
		t.Fatalf("file: %+v %v", c, err)
	}
	if tok, err := c.token(); err != nil || tok != testmoodle.Token {
		t.Fatalf("token file: %v", err)
	}
	c, _ = loadConfig([]string{"--config", cfgPath}, envOf(map[string]string{"MOODLE_URL": "https://env.example.org", "MOODLE_TOKEN": "envtoken-123456"}), io.Discard)
	if c.Site != "https://env.example.org" {
		t.Errorf("env over file: %s", c.Site)
	}
	if tok, _ := c.token(); tok != "envtoken-123456" {
		t.Error("MOODLE_TOKEN does not win over the file's tokenFile")
	}
	c, _ = loadConfig([]string{"--config", cfgPath, "--site", "https://flag.example.org", "--allow-write=false", "--courses", "1, 2", "--token-file", tf},
		envOf(map[string]string{"MOODLE_URL": "https://env.example.org", "MOODLE_TOKEN": "envtoken-123456"}), io.Discard)
	if c.Site != "https://flag.example.org" || c.AllowWrite || len(c.Courses) != 2 {
		t.Errorf("flags over env: %+v", c)
	}
	if tok, _ := c.token(); tok != testmoodle.Token {
		t.Error("--token-file does not win over MOODLE_TOKEN")
	}
	if strings.Contains(c.String()+c.GoString(), "token-") {
		t.Error("config prints a token")
	}
	// The default path is used without --config.
	c, err = loadConfig(nil, envOf(nil), io.Discard)
	if runtime.GOOS == "linux" && (err != nil || c.Site != "https://file.example.org") {
		t.Errorf("default config path: %v %v", c, err)
	}
	write(`{"site":"https://x.example.org","token":"abcdefgh123"}`)
	if _, err := loadConfig([]string{"--config", cfgPath}, envOf(nil), io.Discard); err == nil || !strings.Contains(err.Error(), "must not hold a token") || strings.Contains(err.Error(), "abcdefgh123") {
		t.Errorf("token in config: %v", err)
	}
	write(`{"site":"https://x.example.org","unknown":1}`)
	if _, err := loadConfig([]string{"--config", cfgPath}, envOf(nil), io.Discard); err == nil {
		t.Error("unknown key accepted")
	}
	write(`[1]`)
	if _, err := loadConfig([]string{"--config", cfgPath}, envOf(nil), io.Discard); err == nil {
		t.Error("non-object accepted")
	}
	if _, err := loadConfig([]string{"--config", filepath.Join(dir, "none.json")}, envOf(nil), io.Discard); err == nil {
		t.Error("a missing explicit config is ignored")
	}
	write(`{}`)
	if _, err := loadConfig([]string{"--config", cfgPath}, envOf(nil), io.Discard); err == nil || !strings.Contains(err.Error(), "no Moodle site") {
		t.Errorf("no site: %v", err)
	}
	for _, bad := range [][]string{{"--courses", "x"}, {"--courses", "-3"}, {"extra"}, {"--nope"}} {
		if _, err := loadConfig(append([]string{"--config", cfgPath}, bad...), envOf(nil), io.Discard); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestTokenFileChecks(t *testing.T) {
	dir := isolate(t)
	if runtime.GOOS != "windows" {
		tf := tokenFile(t, dir, 0o644)
		c := &config{TokenFile: tf}
		if _, err := c.token(); err == nil || !strings.Contains(err.Error(), "chmod 600") {
			t.Errorf("group-readable token file: %v", err)
		}
	}
	c := &config{TokenFile: filepath.Join(dir, "missing")}
	if _, err := c.token(); err == nil {
		t.Error("missing file")
	}
	c = &config{TokenFile: dir}
	if _, err := c.token(); err == nil {
		t.Error("directory as token file")
	}
	c = &config{}
	if _, err := c.token(); err == nil || !strings.Contains(err.Error(), "MOODLE_TOKEN") {
		t.Errorf("no token: %v", err)
	}
	for _, bad := range []string{"", "short", "with space inside", strings.Repeat("x", 300)} {
		if _, err := checkToken(bad); err == nil {
			t.Errorf("token %q accepted", bad)
		}
	}
	big := filepath.Join(dir, "big")
	_ = os.WriteFile(big, bytes.Repeat([]byte("x"), 5000), 0o600)
	if _, err := (&config{TokenFile: big}).token(); err == nil {
		t.Error("huge token file")
	}
	home, _ := os.UserHomeDir()
	if got := expandHome("~" + string(os.PathSeparator) + "t"); got != filepath.Join(home, "t") {
		t.Errorf("expandHome: %s", got)
	}
	c = &config{LogLevel: "debug"}
	if c.logLevel().String() != "DEBUG" || (&config{LogLevel: "warn"}).logLevel().String() != "WARN" ||
		(&config{LogLevel: "error"}).logLevel().String() != "ERROR" || (&config{}).logLevel().String() != "INFO" {
		t.Error("log levels")
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeStdioInProcess(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var errb bytes.Buffer
	done := make(chan int)
	go func() {
		done <- run(t.Context(), []string{"--allow-private-site", "--log-level", "debug"}, envOf(e), inR, outW, &errb)
		_ = outW.Close()
	}()
	line := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"moodle_list_functions","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}` + "\n"
	if _, err := io.WriteString(inW, line); err != nil {
		t.Fatal(err)
	}
	out, err := bufio.NewReader(outR).ReadString('\n')
	if err != nil || !strings.Contains(out, "Fake Moodle") {
		t.Fatalf("stdio: %v %s", err, out)
	}
	_ = inW.Close()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
	if strings.Contains(errb.String()+out, testmoodle.Token) {
		t.Error("token in output")
	}
	if code, _, errs := runCmd(t, []string{"--allow-private-site"}, map[string]string{"MOODLE_URL": f.URL()}, ""); code != 2 || !strings.Contains(errs, "no Moodle token") {
		t.Errorf("no token: %d %s", code, errs)
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestServeHTTP(t *testing.T) {
	isolate(t)
	f := testmoodle.New(t)
	addr := freePort(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	if code, _, errs := runCmd(t, []string{"--allow-private-site", "--http", addr}, e, ""); code != 2 || !strings.Contains(errs, "MOODLEMCP_HTTP_TOKEN") {
		t.Fatalf("no bearer: %d %s", code, errs)
	}
	e["MOODLEMCP_HTTP_TOKEN"] = "http-bearer-0123456789abcdef-0123456789"
	if code, _, _ := runCmd(t, []string{"--allow-private-site", "--http", "nonsense"}, e, ""); code != 2 {
		t.Error("bad address accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	var errb bytes.Buffer
	done := make(chan int)
	go func() {
		done <- run(ctx, []string{"--allow-private-site", "--http", addr}, envOf(e), strings.NewReader(""), io.Discard, &errb)
	}()
	var res *http.Response
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`
	for range 50 {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/mcp", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+e["MOODLEMCP_HTTP_TOKEN"])
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", "tools/list")
		var err error
		if res, err = http.DefaultClient.Do(req); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if res == nil {
		t.Fatal("server did not come up")
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "moodle_list_functions") {
		t.Errorf("tools/list over HTTP: %d %s", res.StatusCode, b)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
	if strings.Contains(errb.String(), testmoodle.Token) || strings.Contains(errb.String(), e["MOODLEMCP_HTTP_TOKEN"]) {
		t.Error("the logs hold a token")
	}
}

// TestBuiltBinaryOverStdio builds the command and talks to it over stdio
// as an MCP client would: once on 2026-07-28 and once with the
// initialize handshake of 2025-06-18.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestBuiltBinaryOverStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	// Build with the real environment (module cache), then isolate.
	bin := filepath.Join(t.TempDir(), "moodlemcp")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".") //nolint:gosec // test: builds the command under test
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	dir := isolate(t)
	f := testmoodle.New(t)
	tf := tokenFile(t, dir, 0o600)
	for _, tc := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"2026-07-28", []string{
			`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"moodle_my_courses","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"t","version":"1"}}}}`,
		}, []string{`"supportedVersions"`, "Algorithms and Data Structures"}},
		{"2025-06-18", []string{
			`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`,
			`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
			`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"moodle_list_functions","arguments":{}}}`,
		}, []string{`"protocolVersion":"2025-06-18"`, "Fake Moodle"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "--site", f.URL(), "--token-file", tf, "--allow-private-site") //nolint:gosec // test: runs the binary it built
			cmd.Env = []string{"HOME=" + dir, "XDG_CONFIG_HOME=" + dir}
			stdin, _ := cmd.StdinPipe()
			stdout, _ := cmd.StdoutPipe()
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			r := bufio.NewReader(stdout)
			var got []string
			for _, line := range tc.lines {
				if _, err := io.WriteString(stdin, line+"\n"); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(line, `"id"`) {
					continue
				}
				resp, err := r.ReadString('\n')
				if err != nil {
					t.Fatalf("read: %v (stderr %s)", err, stderr.String())
				}
				var m map[string]any
				if json.Unmarshal([]byte(resp), &m) != nil || m["result"] == nil {
					t.Fatalf("answer: %s", resp)
				}
				got = append(got, resp)
			}
			_ = stdin.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("exit: %v (stderr %s)", err, stderr.String())
			}
			all := strings.Join(got, "") + stderr.String()
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("missing %s in %s", w, all)
				}
			}
			if strings.Contains(all, testmoodle.Token) {
				t.Error("the binary printed the token")
			}
		})
	}
}
