// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// readCalls is one call of every read and teach tool on the seed data.
var readCalls = map[string]string{
	tools.ToolOverview: `{"days":30,"detail":"full"}`, tools.ToolDue: `{"days":30,"detail":"full"}`,
	tools.ToolGradeSum: `{"detail":"full"}`, tools.ToolAdmission: `{"detail":"full"}`,
	tools.ToolWhatsNew: `{"detail":"full"}`, tools.ToolMyCourses: `{"detail":"full"}`,
	tools.ToolCourseContents: `{"courseId":12,"detail":"full"}`, tools.ToolAssignments: `{"detail":"full"}`,
	tools.ToolCalendar: `{"detail":"full"}`, tools.ToolForums: `{"courseId":12,"forumId":32,"detail":"full"}`,
	tools.ToolForumPosts: `{"discussionId":101,"detail":"full"}`, tools.ToolParticipants: `{"courseId":12,"detail":"full"}`,
	tools.ToolChoices:    `{"detail":"full"}`,
	tools.ToolEntries:    `{"cmid":531,"detail":"full"}`,
	tools.ToolQuizReview: `{"quizId":71,"detail":"full"}`,
	tools.ToolQuizzes:    `{"detail":"full"}`, tools.ToolResources: `{"detail":"full"}`, tools.ToolGroups: `{"detail":"full"}`,
	tools.ToolRecordings: `{"detail":"full"}`, tools.ToolGradingQ: `{"detail":"full"}`, tools.ToolNotifications: `{"detail":"full"}`,
	tools.ToolSubmissions: `{"courseId":14,"assignmentId":81,"detail":"full"}`,
	tools.ToolReadFile:    `{"courseId":12,"fileUrl":"/webservice/pluginfile.php/77/mod_resource/content/1/notes.md","mode":"outline","detail":"full"}`,
	tools.ToolSearch:      `{"query":"exam","includeFiles":true,"detail":"full"}`,
}

func resolved(t *testing.T, schema map[string]any) *jsonschema.Resolved {
	t.Helper()
	raw, _ := json.Marshal(schema)
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// Every read and teach tool declares truncated, which the registry sets
// on an answer it trims, and a trimmed answer still matches the schema.
func TestTrimmedAnswersMatchTheirSchemas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	seedSecondCourse(e.f)
	e.f.SeedTeacher()
	e.f.SeedNotes()
	e.f.SeedChoices()
	e.f.SeedBooks()
	for _, tl := range e.reg.Tools() {
		if tl.Group != tools.GroupRead && tl.Group != tools.GroupTeach {
			continue
		}
		if _, ok := obj(tl.OutputSchema["properties"])["truncated"]; !ok {
			t.Errorf("%s: the output schema does not declare truncated", tl.Name)
		}
		args, ok := readCalls[tl.Name]
		if !ok {
			t.Errorf("%s: no call", tl.Name)
			continue
		}
		whole := e.call(tl.Name, args, tools.Confirm{})
		if whole.Err != "" {
			t.Errorf("%s: %s", tl.Name, whole.Err)
			continue
		}
		// A cap a few bytes under the whole answer trims a list.
		reg, err := tools.New(clientFor(), tools.Options{MaxOutputBytes: len(whole.Value) - 1,
			Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
		if err != nil {
			t.Fatal(err)
		}
		small := &env{t: t, f: e.f, reg: reg, sess: e.sess, pol: e.pol}
		a := small.call(tl.Name, args, tools.Confirm{})
		if a.Err != "" {
			continue // nothing to trim: fails as too large
		}
		var inst map[string]any
		_ = json.Unmarshal(a.Value, &inst)
		if inst["truncated"] != true {
			t.Errorf("%s: trimmed answer not marked truncated: %s", tl.Name, a.Value)
		}
		if err := resolved(t, tl.OutputSchema).Validate(inst); err != nil {
			t.Errorf("%s: trimmed answer does not match the output schema: %v\n%s", tl.Name, err, a.Value)
		}
	}
}
