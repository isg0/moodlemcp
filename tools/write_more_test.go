// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A reply or a discussion whose text the user already posted there in the
// last day warns in the preview: an earlier send may have gone through.
func TestDuplicatePostWarns(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	reply := `{"discussionId":101,"message":"Thanks, see you there"}`
	if p := e.preview(tools.ToolForumPost, reply, tools.Confirm{}); strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("no duplicate yet: %q", p.Preview.Warning)
	}
	e.f.Lock(func() {
		d := e.f.Posts[101]
		posts, _ := d["posts"].([]map[string]any)
		d["posts"] = append(posts,
			map[string]any{"id": 1003, "subject": "Re: Exam dates", "message": "<p>Thanks,  see you there</p>", "parentid": 1001,
				"hasparent": true, "timecreated": testmoodle.Now - 600, "author": map[string]any{"fullname": "Sam Student", "id": testmoodle.UserID}})
	})
	if p := e.preview(tools.ToolForumPost, reply, tools.Confirm{}); !strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("reply duplicate: %q", p.Preview.Warning)
	}
	// Another user's post with the text is no duplicate of the user's.
	other := `{"discussionId":101,"message":"When is the exam?"}`
	if p := e.preview(tools.ToolForumPost, other, tools.Confirm{}); strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("other author: %q", p.Preview.Warning)
	}
	start := `{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`
	if p := e.preview(tools.ToolForumPost, start, tools.Confirm{}); strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("no discussion yet: %q", p.Preview.Warning)
	}
	e.f.Lock(func() {
		e.f.Discussions[32] = append(e.f.Discussions[32], map[string]any{"id": 1004, "discussion": 102, "name": "Study group",
			"subject": "Study group", "message": "<p>Who joins?</p>", "userid": testmoodle.UserID, "userfullname": "Sam Student",
			"created": testmoodle.Now - 300, "timemodified": testmoodle.Now - 300})
	})
	if p := e.preview(tools.ToolForumPost, start, tools.Confirm{}); !strings.Contains(p.Preview.Warning, "same text") {
		t.Errorf("discussion duplicate: %q", p.Preview.Warning)
	}
}

// On an assignment without drafts Moodle submits what is saved: the
// preview says so.
func TestSaveWithoutDraftsWarns(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	args := `{"assignmentId":61,"text":"My answer"}`
	if p := e.preview(tools.ToolSaveSubmission, args, tools.Confirm{}); strings.Contains(p.Preview.Warning, "saving hands") {
		t.Errorf("drafts on: %q", p.Preview.Warning)
	}
	e.f.Lock(func() { e.f.Assignments[testmoodle.CourseAlgo][0]["submissiondrafts"] = 0 })
	if p := e.preview(tools.ToolSaveSubmission, args, tools.Confirm{}); !strings.Contains(p.Preview.Warning, "saving hands the text in") {
		t.Errorf("drafts off: %q", p.Preview.Warning)
	}
}

// Previews name the course by its short name; the announcements forum is
// refused with a fixed text.
func TestWritePreviewNamesCourse(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	for _, c := range []struct{ name, args string }{
		{tools.ToolMarkDone, `{"cmid":502}`},
		{tools.ToolSaveSubmission, `{"assignmentId":61,"text":"x"}`},
		{tools.ToolForumPost, `{"discussionId":101,"message":"x"}`},
		{tools.ToolForumPost, `{"forumId":32,"courseId":12,"subject":"s","message":"x"}`},
	} {
		if p := e.preview(c.name, c.args, tools.Confirm{}); !strings.Contains(p.Preview.Summary, "course ALGO (id 12)") {
			t.Errorf("%s: %q", c.name, p.Preview.Summary)
		}
	}
	e.fails(tools.ToolForumPost, `{"forumId":31,"courseId":12,"subject":"s","message":"x"}`,
		"moodlemcp does not post to the announcements forum; post it in Moodle")
}

// The answer of a sent write keeps Moodle's ids and status, not the new
// post's whole export; a write Moodle refused is recorded as refused.
func TestWriteAnswerKeepsIDs(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	a := e.confirmed(tools.ToolForumPost, `{"discussionId":101,"message":"Thanks"}`)
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	answer, _ := v["answer"].(map[string]any)
	if a.Err != "" || answer["postid"] != float64(9001) || len(answer) != 1 {
		t.Errorf("answer: %q %s", a.Err, a.Value)
	}
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeWritten {
		t.Errorf("accepted write: %v", ev.Outcome)
	}
	e = writeEnv(t)
	interceptWrites(t, e, moodle.FnCompletionManually, func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"status":false,"warnings":[]}`)
	})
	if a := e.confirmed(tools.ToolMarkDone, `{"cmid":502}`); a.Err != "" || !strings.Contains(string(a.Value), `"status":false`) {
		t.Errorf("refused: %q %s", a.Err, a.Value)
	}
	if ev := lastEvent(t, e.pol); ev.Outcome != tools.OutcomeRefused {
		t.Errorf("refused write: %v", ev.Outcome)
	}
}

// A write preview that read the user's zone gives the expiry in it.
func TestWritePreviewExpiresInUserZone(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	e.f.Lock(func() { e.f.Zone.User = "Europe/Berlin" })
	p := e.preview(tools.ToolSaveSubmission, `{"assignmentId":61,"text":"x"}`, tools.Confirm{})
	if got := p.Expires.Location().String(); got != "Europe/Berlin" {
		t.Errorf("expires in %s", got)
	}
}
