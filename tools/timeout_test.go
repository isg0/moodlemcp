// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// shortEnv is newEnv with a short tool budget.
func shortEnv(t *testing.T, budget time.Duration) *env {
	t.Helper()
	e := newEnv(t)
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }, Timeout: budget})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	return e
}

// When Moodle stalls on a later read, the task tools answer what they
// read before the deadline, marked incomplete, instead of failing.
func TestTaskToolsKeepWhatTheyReadOnTimeout(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		tool, args, stall, want string
	}{
		{tools.ToolDue, `{"days":30}`, moodle.FnSubmissionStatus, "Sheet 1"},
		{tools.ToolOverview, `{"days":30}`, moodle.FnSubmissionStatus, "ALGO"},
		{tools.ToolGradeSum, `{}`, moodle.FnGradeItems, "ALGO"},
		{tools.ToolAdmission, `{}`, moodle.FnGradeItems, "ALGO"},
		{tools.ToolWhatsNew, `{"hours":336}`, moodle.FnContents, "502"},
	} {
		// With batching the stalled batch is the run's last; without it
		// the single calls stop at the deadline. The budget only has to
		// cover the reads before the stall, also on a loaded machine under
		// the race detector; the cases run in parallel.
		for _, batching := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/%s/batching=%v", c.tool, c.stall, batching), func(t *testing.T) {
				t.Parallel()
				e := shortEnv(t, 3*time.Second)
				e.f.Offer(moodle.BatchFunction, batching)
				e.f.Lock(func() { e.f.Stall = []string{c.stall} })
				a := e.call(c.tool, c.args, tools.Confirm{})
				var v map[string]any
				_ = json.Unmarshal(a.Value, &v)
				errs, _ := json.Marshal(v["errors"])
				if a.Err != "" || v["incomplete"] != true || !strings.Contains(string(errs), "in time") || !strings.Contains(string(a.Value), c.want) {
					t.Errorf("%s with %s stalled (batching %v): %q %s", c.tool, c.stall, batching, a.Err, a.Value)
				}
			})
		}
	}
}

// When nothing could be read (the course list stalls), the call fails.
func TestTimeoutBeforeAnythingWasReadFails(t *testing.T) {
	t.Parallel()
	e := shortEnv(t, 300*time.Millisecond)
	e.f.Lock(func() { e.f.Stall = []string{moodle.FnUsersCourses} })
	if a := e.call(tools.ToolDue, `{}`, tools.Confirm{}); a.Err == "" || a.Value != nil {
		t.Errorf("due: %q %s", a.Err, a.Value)
	}
}
