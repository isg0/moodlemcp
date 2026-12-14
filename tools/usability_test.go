// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The minute stamps of the answers are valid since values: seconds are
// optional.
func TestSinceTakesAMinuteStamp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.ok(tools.ToolWhatsNew, `{"courseId":12,"since":"2026-12-10T08:00+01:00"}`)
	want := strconv.FormatInt(time.Date(2026, 12, 10, 7, 0, 0, 0, time.UTC).Unix(), 10)
	if p := e.f.Params[moodle.FnUpdatesSince]; p.Get("since") != want {
		t.Errorf("since sent: %v, want %s", p.Get("since"), want)
	}
}
