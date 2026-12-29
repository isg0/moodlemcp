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

// writeSweepCalls are the calls of the write sweep: arguments that make
// each write tool read every function its preview needs.
var writeSweepCalls = map[string][]string{
	tools.ToolMarkDone:       {`{"cmid":502}`},
	tools.ToolChoose:         {`{"cmid":520,"optionIds":[2]}`, `{"cmid":521,"optionIds":[12]}`},
	tools.ToolSaveSubmission: {`{"assignmentId":61,"text":"My answer"}`},
	tools.ToolSubmit:         {`{"assignmentId":61}`},
	tools.ToolForumPost: {`{"discussionId":101,"message":"Thanks"}`,
		`{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`},
}

// When Moodle fails a read a write's preview needs, the write tool never
// sends anything: it fails with a fixed text, or (for an optional read,
// as the duplicate check) still shows a preview that waits for the
// user. The page Moodle sent never reaches the answer. The sweep runs
// every write tool with each function it reads failing in turn.
func TestEveryWriteSurvivesEachFailedRead(t *testing.T) {
	t.Parallel()
	const page = "<html><body>upstream-page-must-not-leak</body></html>"
	probe := writeEnv(t)
	outcomes := map[string]int{}
	for _, tl := range probe.reg.Tools() {
		if tl.Group != tools.GroupWrite {
			continue
		}
		calls, ok := writeSweepCalls[tl.Name]
		if !ok {
			t.Errorf("%s: no sweep call", tl.Name)
			continue
		}
		for _, args := range calls {
			for _, fn := range tl.Functions {
				if fn == moodle.SiteInfoFunction {
					continue
				}
				e := writeEnv(t)
				e.f.SeedChoices()
				e.f.Offer(moodle.BatchFunction, false)
				e.f.Lock(func() {
					e.f.Outage = &testmoodle.Outage{Status: 502, Body: page, Functions: []string{fn}}
				})
				a := e.call(tl.Name, args, tools.Confirm{})
				if strings.Contains(a.Err+string(a.Value), "upstream-page-must-not-leak") {
					t.Errorf("%s with %s failing leaked the page: %s %s", tl.Name, fn, a.Err, a.Value)
				}
				if writes(e) != 0 {
					t.Errorf("%s with %s failing wrote without a confirmation", tl.Name, fn)
				}
				switch {
				case e.f.Count(fn) == 0:
					outcomes["not reached"]++
				case a.Err != "":
					outcomes["failed"]++
					if a.Pending != nil || a.Value != nil {
						t.Errorf("%s with %s failing: an error and a preview", tl.Name, fn)
					}
				case a.Pending != nil:
					outcomes["preview"]++
				default:
					t.Errorf("%s with %s failing: neither an error nor a preview: %s", tl.Name, fn, a.Value)
				}
			}
		}
	}
	t.Log(outcomes)
	if outcomes["failed"] == 0 {
		t.Errorf("the sweep failed no preview: %v", outcomes)
	}
}
