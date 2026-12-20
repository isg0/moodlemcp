// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"net/url"
	"testing"
)

// A whole course's contents have no module id to compare the answer
// with; only a request narrowed to one module (the cmid option) does.
// Comparing ids on a plain contents request would refuse good answers.
func TestContentsComparesIDsOnlyForOneModule(t *testing.T) {
	t.Parallel()
	whole := Req{Function: FnContents, Params: url.Values{"courseid": {"5"}}}
	if comparesIDs(whole) {
		t.Error("a whole course's contents compare module ids")
	}
	one := Req{Function: FnContents, Params: url.Values{
		"courseid":          {"5"},
		"options[0][name]":  {"cmid"},
		"options[0][value]": {"7"},
	}}
	if !comparesIDs(one) {
		t.Error("contents narrowed to one module do not compare its id")
	}
}
