// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"path/filepath"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The answers that write into the data folder name its absolute path, so
// a client can open a sidecar there; list_functions names it in setup.
func TestDataFolderInAnswers(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if v := download(t, e, ``); v["dataFolder"] != abs {
		t.Errorf("download dataFolder %v, want %s", v["dataFolder"], abs)
	}
	if s := obj(e.ok(tools.ToolListFunctions, `{}`)["setup"]); s["dataFolder"] != abs {
		t.Errorf("setup dataFolder %v, want %s", s["dataFolder"], abs)
	}
	g, groot := graphEnv(t, testmoodle.DefaultLine())
	gabs, _ := filepath.Abs(groot)
	for _, tc := range []struct{ tool, args string }{
		{tools.ToolGraphSync, `{"courseId":13}`},
		{tools.ToolGraphExport, `{"formats":["graphml"]}`},
	} {
		if v := graphCall(t, g, tc.tool, tc.args); v["dataFolder"] != gabs {
			t.Errorf("%s dataFolder %v, want %s", tc.tool, v["dataFolder"], gabs)
		}
	}
	// Without a data folder there is none to name.
	if s := obj(newEnv(t).ok(tools.ToolListFunctions, `{}`)["setup"]); s["dataFolder"] != nil {
		t.Errorf("setup names a data folder without one: %v", s)
	}
}
