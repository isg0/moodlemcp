// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph_test

import (
	"testing"

	"github.com/isg0/moodlemcp/graph"
)

// A store whose file went away under it (here: closed) answers every
// write and read with an error, never a partial success or a panic.
func TestClosedStoreReportsErrors(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := t.Context()
	if tt, err := s.TaskTypes(ctx, nil, 10, false); err != nil || len(tt.Courses) != 0 || tt.Combined != nil {
		t.Errorf("no courses: %+v %v", tt, err)
	}
	_ = s.Close()
	checks := map[string]error{}
	_, _, checks["AddTaskType"] = s.AddTaskType(ctx, "Induction", 100)
	_, checks["AddTask"] = s.AddTask(ctx, "file:1", "Aufgabe 1", graph.TaskInfo{Points: 4}, 100)
	_, checks["TaskTypes"] = s.TaskTypes(ctx, []int64{1}, 10, false)
	_, checks["SetType"] = s.SetType(ctx, "task:1", "task_type:x", "", 100)
	_, _, checks["Remove"] = s.Remove(ctx, "topic:x")
	_, checks["Begin"] = s.Begin(ctx, 100)
	_, checks["Write"] = s.Write(ctx, 100, func(*graph.Sync) {})
	_, checks["Reclean"] = s.Reclean(ctx, 100)
	_, checks["Unlink"] = s.Unlink(ctx, "a", "b", "related")
	checks["AddAlias"] = s.AddAlias(ctx, "Folge", "topic:sequence", "de")
	_, checks["Get"] = s.Get(ctx, "topic:x")
	_, checks["Practice"] = s.Practice(ctx, 1, 100, 10)
	_, checks["Overlap"] = s.Overlap(ctx, []int64{1, 2}, 10)
	for name, err := range checks {
		if err == nil {
			t.Errorf("%s on a closed store: no error", name)
		}
	}
}
