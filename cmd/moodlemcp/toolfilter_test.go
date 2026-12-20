// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// offered is the names of the tools the app's policy offers.
func offered(t *testing.T, args []string, e map[string]string) []string {
	t.Helper()
	c, err := loadConfig(t.Context(), args, envOf(e), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(t.Context(), c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tl := range a.reg.AllowedContext(t.Context(), a.pol) {
		out = append(out, tl.Name)
	}
	return out
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestToolsAndDenyToolsPickTheOfferedTools(t *testing.T) {
	isolate(t)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN": "token-12345678"}
	all := offered(t, nil, e)
	if !slices.Contains(all, tools.ToolDue) || slices.Contains(all, tools.ToolSubmit) {
		t.Fatalf("default list: %v", all)
	}
	got := offered(t, []string{"--tools", "moodle_due, discovery"}, e)
	want := []string{tools.ToolDue, tools.ToolListFunctions, tools.ToolDescribe, tools.ToolCallReadOnly}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("--tools moodle_due,discovery: %v", got)
	}
	// Deny wins over allow, and groups work in both.
	got = offered(t, []string{"--tools", "read", "--deny-tools", "moodle_due,teach", "--deny-tools", "moodle_overview"}, e)
	if slices.Contains(got, tools.ToolDue) || slices.Contains(got, tools.ToolOverview) || slices.Contains(got, tools.ToolListFunctions) ||
		!slices.Contains(got, tools.ToolMyCourses) {
		t.Errorf("--tools read --deny-tools: %v", got)
	}
	for _, tl := range got {
		if tl == tools.ToolGradingQ || tl == tools.ToolSubmissions {
			t.Errorf("a denied teach tool is offered: %s", tl)
		}
	}
	// Naming a write tool does not turn writes on: --allow-write still does.
	if got := offered(t, []string{"--tools", "write"}, e); len(got) != 0 {
		t.Errorf("write tools without --allow-write: %v", got)
	}
	if got := offered(t, []string{"--tools", "write", "--allow-write"}, e); !slices.Contains(got, tools.ToolSubmit) || slices.Contains(got, tools.ToolDue) {
		t.Errorf("write tools with --allow-write: %v", got)
	}
	// The environment, then the config file.
	env := map[string]string{"MOODLE_URL": e["MOODLE_URL"], "MOODLE_TOKEN": e["MOODLE_TOKEN"], "MOODLEMCP_DENY_TOOLS": "moodle_call_readonly"}
	if got := offered(t, nil, env); slices.Contains(got, tools.ToolCallReadOnly) || !slices.Contains(got, tools.ToolDue) {
		t.Errorf("MOODLEMCP_DENY_TOOLS: %v", got)
	}
	env = map[string]string{"MOODLE_URL": e["MOODLE_URL"], "MOODLE_TOKEN": e["MOODLE_TOKEN"], "MOODLEMCP_TOOLS": "moodle_due"}
	if got := offered(t, nil, env); !slices.Equal(got, []string{tools.ToolDue}) {
		t.Errorf("MOODLEMCP_TOOLS: %v", got)
	}
	path := filepath.Join(t.TempDir(), "c.json")
	if err := os.WriteFile(path, []byte(`{"site":"https://moodle.example.org","tools":["moodle_due","moodle_overview"],"denyTools":["moodle_overview"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := offered(t, []string{"--config", path}, map[string]string{"MOODLE_TOKEN": e["MOODLE_TOKEN"]}); !slices.Equal(got, []string{tools.ToolDue}) {
		t.Errorf("config tools/denyTools: %v", got)
	}
	// The flag replaces the environment's list.
	if got := offered(t, []string{"--tools", "moodle_overview"}, env); !slices.Equal(got, []string{tools.ToolOverview}) {
		t.Errorf("flag over env: %v", got)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestToolsNamesAreChecked(t *testing.T) {
	dir := isolate(t)
	e := map[string]string{"MOODLE_URL": "https://moodle.example.org", "MOODLE_TOKEN": "token-12345678"}
	for _, args := range [][]string{{"--tools", "moodle_nope"}, {"--deny-tools", "reads"}, {"--tools", ""}, {"--tools", " , "}} {
		code, _, errs := runCmd(t, append([]string{"check"}, args...), e, "")
		if code != 2 || !strings.Contains(errs, "moodlemcp tools") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
	env := map[string]string{"MOODLE_URL": e["MOODLE_URL"], "MOODLE_TOKEN": e["MOODLE_TOKEN"], "MOODLEMCP_TOOLS": "moodle_nope"}
	if code, _, errs := runCmd(t, []string{"check"}, env, ""); code != 2 || !strings.Contains(errs, "MOODLEMCP_TOOLS") {
		t.Errorf("env: %d %s", code, errs)
	}
	env["CLAUDE_PLUGIN_ROOT"] = "/plugin"
	if code, _, errs := runCmd(t, []string{"check"}, env, ""); code != 2 || !strings.Contains(errs, "(plugin: the Tools setting)") {
		t.Errorf("plugin: %d %s", code, errs)
	}
	path := filepath.Join(dir, "c.json")
	for _, body := range []string{`{"site":"https://x.example.org","tools":[]}`, `{"site":"https://x.example.org","denyTools":"moodle_due"}`} {
		_ = os.WriteFile(path, []byte(body), 0o600)
		if _, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard); err == nil {
			t.Errorf("%s accepted", body)
		}
	}
}

// moodlemcp tools lists every tool with its group, without a site.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestToolsCommandListsNamesAndGroups(t *testing.T) {
	isolate(t)
	code, out, errs := runCmd(t, []string{"tools"}, nil, "")
	if code != 0 {
		t.Fatalf("tools: %d %s", code, errs)
	}
	for _, want := range []string{"read       moodle_due", "write      moodle_submit_assignment", "discovery  moodle_list_functions", "teach      moodle_grading_queue", "local      moodle_download"} {
		if !strings.Contains(out, want) {
			t.Errorf("tools output lacks %q:\n%s", want, out)
		}
	}
}
