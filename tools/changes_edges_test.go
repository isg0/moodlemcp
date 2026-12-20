// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// changedForums adds n forums with one new discussion each to ALGO; the
// discussions get the given times.
func changedForums(e *env, n int, created, modified int64) {
	e.f.Lock(func() {
		var mods []map[string]any
		for i := range n {
			cmid, inst := int64(700+i), int64(900+i)
			mods = append(mods, map[string]any{"id": cmid, "name": "Forum " + strconv.Itoa(i), "instance": inst, "modname": "forum"})
			e.f.Updates[testmoodle.CourseAlgo] = append(e.f.Updates[testmoodle.CourseAlgo], map[string]any{"contextlevel": "module",
				"id": cmid, "updates": []map[string]any{{"name": "discussions", "timeupdated": testmoodle.Now - 600 - int64(i), "itemids": []int64{1}}}})
			e.f.Discussions[inst] = []map[string]any{{"id": 5000 + i, "discussion": 6000 + i, "name": "Topic", "subject": "Topic",
				"userfullname": "Pat Peer", "created": created, "timemodified": modified, "numreplies": 0}}
		}
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "name": "Forums", "section": 9, "modules": mods})
	})
}

// Exactly 20 changed forums are all read; a single new discussion is
// labeled without a count.
func TestWhatsNewTwentyForums(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	changedForums(e, 19, testmoodle.Now-600, testmoodle.Now-600) // and the seeded announcements
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
	if v["truncated"] != nil || v["discussionsOmitted"] != nil {
		t.Errorf("20 forums: truncated %v, omitted %v", v["truncated"], v["discussionsOmitted"])
	}
	seen := false
	for _, a := range items(v, "activities") {
		if a["name"] == "Forum 0" {
			seen = true
			if ch := list(a["changes"]); len(ch) != 1 || ch[0] != "forum discussions" {
				t.Errorf("one new discussion: %v", ch)
			}
		}
	}
	if !seen {
		t.Error("Forum 0 is not listed")
	}
}

// The window starts at since: a discussion created or changed exactly
// then is new.
func TestWhatsNewSinceIsInclusive(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC).Unix()
	for _, c := range []struct {
		what              string
		created, modified int64
	}{{"changed at since", since - 3600, since}, {"created at since", since, since - 3600}} {
		e := newEnv(t)
		changedForums(e, 1, c.created, c.modified)
		v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"since":"2026-12-10","detail":"full"}`)
		found := false
		for _, a := range items(v, "activities") {
			if a["name"] == "Forum 0" {
				found = len(list(a["discussions"])) == 1
			}
		}
		if !found {
			t.Errorf("%s: the discussion is not new", c.what)
		}
	}
}

// An instance whose updates list is empty did not change: no activity and
// no contents read for its course.
func TestWhatsNewEmptyUpdates(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Updates[testmoodle.CourseDB] = []map[string]any{{"contextlevel": "module", "id": 601, "updates": []any{}}}
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":13}`)
	if n := len(list(v["activities"])); n != 0 || e.f.Count(moodle.FnContents) != 0 {
		t.Errorf("%d activities, %d contents reads", n, e.f.Count(moodle.FnContents))
	}
	if strings.Contains(string(e.call(tools.ToolWhatsNew, `{"courseId":13}`, tools.Confirm{}).Value), "DB sheet") {
		t.Error("the unchanged sheet is listed")
	}
}

// A change in an area moodlemcp has no label for (a plugin's own) is
// still listed, under Moodle's area name in words, so no change is
// dropped for being unknown.
func TestWhatsNewNamesAnUnknownArea(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Updates[testmoodle.CourseAlgo] = append(e.f.Updates[testmoodle.CourseAlgo], map[string]any{"contextlevel": "module",
			"id": 503, "updates": []map[string]any{{"name": "plugin_custom_area", "timeupdated": testmoodle.Now - 600}}})
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
	for _, a := range items(v, "activities") {
		if a["cmid"] == float64(503) {
			if ch := list(a["changes"]); len(ch) != 1 || ch[0] != "plugin custom area" {
				t.Errorf("changes: %v", ch)
			}
			return
		}
	}
	t.Errorf("the change is not listed: %v", v["activities"])
}
