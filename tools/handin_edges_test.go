// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// Before the first save Moodle lists no parts, so only the settings tell
// whether an assignment takes files; without settings the save is offered
// and the preview says that the limits are unknown.
func TestSaveFilesFirstTimeSettings(t *testing.T) {
	t.Parallel()
	first := func(configs []map[string]any) *env {
		e, _ := handInEnv(t, nil, "")
		e.f.Lock(func() {
			e.f.Status[61] = map[string]any{"lastattempt": map[string]any{"submission": map[string]any{"status": "new"}, "canedit": true}, "warnings": []any{}}
			e.f.Assignments[testmoodle.CourseAlgo][0]["configs"] = configs
		})
		return e
	}
	text := map[string]any{"plugin": "onlinetext", "subtype": "assignsubmission", "name": "enabled", "value": "1"}
	first([]map[string]any{text}).fails(tools.ToolSaveFiles, handInArgs, "takes no files")
	p := first([]map[string]any{}).preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	if !strings.Contains(p.Preview.Warning, "limits on files could not be read") {
		t.Errorf("warning: %q", p.Preview.Warning)
	}
}

// When the submission cannot be read again after the upload, nothing is
// saved: it may have changed.
func TestSaveFilesUnreadableAfterUpload(t *testing.T) {
	t.Parallel()
	e, _ := handInEnv(t, twenty, "text")
	p := e.preview(tools.ToolSaveFiles, handInArgs, tools.Confirm{})
	e.f.OnUpload = func() {
		e.f.Lock(func() {
			e.f.Override[moodle.FnSubmissionStatus] = map[string]any{"exception": "moodle_exception", "errorcode": "locked", "message": "x"}
		})
	}
	a := e.call(tools.ToolSaveFiles, withConfirm(handInArgs, p.Token), tools.Confirm{})
	if !strings.Contains(a.Err, "could not be read again") || writes(e) != 0 {
		t.Errorf("%q %s, %d writes", a.Err, a.Value, writes(e))
	}
}

// TestSaveFilesLargest: 250 MB is the most a call sends.
func TestSaveFilesLargest(t *testing.T) {
	t.Parallel()
	e, root := handInEnv(t, map[string]string{"maxfilesubmissions": "20"}, "")
	const most = 250 << 20
	big := filepath.Join(root, "big.bin")
	args := `{"assignmentId":61,"files":["big.bin"]}`
	size := func(n int64) {
		put(t, root, "big.bin", "")
		if err := os.Truncate(big, n); err != nil { // takes no space on the disk
			t.Fatal(err)
		}
	}
	size(most)
	e.preview(tools.ToolSaveFiles, args, tools.Confirm{})
	size(most + 1)
	e.fails(tools.ToolSaveFiles, args, "the most this tool sends")
}
