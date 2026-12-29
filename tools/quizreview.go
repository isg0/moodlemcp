// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_quiz_review

type quizReviewIn struct {
	QuizID  int64  `json:"quizId"`
	Attempt int    `json:"attempt,omitempty"`
	Only    string `json:"only,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type quizReviewOut struct {
	zoned
	answerMeta
	readErrors
	QuizID   int64  `json:"quizId"`
	Quiz     string `json:"quiz"`
	CourseID int64  `json:"courseId"`
	// Attempt is the reviewed attempt's number, Attempts how many there are.
	Attempt  int      `json:"attempt"`
	Attempts int      `json:"attempts"`
	Started  *stamp   `json:"started,omitempty"`
	Finished *stamp   `json:"finished,omitempty"`
	Grade    *float64 `json:"grade,omitempty"`
	MaxGrade float64  `json:"maxGrade,omitempty"`
	// Feedback is the quiz's overall feedback for this grade.
	Feedback string `json:"feedback,omitempty"`
	// Questions of the attempt; Omitted counts those only left out.
	Questions []reviewQuestion `json:"questions"`
	Omitted   int              `json:"omitted,omitempty"`
	Note      string           `json:"note,omitempty"`
	Stored    bool             `json:"stored"`
}

type reviewQuestion struct {
	Number string `json:"number"`
	Type   string `json:"type,omitempty"`
	// Result: right, partial, wrong, not_answered, or ungraded; none when
	// the quiz does not show it.
	Result  string   `json:"result,omitempty"`
	Status  string   `json:"status,omitempty"`
	Mark    *float64 `json:"mark,omitempty"`
	MaxMark *float64 `json:"maxMark,omitempty"`
	// Text is the question with the user's answer, and the feedback and
	// right answer the quiz shows.
	Text      string   `json:"text"`
	Truncated bool     `json:"truncated,omitempty"`
	Files     []string `json:"files,omitempty"`
}

const (
	reviewText     = 2_500
	reviewTextFull = 12_000
	onlyMistakes   = "mistakes"
)

// reviewResults are Moodle's question states (question/engine/states.php)
// as results.
var reviewResults = map[string]string{
	"gradedright": "right", "mangrright": "right", "gradedpartial": "partial", "mangrpartial": "partial",
	"gradedwrong": "wrong", "mangrwrong": "wrong", "gaveup": "not_answered", "mangaveup": "not_answered",
	"needsgrading": "ungraded", "finished": "ungraded", "manfinished": "ungraded",
}

func (k *kit) quizReviewTool() *Tool {
	t := readTool(k, ToolQuizReview, "Review my quiz attempt",
		"A finished attempt of the user at a quiz, question by question: the question, the user's answer, whether it was right, the marks, "+
			"and the feedback and right answer, each as far as the quiz shows them. Answers \"what did I get wrong in quiz 3\". "+
			"In a question's text, (x) and [x] mark what the user picked and [answer: ...] what they typed.",
		obj(map[string]any{
			"quizId":  intProp("quiz id (id of moodle_quizzes)", 1, 0),
			"attempt": intProp("number of the attempt (default the latest finished one)", 1, 0),
			"only":    map[string]any{"type": "string", "enum": []string{onlyMistakes}, "description": "only questions not answered fully right"},
			"detail":  detailProp(),
		}, "quizId"),
		[]string{moodle.FnModuleByInstance, moodle.FnQuizzes, moodle.FnQuizAttempts, moodle.FnQuizAttemptsOld, moodle.FnQuizReview},
		func(c *call, in quizReviewIn) (any, error) { return c.quizReview(in) })
	t.OutputSchema = outSchema[quizReviewOut](map[string][]string{"result": {"right", "partial", "wrong", "not_answered", "ungraded"}})
	return t
}

func (c *call) quizReview(in quizReviewIn) (any, error) {
	if in.QuizID < 1 || in.Attempt < 0 {
		return nil, inputError("quizId and attempt must be positive numbers")
	}
	if err := c.ws.Need(moodle.FnQuizReview); err != nil {
		return nil, err
	}
	cm, err := c.cmOf(moodle.ModuleByInstanceReq("quiz", in.QuizID))
	if err != nil {
		return nil, err
	}
	fn := moodle.FnQuizAttempts
	if !c.ws.Has(fn) {
		fn = moodle.FnQuizAttemptsOld
	}
	if err := c.ws.Need(fn); err != nil {
		return nil, err
	}
	res, err := c.run([]moodle.Req{moodle.QuizAttemptsReq(fn, in.QuizID), moodle.ByCoursesReq(moodle.FnQuizzes, []int64{cm.Course})})
	if err != nil {
		return nil, err
	}
	all, err := moodle.QuizAttempts(res[0])
	if err != nil {
		return nil, err
	}
	out := quizReviewOut{QuizID: in.QuizID, Quiz: cm.Name, CourseID: cm.Course, Attempts: len(all), Questions: []reviewQuestion{}}
	var probs problems
	quizzes, err := moodle.Activities(res[1])
	if err != nil {
		probs.add("the quiz's maximum grade", err)
	}
	for _, q := range quizzes {
		if q.ID == in.QuizID {
			out.MaxGrade = q.Grade
		}
	}
	out.failed(probs)
	att, err := pickAttempt(all, in.Attempt)
	if err != nil {
		return nil, err
	}
	r, err := c.one(moodle.QuizReviewReq(att.ID))
	if moodle.ReviewHidden(err) {
		return nil, inputError("the quiz does not show this attempt's review now; the teacher decides when (often once the quiz is closed)")
	}
	if err != nil {
		return nil, err
	}
	var rev moodle.QuizReview
	if err := moodle.Decode(r, &rev); err != nil {
		return nil, err
	}
	if rev.Attempt.ID != att.ID || rev.Attempt.Quiz != in.QuizID {
		return nil, &moodle.Error{Msg: "Moodle answered with another attempt than the one asked for", Code: moodle.CodeMismatch}
	}
	out.Attempt, out.Started, out.Finished = rev.Attempt.Number, c.at(rev.Attempt.TimeStart), c.at(rev.Attempt.TimeFinish)
	if rev.Attempt.Marks != nil {
		out.Grade = markOf(rev.Grade)
	}
	for _, a := range rev.AdditionalData {
		if a.ID == "feedback" {
			out.Feedback = text(a.Content, 2000)
		}
	}
	c.reviewQuestions(&out, rev.Questions, in)
	return out, nil
}

// pickAttempt is the finished attempt of a number, or the latest one.
func pickAttempt(all []moodle.QuizAttempt, number int) (moodle.QuizAttempt, error) {
	var best moodle.QuizAttempt
	for _, a := range all {
		if number > 0 && a.Number != number {
			continue
		}
		if a.State != "finished" {
			if number > 0 {
				return best, inputError(fmt.Sprintf("attempt %d is not finished; only a finished attempt has a review", number))
			}
			continue
		}
		if a.Number >= best.Number {
			best = a
		}
	}
	switch {
	case best.ID > 0:
		return best, nil
	case number > 0:
		return best, inputError(fmt.Sprintf("there is no attempt %d of this quiz", number))
	}
	return best, inputError("the user has no finished attempt of this quiz")
}

func (c *call) reviewQuestions(out *quizReviewOut, qs []moodle.QuizQuestion, in quizReviewIn) {
	limit := reviewText
	if wantsFull(in.Detail) {
		limit = reviewTextFull
	}
	hidden := false
	for _, q := range qs {
		item := reviewQuestion{Number: strings.TrimSpace(q.Number), Type: q.Type, Result: reviewResults[q.State], Status: text(q.Status, 200),
			Mark: markOf(q.Mark), MaxMark: q.MaxMark}
		// A description between the questions has neither state nor marks.
		graded := q.Type != "description"
		if item.Result == "" && item.Mark != nil && q.MaxMark != nil && *q.MaxMark > 0 {
			item.Result = resultOf(*item.Mark, *q.MaxMark)
		}
		hidden = hidden || graded && item.Result == ""
		if in.Only == onlyMistakes && (!graded || item.Result == "right" || item.Result == "ungraded") {
			out.Omitted++
			continue
		}
		full := moodle.QuestionText(q.HTML)
		item.Text = moodle.Clip(full, limit)
		item.Truncated = len(item.Text) < len(full)
		for _, a := range q.Files {
			for _, f := range a.Files {
				item.Files = append(item.Files, f.Name)
			}
		}
		out.Questions = append(out.Questions, item)
	}
	if hidden {
		out.Note = "The quiz does not show for every question whether the answer was right; do not present your own judgment as the grading."
	}
}

func resultOf(mark, most float64) string {
	switch {
	case mark >= most:
		return "right"
	case mark > 0:
		return "partial"
	}
	return "wrong"
}

// markOf reads a mark or grade as Moodle prints it ("7.50", "7,50" in a
// German site); nil for none ("", "-", "notyetgraded").
func markOf[T ~string](s T) *float64 {
	v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(string(s)), ",", ".", 1), 64)
	if err != nil {
		return nil
	}
	return &v
}
