// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A host tool's Call: AllowedCourses keeps the policy's courses in the
// order asked, Location is the user's zone, and after AllowPartial a run
// that runs out of time keeps what was read (the answer is marked
// incomplete); without AllowPartial the same call fails.
func TestHostCallPartialCoursesAndZone(t *testing.T) {
	t.Parallel()
	for _, partial := range []bool{true, false} {
		// The budget only has to cover the reads before the stall, also
		// under the race detector on a loaded machine.
		e := shortEnv(t, 3*time.Second)
		withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
		e.f.Lock(func() { e.f.Stall = []string{moodle.FnForums} })
		err := e.reg.Add(&tools.Tool{Name: "host_partial", Group: tools.GroupRead, InputSchema: map[string]any{"type": "object"},
			Annotations: tools.Annotations{ReadOnly: true},
			Functions:   append([]string{moodle.FnUsersCourses, moodle.FnForums}, moodle.ZoneFunctions()...),
			Handler: func(ctx context.Context, s tools.Session, p tools.Policy, r tools.Request) (*tools.Result, error) {
				c, err := tools.OpenCall(ctx, s, p, r)
				if err != nil {
					return nil, err
				}
				if partial {
					c.AllowPartial()
				}
				ids, err := c.AllowedCourses([]int64{testmoodle.CourseDB, testmoodle.CourseAlgo, 0})
				if err != nil {
					return nil, err
				}
				zone := c.Location().String()
				res, err := c.Run([]moodle.Req{{Function: moodle.FnForums, Params: url.Values{"courseids[0]": {"12"}}}})
				if err != nil {
					return nil, err
				}
				return c.Result(map[string]any{"allowed": ids, "zone": zone, "forumsRead": res[0].Err == nil})
			}})
		if err != nil {
			t.Fatal(err)
		}
		e.pol = &recPolicy{StaticPolicy: tools.StaticPolicy{Courses: []int64{testmoodle.CourseAlgo}}}
		a := e.call("host_partial", `{}`, tools.Confirm{})
		if !partial {
			if a.Err == "" || a.Value != nil {
				t.Errorf("without AllowPartial a timeout must fail the call: %q %s", a.Err, a.Value)
			}
			continue
		}
		var v map[string]any
		if err := json.Unmarshal(a.Value, &v); err != nil || a.Err != "" {
			t.Fatalf("partial answer: %q %s", a.Err, a.Value)
		}
		if ids := list(v["allowed"]); len(ids) != 1 || ids[0] != float64(testmoodle.CourseAlgo) {
			t.Errorf("allowed %v, want only the policy's course", v["allowed"])
		}
		if v["zone"] != "Asia/Tokyo" || v["forumsRead"] != false || v["incomplete"] != true {
			t.Errorf("answer %v", v)
		}
		if errs, _ := json.Marshal(v["errors"]); !strings.Contains(string(errs), "in time") {
			t.Errorf("no timeout note: %s", errs)
		}
	}
}
