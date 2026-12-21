// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// The download summary gives sizes in MB of 1<<20 bytes: 1.5 MiB written
// reads "1.5 MB written", and a dry run of 2 MiB "2.0 MB to fetch". The
// user decides on that figure whether to fetch a course's files.
func TestDownloadSummaryMegabytes(t *testing.T) {
	t.Parallel()
	var out, errs strings.Builder
	if code := printDownload(&out, &errs, []byte(`{"folder":".","totals":{"new":1},"bytes":{"written":1572864}}`), "/data"); code != 0 ||
		!strings.Contains(out.String(), "1 new (1.5 MB written)") {
		t.Errorf("written: %d %s", code, out.String())
	}
	out.Reset()
	if code := printDownload(&out, &errs, []byte(`{"folder":".","dryRun":true,"totals":{"new":1},"bytes":{"planned":2097152}}`), "/data"); code != 0 ||
		!strings.Contains(out.String(), "(dry run, 2.0 MB to fetch)") {
		t.Errorf("dry run: %d %s", code, out.String())
	}
}

// The Markdown line shows whenever a Markdown file was written, left
// unchanged or skipped, also when only one count is set, and not at all
// when every count is zero: a skipped conversion must not go unmentioned,
// and an all-zero line is noise.
func TestDownloadSummaryMarkdownLine(t *testing.T) {
	t.Parallel()
	for md, want := range map[string]string{
		`{"written":0,"unchanged":0,"skipped":1}`: "Markdown files: 0 written, 0 unchanged, 1 skipped",
		`{"written":0,"unchanged":1,"skipped":0}`: "Markdown files: 0 written, 1 unchanged, 0 skipped",
		`{"written":0,"unchanged":0,"skipped":0}`: "",
	} {
		var out, errs strings.Builder
		printDownload(&out, &errs, []byte(`{"folder":".","totals":{},"markdown":`+md+`}`), "/data")
		got := strings.Contains(out.String(), "Markdown files:")
		if got != (want != "") || want != "" && !strings.Contains(out.String(), want) {
			t.Errorf("%s:\n%s", md, out.String())
		}
	}
}

// Course 0 is no course filter: "moodlemcp download" without --course
// must not ask the tool for course 0, which matches no course.
func TestDownloadWithoutCourseSendsNoCourse(t *testing.T) {
	t.Parallel()
	if got := string((&downloadFlags{}).args()); strings.Contains(got, "courseId") {
		t.Errorf("no --course: %s", got)
	}
}

// A graph run prints its note when it has one and no empty line when it
// has none: the note says what to do next (here, run again later).
func TestGraphNoteLine(t *testing.T) {
	t.Parallel()
	var out, errs strings.Builder
	printGraph(&out, &errs, tools.ToolGraphSync, []byte(`{"counts":{},"note":"Run it again to read the outlines left."}`), "/d")
	if !strings.Contains(out.String(), "Run it again to read the outlines left.\n") {
		t.Errorf("note missing:\n%s", out.String())
	}
	out.Reset()
	printGraph(&out, &errs, tools.ToolGraphExport, []byte(`{"folder":"graph/export","written":1}`), "/d")
	if strings.Contains(out.String(), "\n\n") || strings.HasPrefix(out.String(), "\n") {
		t.Errorf("an empty line without a note:\n%q", out.String())
	}
}
