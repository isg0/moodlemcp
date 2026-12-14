// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// filterHost answers the course question for many courses at once (one
// database query) and fails when told to.
type filterHost struct {
	hostPolicy
	filters, single atomic.Int32
	fail            bool
}

func (h *filterHost) CourseAllowed(ctx context.Context, id int64) bool {
	h.single.Add(1)
	return h.hostPolicy.CourseAllowed(ctx, id)
}

func (h *filterHost) CourseFilter(_ context.Context, ids []int64) ([]int64, error) {
	h.filters.Add(1)
	if h.fail {
		return nil, errors.New("db down at 10.0.0.5")
	}
	return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return !slices.Contains(h.courses, id) }), nil
}

func TestCourseFilterExtension(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := &filterHost{hostPolicy: hostPolicy{courses: []int64{testmoodle.CourseAlgo}}}
	a, err := e.reg.Call(t.Context(), e.sess, h, tools.ToolMyCourses, nil, tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("my courses: %v %q", err, a.Err)
	}
	if h.filters.Load() != 1 || h.single.Load() != 0 {
		t.Errorf("filter calls %d, CourseAllowed calls %d", h.filters.Load(), h.single.Load())
	}
	// A filtered-out course named by the caller is refused.
	other := `{"courseId":` + strconv.FormatInt(testmoodle.CourseDB, 10) + `}`
	if a, _ := e.reg.Call(t.Context(), e.sess, h, tools.ToolCourseContents, []byte(other), tools.Confirm{}); a == nil || a.Err == "" {
		t.Error("a course the filter drops was read")
	}
	h.fail = true
	a, _ = e.reg.Call(t.Context(), e.sess, h, tools.ToolMyCourses, nil, tools.Confirm{})
	if a == nil || a.Err != "the course access check failed; try again later" {
		t.Errorf("failing filter: %+v", a)
	}
}
