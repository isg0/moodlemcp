// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Meeting passcodes leave every answer by default: as a query parameter
// of a link and as "Passcode: ..." in text. The keeping variant leaves
// them (an explicit request), but never a token.
func TestPasscodesAreRedactedByDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, gone, stays string }{
		{"https://meet.example/j/123?pwd=abcDEF123", "abcDEF123", "https://meet.example/j/123"},
		{"https://meet.example/j/123?passcode=xyz789&uname=a", "xyz789", "uname=a"},
		{"https://meet.example/j/1?PWD=s3cret", "s3cret", "meet.example/j/1"},
		{"Join: https://meet.example/j/9?pwd=Q1w2E3 today", "Q1w2E3", "today"},
		{"Kenncode: 482913", "482913", "Kenncode"},
		{"Passcode: abc123, see you", "abc123", "see you"},
		{"Meeting-Passwort: 55aa77", "55aa77", "Meeting-Passwort"},
		{"Password: hunter2x", "hunter2x", "Password"},
		{"pwd=zz9911 in text", "zz9911", "in text"},
	} {
		got := moodle.RedactString(tc.in)
		if strings.Contains(got, tc.gone) || !strings.Contains(got, tc.stays) {
			t.Errorf("RedactString(%q) = %q", tc.in, got)
		}
		v := moodle.RedactValue(map[string]any{"x": tc.in})
		if s := v.(map[string]any)["x"].(string); strings.Contains(s, tc.gone) {
			t.Errorf("RedactValue(%q) = %q", tc.in, s)
		}
		keep := moodle.RedactValueKeepPasscodes(map[string]any{"x": tc.in})
		if s := keep.(map[string]any)["x"].(string); !strings.Contains(s, tc.gone) {
			t.Errorf("RedactValueKeepPasscodes(%q) = %q", tc.in, s)
		}
	}
	if got := moodle.RedactURL("https://meet.example/j/1?pwd=abc"); strings.Contains(got, "abc") {
		t.Errorf("RedactURL = %q", got)
	}
	if got := moodle.RedactURLKeepPasscodes("https://meet.example/j/1?pwd=abc&token=T0KEN"); !strings.Contains(got, "pwd=abc") ||
		strings.Contains(got, "T0KEN") {
		t.Errorf("RedactURLKeepPasscodes = %q", got)
	}
	keep := moodle.RedactValueKeepPasscodes(map[string]any{"u": "https://m.example/x?wstoken=SECRETSECRET&pwd=a1", "token": "x"}, "SECRETSECRET")
	m := keep.(map[string]any)
	if _, ok := m["token"]; ok || strings.Contains(m["u"].(string), "SECRETSECRET") || !strings.Contains(m["u"].(string), "pwd=a1") {
		t.Errorf("the keeping variant: %v", m)
	}
	// In HTML the value ends at a tag, quote or entity: the markup after
	// it stays whole.
	for _, tc := range []struct{ in, want string }{
		{"<div><span>Passwort: abc</span></div>", "<div><span>Passwort: [redacted]</span></div>"},
		{`<p>Kenncode: 4829&nbsp;bis Freitag</p>`, `<p>Kenncode: [redacted]&nbsp;bis Freitag</p>`},
		{`<a title="Passcode: x1y2">link</a>`, `<a title="Passcode: [redacted]">link</a>`},
		{"Passcode: q9'w", "Passcode: [redacted]'w"},
	} {
		if got := moodle.RedactString(tc.in); got != tc.want {
			t.Errorf("RedactString(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if got := moodle.RedactString(tc.want); got != tc.want {
			t.Errorf("a second pass changes %q to %q", tc.want, got)
		}
	}
	// Words that only look like the labels stay.
	for _, s := range []string{"Passwort vergessen?", "the password policy", "https://m.example/mod/url/view.php?id=4"} {
		if got := moodle.RedactString(s); got != s {
			t.Errorf("RedactString(%q) = %q", s, got)
		}
	}
}

// A denied read names its real reason: an area the generic call never
// reaches, or a credential, not "writes" for a word in its name.
func TestDeniedReasonNamesTheArea(t *testing.T) {
	t.Parallel()
	for fn, want := range map[string]string{
		"core_enrol_get_course_enrolment_methods":  "area enrol", //nolint:misspell // British on purpose: Moodle function name
		"message_popup_get_popup_notifications":    "area message",
		"message_airnotifier_is_system_configured": "area message",
		"core_course_delete_courses":               "writes",
	} {
		if got := moodle.DeniedReason(fn); !strings.Contains(got, want) {
			t.Errorf("DeniedReason(%s) = %q, want %q", fn, got, want)
		}
	}
}
