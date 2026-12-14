// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A write's audit events carry the course and the hash of the preview
// (never the preview itself); the written event carries the same hash.
func TestWriteEventsCarryCourseAndPreviewHash(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"cmid":502}`
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	if a := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{}); a.Err != "" {
		t.Fatal(a.Err)
	}
	e.pol.mu.Lock()
	defer e.pol.mu.Unlock()
	if len(e.pol.events) != 2 {
		t.Fatalf("%d events", len(e.pol.events))
	}
	pending, written := e.pol.events[0], e.pol.events[1]
	if pending.Outcome != tools.OutcomePending || pending.CourseID != testmoodle.CourseAlgo || len(pending.Preview) < 40 {
		t.Errorf("pending event: %+v", pending)
	}
	if written.Outcome != tools.OutcomeWritten || written.Preview != pending.Preview || written.CourseID != testmoodle.CourseAlgo {
		t.Errorf("written event: %+v", written)
	}
}

// A confirmed write that fails after the request left still names its
// course in the event, whose outcome says it may have been applied.
func TestFailedWriteEventCarriesCourse(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"cmid":502}`
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	e.f.Lock(func() {
		e.f.Outage = testmoodle.ProxyError()
		e.f.Outage.Functions = []string{moodle.FnCompletionManually}
	})
	if a := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{}); a.Err == "" {
		t.Fatal("the write did not fail")
	}
	e.pol.mu.Lock()
	defer e.pol.mu.Unlock()
	last := e.pol.events[len(e.pol.events)-1]
	if last.Outcome != tools.OutcomeUnknown || last.CourseID != testmoodle.CourseAlgo {
		t.Errorf("failed write event: %+v", last)
	}
}
