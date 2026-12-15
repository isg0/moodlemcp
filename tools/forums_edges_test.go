// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A plain forum list has no note; a forum with its course also lists the
// course's forums.
func TestForumListNotesAndCourse(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	if v := e.ok(tools.ToolForums, `{"courseId":12}`); v["note"] != nil {
		t.Errorf("note %v", v["note"])
	}
	if v := e.ok(tools.ToolForums, `{"courseId":12,"forumId":32}`); len(list(v["forums"])) == 0 {
		t.Errorf("no forums with forumId and courseId: %v", v)
	}
}

// A discussion shows its subject; an empty subject falls back to the
// name.
func TestDiscussionSubject(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Discussions[32] = []map[string]any{
			{"id": 1001, "discussion": 101, "name": "Name one", "subject": "Subject one", "message": "x", "timemodified": testmoodle.LastWeek},
			{"id": 1002, "discussion": 102, "name": "Name two", "subject": "", "message": "y", "timemodified": testmoodle.LastWeek},
		}
	})
	var got []string
	for _, d := range items(e.ok(tools.ToolForums, `{"forumId":32}`), "discussions") {
		got = append(got, d["subject"].(string))
	}
	if strings.Join(got, ",") != "Subject one,Name two" {
		t.Errorf("subjects %v", got)
	}
}

// At most 200 posts, and only a post cut to its text cap is marked cut.
func TestPostsCapAndTruncatedMark(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, p := range items(e.ok(tools.ToolForumPosts, `{"discussionId":101}`), "posts") {
		if p["truncated"] != nil {
			t.Errorf("a short post is marked cut: %v", p)
		}
	}
	e.f.Lock(func() {
		var ps []map[string]any
		for i := range 201 {
			ps = append(ps, map[string]any{"id": 5000 + i, "subject": "S", "message": "m", "timecreated": testmoodle.LastWeek})
		}
		ps[0]["message"] = strings.Repeat("long ", 2000)
		e.f.Posts[101]["posts"] = ps
	})
	v := e.ok(tools.ToolForumPosts, `{"discussionId":101}`)
	posts := items(v, "posts")
	if len(posts) != 200 || v["truncated"] != true {
		t.Errorf("201 posts: %d listed, truncated %v", len(posts), v["truncated"])
	}
	if len(posts) > 1 && (posts[0]["truncated"] != true || posts[1]["truncated"] != nil) {
		t.Errorf("cut marks %v %v", posts[0]["truncated"], posts[1]["truncated"])
	}
}

// students gives the ALGO course n students.
func students(e *env, n int) {
	e.f.Lock(func() {
		ps := make([]map[string]any, n)
		for i := range ps {
			ps[i] = member("Student "+strconv.Itoa(i), "student")
		}
		e.f.Participants[testmoodle.CourseAlgo] = ps
	})
}

// A course of exactly 1000 participants is whole; with a roles filter
// the pages after the first do not overlap, and exactly 5000 are whole.
func TestParticipantPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	students(e, moodle.MaxParticipants)
	if v := e.ok(tools.ToolParticipants, `{"courseId":12}`); v["truncated"] != nil || v["note"] != nil {
		t.Errorf("1000: %v %v", v["truncated"], v["note"])
	}
	// The roles filter reads the pages after the first in one batch; the
	// filter for tutors keeps the answer small, the students are counted.
	students(e, 2500)
	e.f.Lock(func() { e.f.Calls = map[string]int{} })
	v := e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`)
	if v["studentCount"] != float64(2500) || v["truncated"] != nil {
		t.Errorf("2500: %v students, truncated %v", v["studentCount"], v["truncated"])
	}
	if n := e.f.Count(moodle.FnParticipants); n != 5 {
		t.Errorf("%d participant requests, want 5 (the first and four pages)", n)
	}
	students(e, 5000)
	if v := e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`); v["truncated"] != nil || v["studentCount"] != float64(5000) {
		t.Errorf("5000: truncated %v, %v students", v["truncated"], v["studentCount"])
	}
	students(e, 5001)
	if v := e.ok(tools.ToolParticipants, `{"courseId":12,"roles":["tutor"]}`); v["truncated"] != true || v["studentCount"] != float64(5000) {
		t.Errorf("5001: truncated %v, %v students", v["truncated"], v["studentCount"])
	}
}

// A member without any role is listed in the concise answer and not
// counted as a student.
func TestParticipantWithoutRole(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Participants[testmoodle.CourseAlgo] = []map[string]any{member("No Role"), member("Stu Dent", "student")}
	})
	v := e.ok(tools.ToolParticipants, `{"courseId":12}`)
	if strings.Join(names(v), ",") != "No Role" || v["studentCount"] != float64(1) {
		t.Errorf("names %v, students %v", names(v), v["studentCount"])
	}
}

// A first post that Moodle sends with parent 0 has no parent in the
// answer; a reply keeps its parent.
func TestPostParentZero(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() { e.f.Posts[101]["posts"].([]map[string]any)[0]["parentid"] = 0 })
	posts := items(e.ok(tools.ToolForumPosts, `{"discussionId":101}`), "posts")
	if len(posts) != 2 || posts[0]["parentId"] != nil || posts[1]["parentId"] != float64(1001) {
		t.Errorf("parents %v %v", posts[0]["parentId"], posts[1]["parentId"])
	}
}
