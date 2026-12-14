// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

// answerMeta holds the fields the registry may set on any answer. Every
// output type that has no truncated field of its own embeds it, so a
// trimmed answer (Registry.answer sets truncated) still matches the
// tool's output schema.
type answerMeta struct {
	// Truncated: lists of the answer were cut to fit the output cap, or
	// the tool read only part of what Moodle has.
	Truncated bool `json:"truncated,omitempty"`
}
