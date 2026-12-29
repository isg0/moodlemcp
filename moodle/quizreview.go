// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// FnQuizReview is the review of a finished quiz attempt. It checks what
// the quiz lets the user see and records nothing: the page view is a
// function of its own (mod_quiz_view_attempt_review).
const FnQuizReview = "mod_quiz_get_attempt_review"

// QuizReviewReq reads the review of one attempt, all its questions.
func QuizReviewReq(attemptID int64) Req {
	return Req{Function: FnQuizReview, Params: url.Values{"attemptid": {itoa(attemptID)}, "page": {"-1"}}}
}

// QuizReview is the review of an attempt. What the quiz does not show the
// user yet is missing (nil or empty).
type QuizReview struct {
	// Grade is on the quiz's scale; "" or "notyetgraded" without one.
	// Moodle sends it also when the quiz hides the marks: it may be shown
	// only when Attempt.Marks is set.
	Grade          numText     `json:"grade"`
	Attempt        QuizAttempt `json:"attempt"`
	AdditionalData []struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	} `json:"additionaldata"`
	Questions []QuizQuestion `json:"questions"`
}

// QuizQuestion is one question of a review, as Moodle renders it.
type QuizQuestion struct {
	Slot   int64  `json:"slot"`
	Type   string `json:"type"`
	Number string `json:"questionnumber"`
	HTML   string `json:"html"`
	// State is set only when the user may see whether it was right.
	State   string   `json:"state"`
	Status  string   `json:"status"`
	Mark    numText  `json:"mark"`
	MaxMark *float64 `json:"maxmark"`
	Files   []struct {
		Files []struct {
			Name string `json:"filename"`
		} `json:"files"`
	} `json:"responsefileareas"`
}

// ReviewHidden tells whether Moodle refused a review because the quiz
// does not show it now.
func ReviewHidden(err error) bool {
	var me *Error
	return errors.As(err, &me) && (me.Code == "noreview" || me.Code == "noreviewattempt")
}

// numText is a value Moodle sends as a number or as text.
type numText string

func (n *numText) UnmarshalJSON(raw []byte) error {
	*n = numText(strings.Trim(string(raw), `"`))
	if *n == "null" {
		*n = ""
	}
	return nil
}

// Marks of QuestionText while the HTML becomes text: before an icon,
// before a choice's box and around its number. They are private-use
// characters, taken out of the question first.
const (
	markIcon   = "\ue000"
	markChoice = "\ue001"
	markNumber = "\ue002"
)

var (
	reScript   = regexp.MustCompile(`(?is)<(script|style)\b.*?(?:</(?:script|style)\s*>|\z)`)
	reContent  = regexp.MustCompile(`(?i)<div\b[^>]*\bclass="content"[^>]*>`)
	reHistory  = regexp.MustCompile(`(?i)<div\b[^>]*\bclass="history\b[^>]*>`)
	reInput    = regexp.MustCompile(`(?i)<input\b[^>]*>`)
	reSelect   = regexp.MustCompile(`(?is)<select\b[^>]*>(.*?)</select\s*>`)
	reSelected = regexp.MustCompile(`(?is)<option\b[^>]*\sselected\b[^>]*>(.*?)</option\s*>`)
	reTextarea = regexp.MustCompile(`(?is)<textarea\b[^>]*>(.*?)</textarea\s*>`)
	reIcon     = regexp.MustCompile(`(?is)<(?:i|span)\b[^>]*\bclass="(?:[^"]* )?icon\b[^>]*>\s*</(?:i|span)\s*>`)
	reNumber   = regexp.MustCompile(`(?is)<span\b[^>]*\bclass="answernumber"[^>]*>([^<]*)</span\s*>`)
	reTitle    = regexp.MustCompile(`(?i)\btitle="([^"]*)"`)
	reType     = regexp.MustCompile(`(?i)\btype="([^"]*)"`)
	reValue    = regexp.MustCompile(`(?i)\bvalue="([^"]*)"`)
	reChecked  = regexp.MustCompile(`(?i)\schecked\b`)
	reChoice   = regexp.MustCompile(markChoice + `([(\[][x ][)\]])\s*(?:` + markNumber + `([^` + markNumber + `]*)` + markNumber + `\s*)?`)
	reIconGap  = regexp.MustCompile(`\s*` + markIcon)
)

// QuestionText turns a rendered question into text. A form control
// becomes what it shows: "(x)" and "( )" a choice of one, "[x]" and
// "[ ]" of several, "[answer: ...]" a typed or picked answer; an icon
// becomes its title ("[Correct]"), and a gap what was dragged there. The box with number, state and marks
// is left out (they are fields of the answer), and so is the history of
// the attempt's steps.
func QuestionText(s string) string {
	s = strings.NewReplacer(markIcon, "", markChoice, "", markNumber, "").Replace(s)
	s = reScript.ReplaceAllString(s, "")
	if at := reContent.FindStringIndex(s); at != nil {
		s = s[at[1]:]
	}
	if at := reHistory.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	s = placedText(s)
	s = reInput.ReplaceAllStringFunc(s, inputText)
	s = reSelect.ReplaceAllStringFunc(s, func(m string) string {
		return answerText(group(reSelected, m))
	})
	s = reTextarea.ReplaceAllStringFunc(s, func(m string) string { return answerText(group(reTextarea, m)) })
	s = reIcon.ReplaceAllStringFunc(s, func(m string) string {
		if t := strings.TrimSpace(group(reTitle, m)); t != "" {
			return markIcon + "[" + t + "]"
		}
		return ""
	})
	s = reNumber.ReplaceAllString(s, markNumber+"$1"+markNumber)
	s = HTMLText(s)
	s = reChoice.ReplaceAllStringFunc(s, func(m string) string {
		g := reChoice.FindStringSubmatch(m)
		if n := strings.TrimSpace(g[2]); n != "" {
			return g[1] + " " + n + " "
		}
		return g[1] + " "
	})
	s = reIconGap.ReplaceAllString(s, " ")
	return strings.TrimSpace(strings.ReplaceAll(s, markNumber, ""))
}

// group is the first group of re's match in s, or "".
func group(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// answerText is a typed or picked answer (HTML); an empty one says so.
func answerText(answer string) string {
	if strings.TrimSpace(answer) == "" {
		return " [no answer] "
	}
	return " [answer: " + answer + "] "
}

func inputText(tag string) string {
	box := func(on, off string) string {
		if reChecked.MatchString(tag) {
			return markChoice + on
		}
		return markChoice + off
	}
	switch strings.ToLower(group(reType, tag)) {
	case "radio":
		return box("(x)", "( )")
	case "checkbox":
		return box("[x]", "[ ]")
	case "hidden", "submit", "button", "image", "file":
		return ""
	}
	return answerText(group(reValue, tag))
}
