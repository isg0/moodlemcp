// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// Moodle sends names HTML-escaped. Action events (what is due) and
// course details must reach the user as plain text, or a deadline reads
// "Q &amp; A"; a malformed answer must still fail.
func TestActionEventAndCourseNamesArePlain(t *testing.T) {
	t.Parallel()
	var e moodle.ActionEvent
	raw := `{"id":1,"name":"Q &amp; A due","course":{"id":2,"fullname":"Logic &amp; Sets"}}`
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	if e.Name != "Q & A due" || e.Course == nil || e.Course.FullName != "Logic & Sets" {
		t.Errorf("event = %q, course %+v; want plain names", e.Name, e.Course)
	}
	if err := json.Unmarshal([]byte(`{"id":"x"}`), new(moodle.ActionEvent)); err == nil {
		t.Error("a malformed action event decoded without an error")
	}

	var c moodle.CourseInfo
	raw = `{"id":3,"shortname":"L&amp;S","fullname":"Logic &amp; Sets","categoryname":"Math &lt;BA&gt;"}`
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatal(err)
	}
	if c.ShortName != "L&S" || c.FullName != "Logic & Sets" || c.CategoryName != "Math <BA>" {
		t.Errorf("course = %q, %q, %q; want plain names", c.ShortName, c.FullName, c.CategoryName)
	}
	if err := json.Unmarshal([]byte(`{"id":"x"}`), new(moodle.CourseInfo)); err == nil {
		t.Error("malformed course details decoded without an error")
	}
}
