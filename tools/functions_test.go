// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// toolRuns are typical calls of every tool (each also runs with detail
// full where the tool takes it); write tools run confirmed.
var toolRuns = map[string][]string{
	tools.ToolOverview:       {`{"days":30}`, `{"term":"all"}`, `{"semester":"WS26","teacher":"Müller"}`},
	tools.ToolDue:            {`{"days":30}`, `{"courseId":14}`, `{"teacher":"Hopper"}`},
	tools.ToolGradeSum:       {`{}`, `{"courseId":12}`},
	tools.ToolAdmission:      {`{}`, `{"courseId":12,"rule":{"combined":{"value":50,"unit":"percent"}}}`, `{"courseId":12,"rule":{"groups":[{"name":"T","exerciseType":"theory","min":{"value":1,"unit":"points"}}]}}`},
	tools.ToolWhatsNew:       {`{}`, `{"courseId":12,"hours":336}`, `{"semester":"WiSe 2026/27"}`},
	tools.ToolMyCourses:      {`{}`, `{"includeHidden":true}`},
	tools.ToolCourseContents: {`{"courseId":12}`, `{"courseId":12,"moduleId":502}`, `{"course":"ALGO"}`},
	tools.ToolAssignments:    {`{}`, `{"courseId":12}`},
	tools.ToolCalendar:       {`{}`, `{"courseId":12}`},
	tools.ToolForums:         {`{"courseId":12}`, `{"courseId":12,"forumId":32}`},
	tools.ToolForumPosts:     {`{"discussionId":101}`},
	tools.ToolParticipants:   {`{"courseId":12}`, `{"course":"ALGO"}`},
	tools.ToolQuizzes:        {`{}`, `{"courseId":12}`},
	tools.ToolChoices:        {`{}`},
	tools.ToolEntries:        {`{"cmid":530}`, `{"cmid":531}`},
	tools.ToolQuizReview:     {`{"quizId":71}`},
	tools.ToolResources:      {`{}`, `{"courseId":12}`},
	tools.ToolGroups:         {`{}`, `{"courseId":12}`},
	tools.ToolRecordings:     {`{}`, `{"courseId":12}`},
	tools.ToolNotifications:  {`{}`, `{"unread":true}`},
	tools.ToolGradingQ:       {`{}`, `{"courseId":14,"group":"Tutorial B"}`},
	tools.ToolSubmissions:    {`{"courseId":14,"assignmentId":81}`, `{"courseId":12,"assignment":"Sheet 1"}`, `{"courseId":14,"assignmentId":81,"group":"Tutorial B"}`},
	tools.ToolReadFile:       {`{"courseId":12,"fileUrl":"/webservice/pluginfile.php/77/mod_resource/content/1/notes.md","mode":"find","query":"exam"}`},
	tools.ToolSearch:         {`{"query":"exam"}`, `{"query":"exam","courseId":12,"includeFiles":true}`, `{"query":"exam","semester":"WS26","teacher":"Müller"}`},
	tools.ToolListFunctions:  {`{}`},
	tools.ToolDescribe:       {`{"function":"mod_assign_get_assignments"}`},
	tools.ToolCallReadOnly:   {`{"function":"mod_assign_get_assignments","arguments":{"courseids":[12]}}`},
	tools.ToolMarkDone:       {`{"cmid":502}`},
	tools.ToolChoose:         {`{"cmid":520,"optionIds":[2]}`, `{"cmid":521,"optionIds":[12]}`},
	tools.ToolSaveSubmission: {`{"assignmentId":61,"text":"My answer"}`},
	tools.ToolSubmit:         {`{"assignmentId":61}`},
	tools.ToolForumPost:      {`{"discussionId":101,"message":"Thanks"}`, `{"forumId":32,"courseId":12,"subject":"Group","message":"Who joins?"}`},
}

// unusedOn are declared functions the runs above need not reach on a
// line: the older quiz attempts function where the newer one exists
// (5.x), else the newer one (4.5 has only the older).
// (the parent categories are read only for a semester no course or
// category name gives).
func unusedOn(l testmoodle.Line) map[string]bool {
	if l.Knows(moodle.FnQuizAttempts) {
		return map[string]bool{moodle.FnQuizAttemptsOld: true, moodle.FnCategories: true}
	}
	return map[string]bool{moodle.FnQuizAttempts: true, moodle.FnCategories: true}
}

// Every tool reaches Moodle only through the functions it declares (plus
// the site info, the batch function and the batch's canary, an action
// events read), and declares only functions it uses: Functions is exact,
// and the session of each call is limited to it (moodle.WS.Only).
func TestToolsCallOnlyTheirFunctions(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	seedSecondCourse(e.f)
	seedClosedSheets(e.f) // the admission reads the status of a closed sheet
	e.f.Lock(func() {     // a quiz grade without a maximum: the grade summary reads the quizzes' maxima
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo], map[string]any{
			"id": 90, "itemname": "Quiz 1", "itemtype": "mod", "itemmodule": "quiz", "iteminstance": 71, "graderaw": 6.0})
		// a changed submission area: what's new reads the submission status
		e.f.Updates[testmoodle.CourseAlgo] = append(e.f.Updates[testmoodle.CourseAlgo], map[string]any{"contextlevel": "module",
			"id": 504, "updates": []map[string]any{{"name": "submissions", "timeupdated": testmoodle.Now - 60, "itemids": []int64{1}}}})
	})
	e.f.SeedTeacher()
	e.f.SeedNotes()
	e.f.SeedChoices()
	e.f.SeedBooks()
	always := map[string]bool{moodle.SiteInfoFunction: true, moodle.BatchFunction: true, moodle.FnActionEvents: true}
	for _, tl := range e.reg.Tools() {
		runs, ok := toolRuns[tl.Name]
		if !ok {
			t.Errorf("%s: no typical call", tl.Name)
			continue
		}
		_, detail := obj(tl.InputSchema["properties"])["detail"]
		seen := map[string]bool{}
		for _, args := range runs {
			all := []string{args}
			if detail {
				all = append(all, strings.TrimSuffix(args, "}")+map[bool]string{true: "", false: ","}[args == "{}"]+`"detail":"full"}`)
			}
			for _, a := range all {
				e.f.Lock(func() { e.f.Calls = map[string]int{} })
				var ans *tools.Answer
				if tl.Group == tools.GroupWrite {
					ans = e.confirmed(tl.Name, a)
				} else {
					ans = e.call(tl.Name, a, tools.Confirm{})
				}
				if ans.Err != "" || strings.Contains(string(ans.Value), moodle.ErrNotForTool.Msg) {
					t.Errorf("%s %s: %s %s", tl.Name, a, ans.Err, ans.Value)
				}
				var called map[string]int
				e.f.Lock(func() { called = maps.Clone(e.f.Calls) })
				for fn := range called {
					seen[fn] = true
					if tl.Name == tools.ToolCallReadOnly {
						continue // any allowlisted function; it declares none
					}
					if !always[fn] && !slices.Contains(tl.Functions, fn) {
						t.Errorf("%s %s called %s, which it does not declare", tl.Name, a, fn)
					}
				}
			}
		}
		if tl.Name == tools.ToolCallReadOnly {
			continue // any allowlisted function; it declares none
		}
		for _, fn := range tl.Functions {
			if !seen[fn] && !unusedOn(e.f.Line)[fn] {
				t.Errorf("%s declares %s but never calls it", tl.Name, fn)
			}
		}
	}
}
