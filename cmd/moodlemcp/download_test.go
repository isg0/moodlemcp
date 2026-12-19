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
	"github.com/isg0/moodlemcp/tools"
)

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDataDirSetting(t *testing.T) {
	dir := isolate(t)
	cfgPath := filepath.Join(dir, "c.json")
	if err := os.WriteFile(cfgPath, []byte(`{"site":"https://x.example.org","dataDir":"/from/file"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig(t.Context(), []string{"--config", cfgPath}, envOf(nil), io.Discard)
	if err != nil || c.DataDir != "/from/file" {
		t.Fatalf("config file: %v %v", c, err)
	}
	c, _ = loadConfig(t.Context(), []string{"--config", cfgPath}, envOf(map[string]string{"MOODLEMCP_DATA_DIR": "/from/env"}), io.Discard)
	if c.DataDir != "/from/env" {
		t.Errorf("the environment wins over the file: %q", c.DataDir)
	}
	c, _ = loadConfig(t.Context(), []string{"--config", cfgPath, "--data-dir", "/from/flag"}, envOf(map[string]string{"MOODLEMCP_DATA_DIR": "/from/env"}), io.Discard)
	if c.DataDir != "/from/flag" {
		t.Errorf("the flag wins: %q", c.DataDir)
	}
	if err := os.WriteFile(cfgPath, []byte(`{"site":"https://x.example.org","dataDir":3}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(t.Context(), []string{"--config", cfgPath}, envOf(nil), io.Discard); err == nil || !strings.Contains(err.Error(), `"dataDir" must be a text`) {
		t.Errorf("dataDir of the wrong type: %v", err)
	}
}

// appFor builds the app for the fake with the given settings.
func appFor(t *testing.T, f *testmoodle.Fake, args ...string) (*app, error) {
	t.Helper()
	e := envOf(map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token})
	cfg, err := loadConfig(t.Context(), append([]string{"--allow-private-site"}, args...), e, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return newApp(t.Context(), cfg, slog.New(slog.DiscardHandler))
}

func offers(a *app, name string) bool {
	if a == nil {
		return false
	}
	for _, tl := range a.reg.Allowed(a.pol) {
		if tl.Name == name {
			return true
		}
	}
	return false
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDataDirOffersTheDownloadOverStdioOnly(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	// Over stdio the tool is offered without a data folder: the user
	// approves each folder in the client.
	a, err := appFor(t, f)
	if err != nil || !offers(a, tools.ToolDownload) {
		t.Fatalf("no data folder over stdio: %v, offered %v", err, offers(a, tools.ToolDownload))
	}
	if a, err = appFor(t, f, "--deny-tools", "local"); err != nil || offers(a, tools.ToolDownload) {
		t.Fatalf("--deny-tools local: %v, offered %v", err, offers(a, tools.ToolDownload))
	}
	if a, err = appFor(t, f, "--http", "127.0.0.1:0"); err != nil || offers(a, tools.ToolDownload) {
		t.Fatalf("HTTP without a data folder: %v, offered %v", err, offers(a, tools.ToolDownload))
	}
	if a, err = appFor(t, f, "--data-dir", dir); err != nil || !offers(a, tools.ToolDownload) {
		t.Fatalf("a data folder over stdio: %v", err)
	}
	if offers(a, tools.ToolSaveSubmission) {
		t.Error("the data folder turned writes on")
	}
	if a, err = appFor(t, f, "--data-dir", dir, "--http", "127.0.0.1:0"); err != nil || offers(a, tools.ToolDownload) {
		t.Errorf("HTTP mode must never offer the download: %v", err)
	}
	if _, err = appFor(t, f, "--data-dir", filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "--data-dir") {
		t.Errorf("a missing data folder: %v", err)
	}
	// The name is known for --deny-tools even without a data folder.
	if _, err = appFor(t, f, "--deny-tools", "moodle_download,local"); err != nil {
		t.Errorf("deny the download: %v", err)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDownloadCommand(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	f.AddFile(testmoodle.CourseAlgo, 960, "Blatt 1.pdf", "application/pdf", []byte("sheet one"))
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	to := filepath.Join(dir, "uni")
	if err := os.Mkdir(to, 0o750); err != nil {
		t.Fatal(err)
	}
	saved := filepath.Join(to, "ALGO", "00 General", "Blatt 1.pdf")
	code, out, errs := runCmd(t, []string{"download", "--allow-private-site", "--to", to, "--course", "12", "--dry-run"}, e, "")
	if code != 0 || !strings.Contains(out, "new") || !strings.Contains(out, "ALGO/00 General/Blatt 1.pdf") || !strings.Contains(out, "dry run") {
		t.Fatalf("dry run: %d\n%s\n%s", code, out, errs)
	}
	if _, err := os.Stat(saved); !os.IsNotExist(err) {
		t.Fatal("a dry run wrote a file")
	}
	code, out, errs = runCmd(t, []string{"download", "--allow-private-site", "--to", to, "--course", "12", "--kinds", "sheet"}, e, "")
	if code != 0 || !strings.Contains(out, "1 new") {
		t.Fatalf("download: %d\n%s\n%s", code, out, errs)
	}
	if b, err := os.ReadFile(saved); err != nil || string(b) != "sheet one" { //nolint:gosec // the test's own temporary folder
		t.Fatalf("saved %q %v", b, err)
	}
	if !strings.Contains(out, "moodle.invalid") {
		t.Errorf("links of another site are listed: %s", out)
	}
	code, out, _ = runCmd(t, []string{"download", "--allow-private-site", "--to", to, "--course", "12", "--kinds", "sheet"}, e, "")
	if code != 0 || !strings.Contains(out, "1 unchanged") {
		t.Errorf("again: %d\n%s", code, out)
	}
	// Without --to and without a data folder there is nowhere to save.
	if code, _, errs := runCmd(t, []string{"download", "--allow-private-site", "--course", "12"}, e, ""); code != 2 || !strings.Contains(errs, "--to") {
		t.Errorf("no folder: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"download", "--allow-private-site", "--to", to, "--kinds", "notes"}, e, ""); code != 1 || errs == "" {
		t.Errorf("a bad kind: %d %s", code, errs)
	}
	// The data folder's own download folder without --to.
	code, out, _ = runCmd(t, []string{"download", "--allow-private-site", "--data-dir", to, "--course", "12", "--kinds", "sheet"}, e, "")
	if _, err := os.Stat(filepath.Join(to, "downloads", "ALGO", "00 General", "Blatt 1.pdf")); code != 0 || err != nil {
		t.Errorf("--data-dir: %d %v\n%s", code, err, out)
	}
}

func TestToolsListsTheLocalGroup(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	if listTools(&b) != 0 || !strings.Contains(b.String(), "local      moodle_download") {
		t.Errorf("tools:\n%s", b.String())
	}
}

func TestPrintDownload(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"folder":"downloads","planOnly":true,"totals":{"kept-local-edit":1,"failed":1},"bytes":{"planned":10,"written":0},
		"files":[{"path":"downloads/A/a.pdf","status":"kept-local-edit","savedAs":"downloads/A/a (moodle 2026-12-01).pdf","reason":"changed here"},
		{"path":"downloads/A/b.pdf","status":"failed","reason":"too long"}],"links":[{"name":"Video","url":"https://video.example/x"}],
		"errors":["A contents: refused"],"note":"Over the limits.","markdown":{"written":2,"unchanged":3,"skipped":1},
		"markdownSkipped":[{"path":"downloads/A/c.pdf","reason":"the file is damaged"}]}`)
	var out, errs strings.Builder
	if code := printDownload(&out, &errs, raw, "/data"); code != 1 {
		t.Errorf("a failed file exits with %d", code)
	}
	for _, want := range []string{"-> downloads/A/a (moodle 2026-12-01).pdf (changed here)", "(too long)", "link             Video https://video.example/x",
		"1 kept-local-edit, 1 failed (nothing fetched) in " + filepath.Join("/data", "downloads"), "Over the limits.",
		"markdown-skipped downloads/A/c.pdf (the file is damaged)", "Markdown files: 2 written, 3 unchanged, 1 skipped"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if !strings.Contains(errs.String(), "A contents: refused") {
		t.Errorf("errors: %s", errs.String())
	}
	if code := printDownload(&out, &errs, []byte("not json"), "/data"); code != 1 {
		t.Error("a broken answer")
	}
	out.Reset()
	if code := printDownload(&out, &errs, []byte(`{"folder":".","totals":{}}`), "/data"); code != 0 || !strings.Contains(out.String(), "nothing to save (0.0 MB written)") {
		t.Errorf("empty: %d %s", code, out.String())
	}
}

func TestDownloadFlagsToArguments(t *testing.T) {
	t.Parallel()
	d := downloadFlags{term: "all", termFrom: "2026-10-01", termTo: "2027-03-31", semester: "WS26", teacher: "Prof", subject: "logic",
		kinds: "sheet,,solution", sections: " 1 , week 2", due: "week", since: "2026-12-01", into: "x", course: 12, dryRun: true, full: true,
		noMarkdown: true}
	want := `{"courseId":12,"detail":"full","dryRun":true,"due":"week","into":"x","kinds":["sheet","solution"],"markdown":false,"sections":["1","week 2"],` +
		`"semester":"WS26","since":"2026-12-01","subject":"logic","teacher":"Prof","term":"all","termFrom":"2026-10-01","termTo":"2027-03-31"}`
	if got := string(d.args()); got != want {
		t.Errorf("args\n%s\nwant\n%s", got, want)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestDownloadCommandErrors(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	if code, out, _ := runCmd(t, []string{"download", "--help"}, e, ""); code != 0 || !strings.Contains(out, "download") {
		t.Errorf("help: %d", code)
	}
	if code, _, errs := runCmd(t, []string{"download", "--bogus"}, e, ""); code != 2 || !strings.Contains(errs, "moodlemcp help") {
		t.Errorf("a bad flag: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"download", "--allow-private-site", "--to", filepath.Join(dir, "none")}, e, ""); code != 2 || !strings.Contains(errs, "does not exist") {
		t.Errorf("a missing folder: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"download", "--allow-private-site", "--to", dir, "--deny-tools", "local"}, e, ""); code != 2 || !strings.Contains(errs, "not offered") {
		t.Errorf("denied: %d %s", code, errs)
	}
	if code, _, errs := runCmd(t, []string{"download", "--to", dir}, map[string]string{}, ""); code != 2 || errs == "" {
		t.Errorf("no site: %d %s", code, errs)
	}
}
