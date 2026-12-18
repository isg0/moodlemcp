// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

// Course contents decode leniently: real sites send types the web
// service description does not promise (an empty PHP array where an
// object is due, a number as text), and one such field must not cost the
// whole course. A field that does not fit keeps its zero value and its
// name is kept in the value's bad field; Problems lists them so a tool can
// say what it left out.

// lenient decodes a JSON object into the struct v points to, field by
// field; it returns the json names of the fields that did not fit.
func lenient(data []byte, v any) ([]string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	rv := reflect.ValueOf(v).Elem()
	rt := rv.Type()
	var bad []string
	for i := range rt.NumField() {
		f := rt.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || name == "" || name == "-" {
			continue
		}
		if raw, ok := m[name]; ok && json.Unmarshal(raw, rv.Field(i).Addr().Interface()) != nil {
			rv.Field(i).SetZero() // a failed decode can leave a half-built pointer
			bad = append(bad, name)
		}
	}
	return bad, nil
}

// joinBad prefixes comma-joined field names and joins them sorted and
// without repeats.
func joinBad(prefix string, names ...string) string {
	var out []string
	for _, n := range names {
		for p := range strings.SplitSeq(n, ",") {
			if p != "" {
				out = append(out, prefix+p)
			}
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ",")
}

// UnmarshalJSON reads a file leniently.
func (f *File) UnmarshalJSON(b []byte) error {
	type plain File
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		p = plain{}
		bad, lerr := lenient(b, &p)
		if lerr != nil {
			return lerr
		}
		p.bad = joinBad("contents.", bad...)
	}
	*f = File(p)
	return nil
}

// UnmarshalJSON reads an activity date leniently.
func (d *ActivityDate) UnmarshalJSON(b []byte) error {
	type plain ActivityDate
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		p = plain{}
		bad, lerr := lenient(b, &p)
		if lerr != nil {
			return lerr
		}
		p.bad = joinBad("dates.", bad...)
	}
	*d = ActivityDate(p)
	return nil
}

// UnmarshalJSON reads a module leniently: a field that does not fit
// (completiondata sent as [], a number as text) is left out, the module
// stays.
func (m *Module) UnmarshalJSON(b []byte) error {
	type plain Module
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		p = plain{}
		bad, lerr := lenient(b, &p)
		if lerr != nil {
			return lerr
		}
		p.bad = joinBad("", bad...)
	}
	*m = Module(p)
	plainNames(&m.Name)
	if m.ModName == "label" && m.Description != "" {
		m.Name = labelName(m.Name, m.Description)
	}
	parts := []string{m.bad}
	for _, f := range m.Contents {
		parts = append(parts, f.bad)
	}
	for _, d := range m.Dates {
		parts = append(parts, d.bad)
	}
	m.bad = joinBad("", parts...)
	return nil
}

// UnmarshalJSON reads a section leniently.
func (s *Section) UnmarshalJSON(b []byte) error {
	type plain Section
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		p = plain{}
		bad, lerr := lenient(b, &p)
		if lerr != nil {
			return lerr
		}
		p.bad = joinBad("section.", bad...)
	}
	*s = Section(p)
	plainNames(&s.Name)
	parts := []string{s.bad}
	for _, m := range s.Modules {
		parts = append(parts, m.bad)
	}
	s.bad = joinBad("", parts...)
	return nil
}

// Problems lists the fields of the sections that did not fit and were
// left out ("completiondata", "dates.timestamp"); nil when all fit.
func Problems(secs []Section) []string {
	parts := make([]string, 0, len(secs))
	for _, s := range secs {
		parts = append(parts, s.bad)
	}
	if j := joinBad("", parts...); j != "" {
		return strings.Split(j, ",")
	}
	return nil
}

// DecodeSections reads a core_course_get_contents answer: a list of
// sections (external_multiple_structure, which Moodle always sends as a
// JSON list) with the lenient fields; an unreadable answer names where it
// broke.
func DecodeSections(r Res) ([]Section, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	var secs []Section
	if err := json.Unmarshal(r.Raw, &secs); err != nil {
		return nil, unreadable(r.Function, err)
	}
	return secs, nil
}
