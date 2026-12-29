// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package testmoodle

import (
	"maps"
	"net/url"
	"strconv"
)

// ReviewQuestion is a question of a quiz review as Moodle renders it
// (question/engine/renderer.php): the info box, the formulation, the
// outcome and the history of the attempt's steps.
func ReviewQuestion(slot int, typ, formulation, outcome string, more map[string]any) map[string]any {
	n := strconv.Itoa(slot)
	q := map[string]any{"slot": slot, "type": typ, "page": 0, "questionnumber": n, "flagged": false,
		"html": `<div id="question-9-` + n + `" class="que ` + typ + ` deferredfeedback incorrect"><div class="info"><h3 class="no">Question <span class="qno">` + n +
			`</span></h3><div class="state">Incorrect</div><div class="grade">Mark 0.00 out of 2.00</div></div><div class="content">` +
			`<div class="formulation clearfix"><h4 class="accesshide">Question text</h4><input type="hidden" name="q9:` + n + `_:sequencecheck" value="3">` +
			formulation + `</div><div class="outcome clearfix"><h4 class="accesshide">Feedback</h4><div class="feedback">` + outcome + `</div></div>` +
			`<div class="history clearfix border p-2"><h4>Response history</h4><table><tr><td>Attempt finished</td></tr></table></div>` +
			`</div></div><script>//<![CDATA[` + "\n" + `require(['core/first'], function() { if (1 < 2) { secretJS(); } });` + "\n" + `//]]></script>`}
	for k, v := range more {
		q[k] = v
	}
	return q
}

func init() {
	featureAnswers["mod_quiz_get_attempt_review"] = (*Fake).quizReview
	featureSeeds = append(featureSeeds, func(f *Fake) {
		f.QuizReviews = map[int64]map[string]any{5001: {
			"grade":          7.5, // a number, though declared as text
			"additionaldata": []map[string]any{{"id": "feedback", "title": "Feedback", "content": "<p>Well done</p>"}},
			"questions": []map[string]any{
				ReviewQuestion(1, "multichoice", `<div class="qtext"><p>Which grow faster than \(n\)?</p></div><fieldset><legend>Select one or more:</legend><div class="answer">`+
					choice("checkbox", "a", "<p>\\(n^2\\)</p>", true, "Correct")+choice("checkbox", "b", "<p>\\(\\log n\\)</p>", true, "Incorrect")+
					choice("checkbox", "c", "<p>\\(2^n\\)</p>", false, "")+`</div></fieldset>`,
					`<div class="rightanswer">The correct answers are: \(n^2\), \(2^n\)</div>`,
					map[string]any{"state": "gradedpartial", "status": "Partially correct", "mark": "1.00", "maxmark": 2}),
				ReviewQuestion(2, "numerical", `<div class="qtext">6 * 7?</div><label>Answer: <span class="answer"><input type="text" value="42 &lt; 43" readonly>`+
					`<i class="icon fa fa-check text-success fa-fw " title="Correct" role="img" aria-label="Correct"></i></span></label>`,
					"", map[string]any{"state": "gradedright", "status": "Correct", "mark": "2.00", "maxmark": 2}),
			},
		}}
	})
}

func choice(typ, number, text string, checked bool, icon string) string {
	s := `<div class="r0"><input type="hidden" name="x" value="0"><input type="` + typ + `" name="x" value="1" disabled="disabled"`
	if checked {
		s += ` checked="checked"`
	}
	s += `><div class="d-flex w-auto" data-region="answer-label"><span class="answernumber">` + number + `. </span><div class="flex-fill ms-1">` + text + `</div></div> `
	if icon != "" {
		s += `<span class="ms-1"><i class="icon fa fa-check fa-fw " title="` + icon + `" role="img"></i></span>`
	}
	return s + "</div>\n"
}

// quizReview answers mod_quiz_get_attempt_review: a review the quiz does
// not show (nil) is refused with noreview.
func (f *Fake) quizReview(form url.Values) any {
	id, _ := strconv.ParseInt(form.Get("attemptid"), 10, 64)
	for quiz, as := range f.QuizAttempts {
		for _, a := range withIDs(as, "quiz", quiz, "userid", UserID) {
			if toInt(a["id"]) != id {
				continue
			}
			rev := f.QuizReviews[id]
			switch {
			case a["state"] != "finished":
				return map[string]any{"exception": "moodle_exception", "errorcode": "attemptclosed", "message": "x"}
			case rev == nil:
				return map[string]any{"exception": "moodle_exception", "errorcode": "noreview", "message": "x"}
			}
			shown := maps.Clone(a)
			shown["sumgrades"] = 3.0
			out := map[string]any{"attempt": shown, "warnings": []any{}}
			for k, v := range rev {
				out[k] = v
			}
			return out
		}
	}
	return noRecord()
}
