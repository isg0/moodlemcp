// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"html"
	"net/url"
	"strings"
	"testing"
)

// A secret also goes in the forms a page or a link writes it in: escaped
// for a URL query and escaped for HTML.
func TestRedactEscapedFormsOfASecret(t *testing.T) {
	t.Parallel()
	const sec = `ab+cd/ef=gh&ij<k>"l'm` //nolint:gosec // a fake secret, the test data of redaction
	for _, form := range []string{sec, url.QueryEscape(sec), html.EscapeString(sec), url.PathEscape(sec)} {
		got := RedactString("before "+form+" after", sec)
		if strings.Contains(got, form) {
			t.Errorf("the form %q survived: %q", form, got)
		}
	}
}

// Every name that steers the web service or names a credential is
// refused as an argument, also inside a nested argument.
func TestTokenParamRefusesMoodleWSNames(t *testing.T) {
	t.Parallel()
	for _, k := range []string{
		"moodlewssettingfilter", "moodlewssettingraw", "MOODLEWSSETTINGLANG", "wstokenx", "wstoken_extra",
		"options[0][wstoken]", "a[token]", "a[b][moodlewsrestformat]", "a[wsfunction]", "x[0][privatekey]",
	} {
		if !TokenParam(k) {
			t.Errorf("TokenParam(%s) = false", k)
		}
	}
	for _, k := range []string{"courseid", "options[0][name]", "events[courseids][0]", "wsx", "moodle"} {
		if TokenParam(k) {
			t.Errorf("TokenParam(%s) = true", k)
		}
	}
}

// Text without a name=value pair and a link without a query or a token
// file path are handed back without work.
//
//nolint:paralleltest // testing.AllocsPerRun panics in a parallel test
func TestRedactSkipsTextWithoutPairsOrQuery(t *testing.T) {
	if raceOn {
		t.Skip("allocation counts need the race detector off")
	}
	for _, s := range []string{
		"https://moodle.example.org/course/view.php",
		"a = b, 1 == 1 and x => y",
		"see https://moodle.example.org/mod/page/view.php for = details",
	} {
		if n := testing.AllocsPerRun(5, func() { clipped = RedactString(s) }); n != 0 {
			t.Errorf("%.0f allocations for %q", n, s)
		}
		if got := RedactString(s); got != s {
			t.Errorf("RedactString(%q) = %q", s, got)
		}
	}
	// Credentials in a user part are still taken out.
	if got := RedactString("https://user:pw@moodle.example.org/x"); strings.Contains(got, "pw") {
		t.Errorf("user part kept: %q", got)
	}
}
