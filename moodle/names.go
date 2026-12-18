// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"html"
	"strings"
	"unicode"
)

// Moodle formats the names it answers with format_string
// (core_external\util::format_string, 4.5 and 5.3: course, section,
// module, forum and event names, discussion subjects), which writes "&"
// as "&amp;" and may keep other entities. The decoders answer names as
// the user reads them: plain text with the entities decoded.

// plainNames decodes the HTML entities of names in place.
func plainNames(names ...*string) {
	for _, s := range names {
		if strings.Contains(*s, "&") {
			*s = html.UnescapeString(*s)
		}
	}
}

// UnmarshalJSON reads a course with plain names.
func (c *Course) UnmarshalJSON(b []byte) error {
	type plain Course
	if err := json.Unmarshal(b, (*plain)(c)); err != nil {
		return err
	}
	plainNames(&c.ShortName, &c.FullName)
	return nil
}

// UnmarshalJSON reads an activity with a plain name.
func (a *Activity) UnmarshalJSON(b []byte) error {
	type plain Activity
	if err := json.Unmarshal(b, (*plain)(a)); err != nil {
		return err
	}
	plainNames(&a.Name)
	return nil
}

// UnmarshalJSON reads an assignment with a plain name.
func (a *Assignment) UnmarshalJSON(b []byte) error {
	type plain Assignment
	if err := json.Unmarshal(b, (*plain)(a)); err != nil {
		return err
	}
	plainNames(&a.Name)
	return nil
}

// UnmarshalJSON reads a course module with a plain name.
func (m *CourseModule) UnmarshalJSON(b []byte) error {
	type plain CourseModule
	if err := json.Unmarshal(b, (*plain)(m)); err != nil {
		return err
	}
	plainNames(&m.Name)
	return nil
}

// UnmarshalJSON reads a calendar event with a plain name.
func (e *CalendarEvent) UnmarshalJSON(b []byte) error {
	type plain CalendarEvent
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	plainNames(&e.Name)
	return nil
}

// UnmarshalJSON reads an action event with plain names.
func (e *ActionEvent) UnmarshalJSON(b []byte) error {
	type plain ActionEvent
	if err := json.Unmarshal(b, (*plain)(e)); err != nil {
		return err
	}
	plainNames(&e.Name)
	if e.Course != nil {
		plainNames(&e.Course.FullName)
	}
	return nil
}

// UnmarshalJSON reads course details with plain names.
func (c *CourseInfo) UnmarshalJSON(b []byte) error {
	type plain CourseInfo
	if err := json.Unmarshal(b, (*plain)(c)); err != nil {
		return err
	}
	plainNames(&c.ShortName, &c.FullName, &c.CategoryName)
	return nil
}

// Forum and Discussion are embedded in TrackedForum and
// TrackedDiscussion, so a method of theirs would hide the tracking
// fields: their decoders make the names plain.

// plainForum makes a forum's name plain.
func (f *Forum) plain() { plainNames(&f.Name) }

// plainDiscussion makes a discussion's name and subject plain.
func (d *Discussion) plain() { plainNames(&d.Name, &d.Subject) }

// labelName puts the breaks back into a label's name. Moodle names a
// label after its text through format_string, which strips the tags, so
// paragraphs, lines and list items run together ("Hinweise zur
// KlausurBeachten"); it may shorten the name with "...". When the
// label's text (desc, its HTML) begins with the name's characters, the
// name becomes that text up to the same characters, with a space for each
// block break; any other name stays.
func labelName(name, desc string) string {
	base, cut := strings.CutSuffix(name, "...")
	want := []rune(squeeze(base))
	if len(want) == 0 {
		return name
	}
	spaced := strings.Join(strings.Fields(HTMLText(desc)), " ")
	if !strings.HasPrefix(squeeze(spaced), string(want)) {
		return name
	}
	n, end := 0, len(spaced)
	for i, r := range spaced {
		if n == len(want) {
			end = i
			break
		}
		if !unicode.IsSpace(r) {
			n++
		}
	}
	out := strings.TrimSpace(spaced[:end])
	if cut {
		out += "..."
	}
	return out
}

// squeeze is s without its white space.
func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}
