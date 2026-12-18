// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"regexp"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// A grade item graded on a scale (Fail, Pass) has a raw grade that is a
// position on the scale, not points. gradereport_user_get_grade_items
// does not say so directly: its scaleid carries the outcome id
// (grade/report/user/classes/report/user.php sets scaleid from
// outcomeid, in 4.5 and 5.3). The range does: Moodle formats it with
// grade_format_gradevalue_real, which gives a scale item's words and a
// value item's numbers (lib/gradelib.php), joined by an en dash
// (grade_item::get_formatted_range). Without a range (the report hides
// it) and without a known maximum, a grade Moodle shows as words ("not
// ok") is taken for a scale too: a value item shows digits there.

// reNumber is a formatted grade value: digits with a sign, decimal and
// thousands separators of any language.
var reNumber = regexp.MustCompile(`^[-+−]?[\d\s.,'’\x{00A0}\x{202F}]*\d[\d\s.,'’\x{00A0}\x{202F}]*$`)

// isScale tells a grade item graded on a scale by its formatted range,
// or, without range and maximum, by a formatted grade without digits.
func isScale(g moodle.GradeItem) bool {
	r := moodle.HTMLText(g.RangeFormatted)
	lo, hi, ok := strings.Cut(r, "–")
	if !ok {
		return r == "" && g.GradeMax == nil && g.GradeRaw != nil && wordGrade(g.GradeFormatted)
	}
	lo, hi = strings.TrimSpace(lo), strings.TrimSpace(hi)
	return lo != "" && hi != "" && (!reNumber.MatchString(lo) || !reNumber.MatchString(hi))
}

// wordGrade tells a formatted grade made of words: text, but no digit
// and not the "-" of an ungraded item.
func wordGrade(formatted string) bool {
	t := moodle.HTMLText(formatted)
	return t != "" && t != "-" && !strings.ContainsAny(t, "0123456789")
}
