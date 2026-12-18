// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// Arguments out of range or of the wrong type are refused with a text
// that names the argument, before anything is read.
func TestReadToolsRefuseBadArguments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, c := range []struct{ tool, args, want string }{
		{tools.ToolResources, `{"courseId":12,"kinds":["video"]}`, "kinds"},
		{tools.ToolCourseContents, `{"courseId":12,"moduleId":-1}`, "moduleId"},
		{tools.ToolCalendar, `{"courseId":12,"pastDays":500}`, "pastDays"},
		{tools.ToolCalendar, `{"courseId":12,"futureDays":-1}`, "futureDays"},
		{tools.ToolQuizzes, `{"courseId":"twelve"}`, "courseId"},
	} {
		e.fails(c.tool, c.args, c.want)
	}
}

// Forum, participant and submission tools refuse arguments out of range
// and a missing course with a text that says what to give.
func TestForumAndTeacherToolsRefuseBadArguments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	for _, c := range []struct{ tool, args, want string }{
		{tools.ToolForums, `{"courseId":12,"page":-1}`, "page must be between"},
		{tools.ToolForums, `{"courseId":12,"forum":"general"}`, "forum must be one of"},
		{tools.ToolForumPosts, `{"discussionId":0}`, "discussionId"},
		{tools.ToolParticipants, `{}`, "course"},
		{tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"only":"late"}`, "only must be one of"},
		{tools.ToolSubmissions, `{"assignmentId":81}`, "course"},
		{tools.ToolSubmissions, `{"courseId":14,"assignmentId":81,"groupId":-2}`, "positive"},
	} {
		e.fails(c.tool, c.args, c.want)
	}
}

// The write tools refuse arguments out of range before a preview, so no
// confirmation is ever offered for a call that cannot work.
func TestWriteToolsRefuseBadArguments(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	for _, c := range []struct{ tool, args, want string }{
		{tools.ToolMarkDone, `{"cmid":0}`, "cmid"},
		{tools.ToolMarkDone, `{"cmid":502,"confirm":7}`, "confirm"},
		{tools.ToolSaveSubmission, `{"assignmentId":81,"text":"   "}`, "text 1 to 60000"},
		{tools.ToolSubmit, `{"assignmentId":0}`, "assignmentId"},
		{tools.ToolForumPost, `{"discussionId":5,"message":"  "}`, "message must be"},
	} {
		e.fails(c.tool, c.args, c.want)
	}
	if writes(e) != 0 {
		t.Error("something was written")
	}
}
