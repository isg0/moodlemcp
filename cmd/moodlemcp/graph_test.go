// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestGraphToolsOverStdioOnly(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	if a, err := appFor(t, f); err != nil || offers(a, tools.ToolGraphQuery) {
		t.Fatalf("no data folder: %v", err)
	}
	if a, err := appFor(t, f, "--data-dir", dir); err != nil || !offers(a, tools.ToolGraphSync) || !offers(a, tools.ToolGraphWrite) {
		t.Fatalf("a data folder over stdio: %v", err)
	}
	if a, err := appFor(t, f, "--data-dir", dir, "--http", "127.0.0.1:0"); err != nil || offers(a, tools.ToolGraphQuery) {
		t.Errorf("HTTP mode must never offer the graph: %v", err)
	}
	if a, err := appFor(t, f, "--data-dir", dir, "--deny-tools", "graph"); err != nil || offers(a, tools.ToolGraphSync) || !offers(a, tools.ToolDownload) {
		t.Errorf("deny the graph group: %v", err)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestGraphCommand(t *testing.T) {
	dir := isolate(t)
	f := testmoodle.New(t)
	e := map[string]string{"MOODLE_URL": f.URL(), "MOODLE_TOKEN": testmoodle.Token}
	code, out, errs := runCmd(t, []string{"graph", "sync", "--allow-private-site", "--data-dir", dir, "--term", "all"}, e, "")
	if code != 0 || !strings.Contains(out, "added") || !strings.Contains(out, filepath.Join(dir, "graph", "moodle.db")) {
		t.Fatalf("graph sync: %d\n%s\n%s", code, out, errs)
	}
	code, out, errs = runCmd(t, []string{"graph", "export", "--allow-private-site", "--data-dir", dir, "--format", "graphml,mermaid"}, e, "")
	if code != 0 || !strings.Contains(out, "written") {
		t.Fatalf("graph export: %d\n%s\n%s", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph", "export", "moodle.graphml")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph", "export", "obsidian")); err == nil {
		t.Error("an export of formats it was not asked for")
	}
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"graph"}, 2, "sync or export"},
		{[]string{"graph", "draw"}, 2, "sync or export"},
		{[]string{"graph", "sync", "--allow-private-site"}, 2, "data folder"},
		{[]string{"graph", "sync", "--bogus"}, 2, "moodlemcp help"},
		{[]string{"graph", "export", "--allow-private-site", "--data-dir", dir, "--format", "png"}, 1, "must be one of"},
		{[]string{"graph", "sync", "--allow-private-site", "--data-dir", dir, "--deny-tools", "graph"}, 2, "not offered"},
		{[]string{"graph", "sync", "--allow-private-site", "--data-dir", filepath.Join(dir, "none")}, 2, "does not exist"},
	} {
		if code, _, errs := runCmd(t, tc.args, e, ""); code != tc.code || !strings.Contains(errs, tc.want) {
			t.Errorf("%v: %d %s", tc.args, code, errs)
		}
	}
	if code, out, _ := runCmd(t, []string{"graph", "--help"}, e, ""); code != 0 || !strings.Contains(out, "graph sync") {
		t.Errorf("help: %d", code)
	}
}

func TestPrintGraph(t *testing.T) {
	t.Parallel()
	var out, errs strings.Builder
	if code := printGraph(&out, &errs, tools.ToolGraphSync, []byte(`{"courses":[{"courseId":1,"course":"A"},{"courseId":2,"gone":true}],`+
		`"counts":{"added":3,"seen":1,"stale":2},"outlines":{"read":1,"unchanged":0,"later":2,"failed":1},"errors":["x: refused"],"note":"later"}`), "/d"); code != 1 {
		t.Errorf("errors exit with %d", code)
	}
	for _, want := range []string{"A", "gone: course 2", "3 added, 1 seen, 2 stale", "1 read, 0 unchanged, 2 later, 1 failed", "later"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if !strings.Contains(errs.String(), "x: refused") {
		t.Errorf("errors: %s", errs.String())
	}
	out.Reset()
	if code := printGraph(&out, &errs, tools.ToolGraphExport, []byte(`{"folder":"graph/export","written":2,"unchanged":1,"removed":0,`+
		`"kept":["obsidian/course/A.md"],"paths":{"graphml":"moodle.graphml"}}`), "/d"); code != 0 ||
		!strings.Contains(out.String(), "kept (changed by you)") || !strings.Contains(out.String(), "2 written") {
		t.Errorf("export: %d %s", code, out.String())
	}
	if code := printGraph(&out, &errs, tools.ToolGraphExport, []byte(`nope`), "/d"); code != 1 {
		t.Error("a broken answer")
	}
}

func TestGraphFlagsToArguments(t *testing.T) {
	t.Parallel()
	g := graphFlags{term: "all", termFrom: "2026-10-01", termTo: "2027-03-31", semester: "WS26", teacher: "Prof", course: 12, noOutlines: true,
		format: "obsidian, ,graphml", stale: true}
	name, raw := g.args("sync")
	if want := `{"courseId":12,"outlines":false,"semester":"WS26","teacher":"Prof","term":"all","termFrom":"2026-10-01","termTo":"2027-03-31"}`; name != tools.ToolGraphSync || string(raw) != want {
		t.Errorf("sync: %s %s", name, raw)
	}
	name, raw = g.args("export")
	if want := `{"courseId":12,"formats":["obsidian","graphml"],"includeStale":true}`; name != tools.ToolGraphExport || string(raw) != want {
		t.Errorf("export: %s %s", name, raw)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestGraphCommandHelpAndNoSite(t *testing.T) {
	dir := isolate(t)
	if code, out, _ := runCmd(t, []string{"graph", "sync", "--help"}, nil, ""); code != 0 || !strings.Contains(out, "graph export") {
		t.Errorf("help: %d", code)
	}
	if code, _, errs := runCmd(t, []string{"graph", "sync", "--data-dir", dir}, map[string]string{}, ""); code != 2 || errs == "" {
		t.Errorf("no site: %d %s", code, errs)
	}
}
