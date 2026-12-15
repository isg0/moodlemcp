// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// The text limits include their ends: a submission of 60000 and a
// message of 20000 characters get a preview.
func TestWriteTextLimitsInclusive(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.preview(tools.ToolSaveSubmission, `{"assignmentId":61,"text":"`+strings.Repeat("é", 60000)+`"}`, tools.Confirm{})
	e.preview(tools.ToolForumPost, `{"discussionId":101,"message":"`+strings.Repeat("é", 20000)+`"}`, tools.Confirm{})
	e.fails(tools.ToolForumPost, `{"discussionId":101,"message":"`+strings.Repeat("x", 20001)+`"}`, "message")
}

// A reply without replyToPostId goes to the discussion's first post, also
// when Moodle sends its parent as 0 instead of null.
func TestReplyToFirstPostWithParentZero(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.f.Lock(func() {
		posts := e.f.Posts[101]["posts"].([]map[string]any)
		posts[0]["parentid"] = 0
	})
	args := `{"discussionId":101,"message":"Thanks"}`
	p := e.preview(tools.ToolForumPost, args, tools.Confirm{})
	if a := e.call(tools.ToolForumPost, withConfirm(args, p.Token), tools.Confirm{}); a.Err != "" {
		t.Fatal(a.Err)
	}
	if w := e.f.Writes[0]; w.Function != moodle.FnAddPost || w.Params.Get("postid") != "1001" {
		t.Errorf("reply %s to post %s", w.Function, w.Params.Get("postid"))
	}
}

// The user's own post of exactly one day ago still counts as a
// duplicate.
func TestDuplicateWindowEdge(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.f.Lock(func() {
		d := e.f.Posts[101]
		d["posts"] = append(d["posts"].([]map[string]any),
			map[string]any{"id": 1003, "subject": "Re: Exam dates", "message": "<p>Thanks</p>", "parentid": 1001,
				"hasparent": true, "timecreated": testmoodle.Now - 86400, "author": map[string]any{"fullname": "Sam Student", "id": testmoodle.UserID}})
	})
	if p := e.preview(tools.ToolForumPost, `{"discussionId":101,"message":"Thanks"}`, tools.Confirm{}); !strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("a day-old duplicate: %q", p.Preview.Warning)
	}
}
