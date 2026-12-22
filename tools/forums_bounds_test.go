// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"maps"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// since holds its own second: a discussion last changed exactly at since
// is listed, and a full page that ends with it may go on.
func TestDiscussionsChangedAtSince(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	since := int64(testmoodle.Now - 7200)
	e.f.Lock(func() {
		e.f.Discussions[32] = []map[string]any{
			{"id": 1001, "discussion": 101, "subject": "Newer", "message": "x", "timemodified": since + 600},
			{"id": 1002, "discussion": 102, "subject": "At since", "message": "y", "timemodified": since},
		}
	})
	args := `{"forumId":32,"perPage":2,"since":"` + time.Unix(since, 0).UTC().Format(time.RFC3339) + `"}`
	v := e.ok(tools.ToolForums, args)
	var got []string
	for _, d := range items(v, "discussions") {
		got = append(got, d["subject"].(string))
	}
	if strings.Join(got, ",") != "Newer,At since" {
		t.Errorf("discussions %v", got)
	}
	if v["nextPage"] != 1.0 {
		t.Errorf("a full page ending at since: nextPage %v", v["nextPage"])
	}
}

// A forum asked for by id alone lists no forums of a course.
func TestDiscussionsWithoutCourseListNoForums(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolForums, `{"forumId":32}`); v["forums"] != nil {
		t.Errorf("forums without a courseId: %v", v["forums"])
	}
}

// longText is a message that fills its text cap.
var longText = strings.Repeat("word ", 4000)

// wideEnv is an env whose output cap (a host setting) is far above the
// text budget, so that the budget is what cuts a list.
func wideEnv(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	reg, err := tools.New(clientFor(), tools.Options{MaxOutputBytes: 1 << 20, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	e.reg = reg
	return e
}

// The text budget is spent when it reaches zero: fifteen messages at the
// cap use it up, and the sixteenth is left out as truncated.
func TestDiscussionsTextBudget(t *testing.T) {
	t.Parallel()
	e := wideEnv(t)
	e.f.Lock(func() {
		var ds []map[string]any
		for i := range 16 {
			ds = append(ds, map[string]any{"id": 2000 + i, "discussion": 300 + i, "subject": "D" + strconv.Itoa(i), "message": longText,
				"timemodified": testmoodle.LastWeek})
		}
		e.f.Discussions[32] = ds
	})
	v := e.ok(tools.ToolForums, `{"forumId":32}`)
	if n := len(items(v, "discussions")); n != 15 || v["truncated"] != true {
		t.Errorf("16 long discussions: %d listed, truncated %v", n, v["truncated"])
	}
}

// The same budget holds for the posts of a discussion.
func TestPostsTextBudget(t *testing.T) {
	t.Parallel()
	e := wideEnv(t)
	e.f.Lock(func() {
		var ps []map[string]any
		for i := range 16 {
			ps = append(ps, map[string]any{"id": 6000 + i, "subject": "S", "message": longText, "timecreated": testmoodle.LastWeek})
		}
		e.f.Posts[101]["posts"] = ps
	})
	v := e.ok(tools.ToolForumPosts, `{"discussionId":101}`)
	if n := len(items(v, "posts")); n != 15 || v["truncated"] != true {
		t.Errorf("16 long posts: %d listed, truncated %v", n, v["truncated"])
	}
}

// Discussion ids start at 1.
func TestPostsOfTheFirstDiscussion(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Posts[1] = maps.Clone(e.f.Posts[101]) })
	if v := e.ok(tools.ToolForumPosts, `{"discussionId":1}`); len(items(v, "posts")) == 0 {
		t.Errorf("discussion 1: %v", v)
	}
}
