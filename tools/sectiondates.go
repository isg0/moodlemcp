// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/moodle"
)

// Section dates answer "what is this week" and "when is the next
// lecture" from the course contents. Moodle declares no dates for a
// section (core_course_get_contents, 4.5 and 5.3); they come from:
//   - the weekly course format: section n is the n-th week from the course
//     start (course/format/weeks/lib.php get_section_dates: the start in the
//     user's zone plus 7 days per section; a course with relative dates
//     starts on the user's enrolment, which the answer cannot tell);
//   - else dates in the section's name: "12.11.2026", "12.11." (day or
//     month with two digits, so "1.2. Sorting" is no date), "2026-11-12",
//     "12 November", "12. November 2026", "November 12", or a calendar
//     week "KW 45" (ISO week, Monday to Sunday): one date is that day, two
//     or more a range from the first to the last. A dotted date without a
//     year right after a chapter word ("Kapitel 2.10.") is a chapter.
//
// A delegated section (a subsection, component mod_subsection in
// core_course_get_contents of 4.5 and 5.3) is no week of the weekly
// format: its number counts after the course's weeks, so it gets dates
// from its name only.

// Where a section's dates come from.
const (
	datesWeeks = "weeks format"
	datesName  = "name"
)

// sectionDates are the dates of one section: from its first minute to its
// last, and where they come from.
type sectionDates struct {
	from, to time.Time
	source   string
}

// monthWords name the months in English and German, by their first
// letters (as Moodle's strftimedateshort writes them) or in full.
var monthWords = map[string]time.Month{
	"jan": time.January, "januar": time.January, "january": time.January,
	"feb": time.February, "februar": time.February, "february": time.February,
	"mar": time.March, "march": time.March, "mär": time.March, "märz": time.March, "maerz": time.March,
	"apr": time.April, "april": time.April, "mai": time.May, "may": time.May,
	"jun": time.June, "juni": time.June, "june": time.June, "jul": time.July, "juli": time.July, "july": time.July,
	"aug": time.August, "august": time.August, "sep": time.September, "sept": time.September, "september": time.September,
	"okt": time.October, "oktober": time.October, "oct": time.October, "october": time.October,
	"nov": time.November, "november": time.November, "dez": time.December, "dezember": time.December,
	"dec": time.December, "december": time.December,
}

const monthAlt = `(januar|january|jan|februar|february|feb|märz|maerz|mär|march|mar|april|apr|mai|may|juni|june|jun|juli|july|jul|` +
	`august|aug|september|sept|sep|oktober|october|okt|oct|november|nov|dezember|december|dez|dec)`

// The date patterns, in the order they are tried; a later one never
// takes a part of the name an earlier one read. The character before a
// date is checked apart (nameDatePattern.before): Go's regexp has no
// look-behind, and a pattern that took that character would eat the
// separator the next date needs ("12.11.-18.11.").
var (
	isoDate      = regexp.MustCompile(`(\d{4})-(\d{2})-(\d{2})(?:$|[^\d])`)
	dottedDate   = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4}|\d{2})?(?:$|[^\d])`)
	dayMonth     = regexp.MustCompile(`(?i)(\d{1,2})\.?\s+` + monthAlt + `(\.)?(?:\s+(\d{4}))?(?:$|[^\d\p{L}'’])`)
	monthDay     = regexp.MustCompile(`(?i)` + monthAlt + `(\.)?\s+(\d{1,2})(?:st|nd|rd|th)?(?:,?\s+(\d{4}))?(?:$|[^\d\p{L}'’])`)
	calWeek      = regexp.MustCompile(`(?i)(?:kw|kalenderwoche)\.?\s*(\d{1,2})(?:\s*/\s*(\d{4}))?(?:$|[^\d\p{L}])`)
	datePatterns = []nameDatePattern{
		{isoDate, notDigit}, {dottedDate, func(r rune) bool { return notDigit(r) && r != '.' }},
		{dayMonth, notWord}, {monthDay, notWord}, {calWeek, notWord},
	}
)

// nameDatePattern is a date pattern and the characters it may follow.
type nameDatePattern struct {
	re     *regexp.Regexp
	before func(rune) bool
}

func notDigit(r rune) bool { return !unicode.IsDigit(r) }

func notWord(r rune) bool { return !unicode.IsDigit(r) && !unicode.IsLetter(r) }

// chapterWord ends in a word that numbers chapters or sections: a dotted
// date without a year after it is a number. Exercise words (Übung, Blatt)
// are left out: "Übung 12.11." is a session on that day.
var chapterWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:kapitel|kap|chapter|ch|abschnitt|section|sektion|teil|part|unit|einheit|` +
	`lektion|lesson|nr|no|§)\.?\s*$`)

// nameDate is a date read in a name: its place, and the year when the
// name gives one (0 otherwise).
type nameDate struct {
	at, end   int
	year, day int
	month     time.Month
	hasYear   bool
	// week is a calendar week (ISO 8601, 1 to 53); day and month are
	// then unused.
	week int
}

// datesInName reads the dates of a section name in their order.
func datesInName(name string) []nameDate {
	var found []nameDate
	taken := func(a, b int) bool {
		return slices.ContainsFunc(found, func(d nameDate) bool { return a < d.end && d.at < b })
	}
	for i, p := range datePatterns {
		for _, m := range p.re.FindAllStringSubmatchIndex(name, -1) {
			if m[0] > 0 {
				if r, _ := utf8.DecodeLastRuneInString(name[:m[0]]); !p.before(r) {
					continue
				}
			}
			group := func(k int) string {
				if m[2*k] < 0 {
					return ""
				}
				return name[m[2*k]:m[2*k+1]]
			}
			var d nameDate
			var ok bool
			switch i {
			case 0:
				d, ok = numericDate(group(1), group(2), group(3), false)
			case 1:
				if group(3) == "" && (len(group(1)) < 2 && len(group(2)) < 2 || chapterWord.MatchString(name[:m[0]])) {
					continue // "1.2." and "Kapitel 2.10." are chapters, not dates
				}
				d, ok = numericDate(group(3), group(2), group(1), true)
			case 2:
				d, ok = wordDate(group(4), group(2), group(1), group(3) != "")
			case 3:
				d, ok = wordDate(group(4), group(1), group(3), group(2) != "")
			case 4:
				d, ok = weekDate(group(2), group(1))
			}
			if !ok || taken(m[0], m[1]) {
				continue
			}
			d.at, d.end = m[0], m[1]
			found = append(found, d)
		}
	}
	slices.SortFunc(found, func(a, b nameDate) int { return a.at - b.at })
	return found
}

// numericDate is a date of digits; short years are 20xx.
func numericDate(y, m, d string, shortYear bool) (nameDate, bool) {
	month, _ := strconv.Atoi(m)
	day, _ := strconv.Atoi(d)
	out := nameDate{month: time.Month(month), day: day}
	if y != "" {
		out.year, _ = strconv.Atoi(y)
		if shortYear && len(y) == 2 {
			out.year += 2000
		}
		out.hasYear = true
	}
	return out, valid(out)
}

// englishMonths are the month words that are English (alone or also
// German): words such as "may", "march" or "jan" are also ordinary words
// or names in English text ("week 3 may be canceled").
var englishMonths = map[string]bool{
	"jan": true, "january": true, "feb": true, "february": true, "mar": true, "march": true, "apr": true, "april": true,
	"may": true, "jun": true, "june": true, "jul": true, "july": true, "aug": true, "august": true, "sep": true,
	"sept": true, "september": true, "oct": true, "october": true, "nov": true, "november": true, "dec": true, "december": true,
}

// wordDate is a date with the month's name; dotted tells that a period
// follows the month word. An English month word in lower case is a month
// only with a period or a year after it.
func wordDate(y, month, d string, dotted bool) (nameDate, bool) {
	lower := strings.ToLower(month)
	mo, ok := monthWords[lower]
	if !ok {
		return nameDate{}, false
	}
	if englishMonths[lower] && month == lower && !dotted && y == "" {
		return nameDate{}, false
	}
	day, _ := strconv.Atoi(d)
	out := nameDate{month: mo, day: day}
	if y != "" {
		out.year, _ = strconv.Atoi(y)
		out.hasYear = true
	}
	return out, valid(out)
}

// weekDate is a calendar week, with or without its year.
func weekDate(y, w string) (nameDate, bool) {
	week, _ := strconv.Atoi(w)
	out := nameDate{week: week}
	if y != "" {
		out.year, _ = strconv.Atoi(y)
		out.hasYear = true
		if out.year < 2000 || out.year > 2099 {
			return out, false
		}
		_, last := weekMonday(out.year, week).AddDate(0, 0, 3).ISOWeek()
		return out, week >= 1 && last == week
	}
	return out, week >= 1 && week <= 53
}

// weekMonday is the Monday of ISO week w of year y (UTC date); week 1
// holds January 4. Week 53 of a year with 52 weeks is week 1 of the next.
func weekMonday(y, w int) time.Time {
	jan4 := time.Date(y, time.January, 4, 0, 0, 0, 0, time.UTC)
	back := (int(jan4.Weekday()) + 6) % 7
	return jan4.AddDate(0, 0, 7*(w-1)-back)
}

// valid tells whether the day exists (in a leap year for 29 February
// without a year).
func valid(d nameDate) bool {
	y := d.year
	if !d.hasYear {
		y = 2028
	}
	if d.month < 1 || d.month > 12 || d.day < 1 || y < 2000 || y > 2099 {
		return false
	}
	t := time.Date(y, d.month, d.day, 0, 0, 0, 0, time.UTC)
	return t.Day() == d.day
}

// nameRange is a section's dates from its name, in loc: a date without a
// year is the one closest after ref less two months (a course's dates lie
// after its start); a range ends on its last date, a year later if that
// falls before its first.
func nameRange(name string, ref time.Time, loc *time.Location) (sectionDates, bool) {
	ds := datesInName(name)
	if len(ds) == 0 {
		return sectionDates{}, false
	}
	at := func(d nameDate, y int) time.Time {
		if d.week > 0 {
			return weekMonday(y, d.week)
		}
		return time.Date(y, d.month, d.day, 0, 0, 0, 0, time.UTC)
	}
	day := func(d nameDate) time.Time {
		y := d.year
		if !d.hasYear {
			y = ref.Year()
			if at(d, y).Before(ref.AddDate(0, -2, 0)) {
				y++
			}
		}
		return at(d, y)
	}
	first, last := day(ds[0]), day(ds[len(ds)-1])
	if ds[len(ds)-1].week > 0 {
		last = last.AddDate(0, 0, 6) // a week ends on its Sunday
	}
	if last.Before(first) {
		last = last.AddDate(1, 0, 0)
	}
	from := dayStart(first.Year(), first.Month(), first.Day(), loc)
	next := last.AddDate(0, 0, 1)
	to := dayStart(next.Year(), next.Month(), next.Day(), loc).Add(-time.Minute)
	return sectionDates{from: from, to: to, source: datesName}, true
}

// weekRange is section n's week in the weekly format: from the course
// start in loc plus 7 days per section after the first.
func weekRange(start int64, n int, loc *time.Location) (sectionDates, bool) {
	if start <= 0 || n < 1 {
		return sectionDates{}, false
	}
	from := time.Unix(start, 0).In(loc).AddDate(0, 0, 7*(n-1))
	return sectionDates{from: from, to: from.AddDate(0, 0, 7).Add(-time.Minute), source: datesWeeks}, true
}

// datesOf are a section's dates: by the weekly format (not for a
// delegated section), else by its name;
// ref is the course start or, unknown, half a year before now.
func datesOf(s moodle.Section, info *moodle.CourseInfo, now time.Time, loc *time.Location) (sectionDates, bool) {
	if info != nil && info.Format == "weeks" && s.Component == "" {
		return weekRange(info.StartDate, s.Section, loc)
	}
	ref := now.AddDate(0, -6, 0)
	if info != nil && info.StartDate > 0 {
		ref = time.Unix(info.StartDate, 0).In(loc)
	}
	return nameRange(s.Name, ref, loc)
}

// courseInfo reads one course's details (format, start, marker); nil
// with the error when they cannot be read.
func (c *call) courseInfo(courseID int64) (*moodle.CourseInfo, error) {
	infos, err := c.courseInfos([]int64{courseID})
	if err != nil {
		return nil, err
	}
	info, ok := infos[courseID]
	if !ok {
		return nil, nil
	}
	return &info, nil
}

// datedSection gives a section of an answer its dates, current and
// highlighted.
func (c *call) datedSection(sec *contentSection, s moodle.Section, info *moodle.CourseInfo, now time.Time) {
	loc := c.location()
	if d, ok := datesOf(s, info, now, loc); ok {
		sec.Starts, sec.Ends, sec.DatesFrom = ptr(stamp(d.from.In(loc))), ptr(stamp(d.to.In(loc))), d.source
		sec.Current = !now.Before(d.from) && now.Before(d.to.Add(time.Minute))
	}
	sec.Highlighted = info != nil && info.Marker > 0 && info.Marker == s.Section
}
