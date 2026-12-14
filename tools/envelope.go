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
