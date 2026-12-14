// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// Handing in accepts the site's submission statement: the preview shows
// its text, so the user agrees to what Moodle records as accepted.
func TestSubmitPreviewShowsTheStatement(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	p := e.preview(tools.ToolSubmit, `{"assignmentId":61}`, tools.Confirm{})
	if got := p.Preview.Details["submissionStatement"]; got != "This submission is my own work." {
		t.Errorf("statement %v", got)
	}
	// An assignment that needs no statement shows none.
	e.f.Lock(func() {
		a := e.f.Assignments[12][0]
		a["requiresubmissionstatement"] = 0
		delete(a, "submissionstatement")
	})
	p = e.preview(tools.ToolSubmit, `{"assignmentId":61}`, tools.Confirm{})
	if got, ok := p.Preview.Details["submissionStatement"]; ok {
		t.Errorf("statement without one required: %v", got)
	}
}
