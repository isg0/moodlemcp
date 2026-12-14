// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"unicode/utf8"

	"github.com/isg0/moodlemcp/moodle"
)

// answerMeta holds the fields the registry may set on any answer. Every
// output type that has no truncated field of its own embeds it, so a
// trimmed answer (Registry.answer sets truncated) still matches the
// tool's output schema.
type answerMeta struct {
	// Truncated: lists of the answer were cut to fit the output cap, or
	// the tool read only part of what Moodle has.
	Truncated bool `json:"truncated,omitempty"`
}

// clipText is the plain text of html cut to n runes, and whether it was
// cut (n 0 leaves out any text).
func clipText(html string, n int) (string, bool) {
	whole := moodle.HTMLText(html)
	if utf8.RuneCountInString(whole) <= n {
		return whole, false
	}
	return moodle.Clip(whole, n), true
}

// readErrors are the fields of an answer that some of its reads may have
// failed for. A read that failed never looks like "nothing there": the
// answer is incomplete and errors names what was not read (item-level
// error fields stay as they are).
type readErrors struct {
	Errors     []string `json:"errors,omitempty"`
	Incomplete bool     `json:"incomplete,omitempty"`
}

// failed records the problems of an answer.
func (r *readErrors) failed(p problems) { r.Errors, r.Incomplete = p, p.any() }
