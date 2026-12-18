// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/datadir"
)

// A sidecar whose path would pass the folder's limit is skipped with a
// reason that says how to fix it, and one asked for after the call's
// time ran out says to call again; neither touches the folder.
func TestSidecarSkipsLongPathAndLateCall(t *testing.T) {
	t.Parallel()
	man := &manifest{Files: map[string]manifestEntry{}}
	long := strings.Repeat("a", datadir.MaxPathRunes) + ".pdf"
	c := &call{ctx: t.Context()}
	if done, reason := c.sidecar(nil, nil, man, long, manifestEntry{}, 12, nil); done || !strings.Contains(reason, "too long") {
		t.Errorf("long path: done %v, reason %q", done, reason)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c = &call{ctx: ctx}
	if done, reason := c.sidecar(nil, nil, man, "Blatt01.pdf", manifestEntry{}, 12, nil); done || !strings.Contains(reason, "time ran out") {
		t.Errorf("late call: done %v, reason %q", done, reason)
	}
}

// A sidecar waits for the shared budget of file reads; when other reads
// hold it until time runs out, it gives up with a reason instead of
// reading past the budget. A file that is no readable document says so.
func TestExtractLocalBudgetAndBrokenFile(t *testing.T) {
	t.Parallel()
	g := newFileGate(8)
	if err := g.acquire(t.Context(), 8); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if d, reason := extractLocal(ctx, g, []byte("hello"), "a.txt"); d != nil || !strings.Contains(reason, "budget for files") {
		t.Errorf("busy budget: doc %v, reason %q", d != nil, reason)
	}
	g.release(8)
	if d, reason := extractLocal(t.Context(), g, []byte("not a pdf at all"), "a.pdf"); d != nil || reason == "" {
		t.Errorf("broken file: doc %v, reason %q", d != nil, reason)
	}
	if d, reason := extractLocal(t.Context(), g, []byte("plain words"), "a.txt"); d == nil || reason != "" {
		t.Errorf("text file: doc %v, reason %q", d != nil, reason)
	}
}
