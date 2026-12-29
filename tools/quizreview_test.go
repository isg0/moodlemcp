// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

func TestQuizReview(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.conforms(tools.ToolQuizReview, `{"quizId":71}`)
	v := e.ok(tools.ToolQuizReview, `{"quizId":71}`)
	if v["grade"] != 7.5 || v["feedback"] != "Well done" || v["attempt"] != 1.0 || v["maxGrade"] != 10.0 || v["finished"] == nil || v["note"] != nil {
		t.Errorf("review: %v", v)
	}
	qs := items(v, "questions")
	if len(qs) != 2 || qs[0]["result"] != "partial" || qs[0]["mark"] != 1.0 || qs[0]["maxMark"] != 2.0 || qs[1]["result"] != "right" {
		t.Fatalf("questions: %v", qs)
	}
	want := "Question text\nWhich grow faster than \\(n\\)?\nSelect one or more:\n[x] a. \\(n^2\\) [Correct]\n[x] b. \\(\\log n\\) [Incorrect]\n" +
		"[ ] c. \\(2^n\\)\nFeedback\nThe correct answers are: \\(n^2\\), \\(2^n\\)"
	if got := qs[0]["text"]; got != want {
		t.Errorf("text:\n got %q\nwant %q", got, want)
	}
	if got, _ := qs[1]["text"].(string); !strings.Contains(got, "[answer: 42 < 43] [Correct]") {
		t.Errorf("typed answer: %q", got)
	}
	v = e.ok(tools.ToolQuizReview, `{"quizId":71,"only":"mistakes"}`)
	if qs := items(v, "questions"); len(qs) != 1 || qs[0]["number"] != "1" || v["omitted"] != 1.0 {
		t.Errorf("only mistakes: %v", v)
	}
}

func TestQuizReviewAttempts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.QuizAttempts[71] = []map[string]any{
			{"id": 5003, "attempt": 3, "state": "inprogress"}, {"id": 5002, "attempt": 2, "state": "finished"},
			{"id": 5001, "attempt": 1, "state": "finished"}}
	})
	if v := e.ok(tools.ToolQuizReview, `{"quizId":71,"attempt":1}`); v["attempt"] != 1.0 || v["attempts"] != 3.0 {
		t.Errorf("attempt 1: %v", v)
	}
	e.fails(tools.ToolQuizReview, `{"quizId":71}`, "does not show this attempt's review now") // the latest finished: 2
	e.fails(tools.ToolQuizReview, `{"quizId":71,"attempt":3}`, "attempt 3 is not finished")
	e.fails(tools.ToolQuizReview, `{"quizId":71,"attempt":4}`, "no attempt 4")
	e.fails(tools.ToolQuizReview, `{"quizId":0}`, "positive")
	e.fails(tools.ToolQuizReview, `{"quizId":1}`, "invalidrecord") // a valid id, of no quiz
	e.f.Lock(func() { e.f.QuizAttempts[71] = nil })
	e.fails(tools.ToolQuizReview, `{"quizId":71}`, "no finished attempt")
	e.f.Offer(moodle.FnQuizReview, false)
	e.fails(tools.ToolQuizReview, `{"quizId":71}`, "does not offer")
	e.f.Offer(moodle.FnQuizReview, true)
	e.pol.Courses = []int64{testmoodle.CourseDB}
	e.fails(tools.ToolQuizReview, `{"quizId":71}`, "not part")
}

// What the quiz hides stays unknown: no result is made up, and the answer
// says so. A mark alone tells the result.
func TestQuizReviewHiddenResults(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	long := strings.Repeat("ä", 3000)
	e.f.Lock(func() {
		e.f.QuizReviews[5001] = map[string]any{"grade": "", "additionaldata": []any{}, "questions": []map[string]any{
			testmoodle.ReviewQuestion(1, "description", "Read this", "", nil),
			testmoodle.ReviewQuestion(2, "essay", long, "", map[string]any{"status": "Complete",
				"responsefileareas": []map[string]any{{"area": "attachments", "files": []map[string]any{{"filename": "proof.pdf"}}}}}),
			testmoodle.ReviewQuestion(3, "numerical", "x", "", map[string]any{"mark": "0,00", "maxmark": 1}),
			testmoodle.ReviewQuestion(4, "numerical", "x", "", map[string]any{"mark": "0,50", "maxmark": 1}),
			testmoodle.ReviewQuestion(5, "numerical", "x", "", map[string]any{"mark": "1,00", "maxmark": 1}),
			testmoodle.ReviewQuestion(6, "essay", "x", "", map[string]any{"state": "needsgrading", "mark": nil, "maxmark": 1}),
			testmoodle.ReviewQuestion(7, "numerical", "x", "", map[string]any{"mark": "0,00", "maxmark": 0}), // counts for nothing
		}}
	})
	v := e.ok(tools.ToolQuizReview, `{"quizId":71}`)
	qs := items(v, "questions")
	got := []any{}
	for _, q := range qs {
		got = append(got, q["result"])
	}
	if want := []any{nil, nil, "wrong", "partial", "right", "ungraded", nil}; len(got) != 7 || strings.TrimSpace(sprint(got)) != sprint(want) {
		t.Errorf("results %v, want %v", got, want)
	}
	if v["grade"] != nil || !strings.Contains(v["note"].(string), "does not show for every question") {
		t.Errorf("hidden: grade %v, note %v", v["grade"], v["note"])
	}
	if qs[1]["truncated"] != true || sprint(qs[1]["files"]) != "[proof.pdf]" {
		t.Errorf("the essay: truncated %v, files %v", qs[1]["truncated"], qs[1]["files"])
	}
	if q := items(e.ok(tools.ToolQuizReview, `{"quizId":71,"detail":"full"}`), "questions")[1]; q["truncated"] != nil {
		t.Error("detail full cut the essay")
	}
	if v := e.ok(tools.ToolQuizReview, `{"quizId":71,"only":"mistakes"}`); len(items(v, "questions")) != 4 || v["omitted"] != 3.0 {
		t.Errorf("mistakes keep the questions with an unknown result: %v", v)
	}
}

// Moodle sends the grade although the quiz hides the marks: then only the
// attempt's sum of marks is missing.
func TestQuizReviewHiddenGrade(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.QuizReviews[5001]["attempt"] = map[string]any{"id": 5001, "quiz": 71, "attempt": 1, "state": "finished", "sumgrades": nil}
	})
	if v := e.ok(tools.ToolQuizReview, `{"quizId":71}`); v["grade"] != nil {
		t.Errorf("a hidden grade was shown: %v", v["grade"])
	}
}

func sprint(v any) string { return fmt.Sprint(v) }

func TestQuizReviewOfAnotherAttempt(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.QuizReviews[5001]["attempt"] = map[string]any{"id": 6000, "quiz": 71, "attempt": 1, "state": "finished"}
	})
	e.fails(tools.ToolQuizReview, `{"quizId":71}`, "another attempt")
}
