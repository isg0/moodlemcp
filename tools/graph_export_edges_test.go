// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// An export under a policy that allows one course writes no node of
// another course.
func TestGraphExportKeepsToThePolicy(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	graphCall(t, e, tools.ToolGraphExport, `{"formats":["cytoscape"]}`)
	raw, err := os.ReadFile(filepath.Join(root, "graph", "export", "moodle.cytoscape.json")) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Elements struct {
			Nodes []struct {
				Data map[string]any `json:"data"`
			} `json:"nodes"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	algo := 0
	for _, n := range g.Elements.Nodes {
		switch n.Data["course"] {
		case float64(testmoodle.CourseAlgo):
			algo++
		case nil:
		default:
			t.Errorf("a node of another course: %v", n.Data)
		}
	}
	if algo == 0 {
		t.Error("no node of the allowed course")
	}
}

// An export of one format leaves the files of the others as they were,
// and an export that finds its files as it wrote them counts them
// unchanged.
func TestGraphExportOfOneFormatKeepsTheOthers(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	graphCall(t, e, tools.ToolGraphExport, `{}`)
	v := graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	if v["removed"] != float64(0) || v["written"] != float64(0) || v["unchanged"].(float64) < 1 {
		t.Errorf("export: %v", v)
	}
	if _, err := os.Stat(filepath.Join(root, "graph", "export", "moodle.graphml")); err != nil {
		t.Errorf("the graphml of the first export: %v", err)
	}
	v = graphCall(t, e, tools.ToolGraphExport, `{"formats":["graphml"]}`)
	if v["unchanged"] != float64(1) || v["written"] != float64(0) {
		t.Errorf("export again: %v", v)
	}
}
