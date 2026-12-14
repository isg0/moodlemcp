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

// A kind the site does not offer says so instead of vanishing, and a
// page whose content was cut says so.
func TestResourcesNameMissingKindsAndCutContent(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Offer(moodle.FnFolders, false)
	e.f.Lock(func() {
		pages := e.f.ByCourses["mod_page_get_pages_by_courses"]
		pages = append(pages, map[string]any{"id": 43, "coursemodule": 510, "course": testmoodle.CourseAlgo, "name": "Long page",
			"intro": "", "content": "<p>" + strings.Repeat("word ", 4000) + "</p>"})
		e.f.ByCourses["mod_page_get_pages_by_courses"] = pages
	})
	v := e.ok(tools.ToolResources, `{"courseId":12}`)
	if v["folderError"] != "this Moodle site does not offer this kind to the token" || v["folders"] != nil {
		t.Errorf("folders: %v %v", v["folderError"], v["folders"])
	}
	for _, p := range items(v, "pages") {
		cut := p["contentTruncated"] == true
		if want := p["name"] == "Long page"; cut != want {
			t.Errorf("%s: contentTruncated %v", p["name"], p["contentTruncated"])
		}
	}
	e.conforms(tools.ToolResources, `{"courseId":12}`)
}

// Feedback cut to fit says so.
func TestGradeFeedbackSaysWhenCut(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.GradeItems[testmoodle.CourseAlgo] = append(e.f.GradeItems[testmoodle.CourseAlgo], map[string]any{
			"id": 50, "itemname": "Essay", "itemtype": "mod", "itemmodule": "assign", "graderaw": 5.0, "grademax": 10,
			"feedback": strings.Repeat("Long feedback. ", 300)})
	})
	c := items(e.ok(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`), "courses")[0]
	for _, l := range items(c, "lines") {
		cut := l["feedbackTruncated"] == true
		if want := l["name"] == "Essay"; cut != want {
			t.Errorf("%s: feedbackTruncated %v", l["name"], l["feedbackTruncated"])
		}
	}
	e.conforms(tools.ToolGradeSum, `{"courseId":12,"detail":"full"}`)
}
