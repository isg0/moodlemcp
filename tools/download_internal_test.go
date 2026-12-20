// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/moodle"
)

func TestFileKind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ file, activity, section, want string }{
		{"Lösung zu Blatt 3.pdf", "", "", kindSolution},
		{"blatt3.pdf", "", "", kindSheet},
		{"x.pdf", "Übungsblatt 4", "", kindSheet},
		{"x.pdf", "", "Vorlesungsfolien", kindSlides},
		{"talk.odp", "Misc", "Week 1", kindSlides},
		{"Skript_v2.pdf", "", "", kindScript},
		{"data.csv", "Misc", "Week 1", kindOther},
	} {
		if got := fileKind(tc.file, tc.activity, tc.section); got != tc.want {
			t.Errorf("fileKind(%q, %q, %q) = %q, want %q", tc.file, tc.activity, tc.section, got, tc.want)
		}
	}
}

func TestParseSinceAndInto(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int64{"2026-12-14T09:30:00Z": 1797240600, "2026-12-14T09:30+00:00": 1797240600} {
		if got, err := parseSinceAny(in); err != nil || got != want {
			t.Errorf("parseSinceAny(%q) = %d, %v", in, got, err)
		}
	}
	if _, err := parseSinceAny("2026-13-45"); !errors.Is(err, errSince) {
		t.Errorf("a bad date: %v", err)
	}
	for _, bad := range []string{"a/./b", "..", "C:x", `\abs`} {
		if _, err := intoParts(bad); !errors.Is(err, errInto) {
			t.Errorf("intoParts(%q): %v", bad, err)
		}
	}
	if got, err := intoParts(` WS26\exam//CON `); err != nil || strings.Join(got, "/") != "WS26/exam/_CON" {
		t.Errorf("intoParts: %v %v", got, err)
	}
}

func TestDownloadReasons(t *testing.T) {
	t.Parallel()
	pe := &fs.PathError{Op: "open", Path: "/secret/path", Err: fs.ErrPermission}
	for err, want := range map[error]string{
		datadir.ErrSymlink:    datadir.ErrSymlink.Error(),
		pe:                    "the file could not be read or written in the data folder (open)",
		errors.New("strange"): "the data folder could not be read or written",
	} {
		if got := diskReason(err); got != want {
			t.Errorf("diskReason(%v) = %q", err, got)
		}
	}
	for err, want := range map[error]string{
		moodle.ErrFileMissing: moodle.ErrFileMissing.Msg,
		pe:                    "the file could not be read or written in the data folder (open)",
		datadir.ErrExist:      datadir.ErrExist.Error(),
		errors.New("strange"): "Moodle could not be reached; try again later",
	} {
		if got := fetchReason(err); got != want || strings.Contains(got, "/secret") {
			t.Errorf("fetchReason(%v) = %q", err, got)
		}
	}
}

func TestSizeTextAndPlural(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]string{12: "12 bytes", 1023: "1023 bytes", 1 << 10: "1.0 KB", 2048: "2.0 KB", 1 << 20: "1.0 MB", 3 << 20: "3.0 MB"} {
		if got := sizeText(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
	if plural(1, "file") != "1 file" || plural(2, "file") != "2 files" {
		t.Error("plural")
	}
}

// The approved folders a server remembers are capped; one past the cap is
// asked for again.
func TestApprovalsAreCapped(t *testing.T) {
	t.Parallel()
	r := &Registry{}
	for i := range maxApprovals + 1 {
		r.approve(strconv.Itoa(i))
	}
	if len(r.approved) != maxApprovals || r.approved[strconv.Itoa(maxApprovals)] {
		t.Errorf("%d approvals kept, cap %d", len(r.approved), maxApprovals)
	}
}
