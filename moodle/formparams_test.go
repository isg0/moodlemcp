// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// A refused argument name is never quoted back: the error names its
// place, not the text the caller sent.
func TestFormParamsErrorsDoNotQuoteNames(t *testing.T) {
	t.Parallel()
	const planted = "evil<script>name"
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"a": 1.0, planted: 2.0}, "argument 2"},
		{map[string]any{"courseid": map[string]any{planted: 1.0}}, "inside argument 1"},
		{map[string]any{"x": []any{map[string]any{planted: 1}}}, "inside argument 1"},
	}
	for _, c := range cases {
		_, err := moodle.FormParams(c.args)
		if err == nil {
			t.Fatalf("FormParams(%v) accepted a bad name", c.args)
		}
		if strings.Contains(err.Error(), "evil") || strings.Contains(err.Error(), "script") {
			t.Errorf("error quotes the name: %q", err)
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("error %q does not name the place %q", err, c.want)
		}
	}
}
