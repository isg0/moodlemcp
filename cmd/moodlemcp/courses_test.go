// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A course restriction that is set must name courses: junk or an empty
// list is an error, never "every course".
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCoursesFlagIsStrict(t *testing.T) {
	isolate(t)
	site := map[string]string{"MOODLE_URL": "https://moodle.example.org"}
	for _, bad := range []string{"12abc", "1x", "0x10", "1e3", "", " ", ",", "1,,abc", "-1", "0", "99999999999999999999"} {
		if c, err := loadConfig(t.Context(), []string{"--courses", bad}, envOf(site), io.Discard); err == nil {
			t.Errorf("--courses %q accepted: %v", bad, c.Courses)
		}
	}
	c, err := loadConfig(t.Context(), []string{"--courses", " 7, 12 ,9223372036854775807"}, envOf(site), io.Discard)
	if err != nil || !slices.Equal(c.Courses, []int64{7, 12, 9223372036854775807}) {
		t.Errorf("good list: %v %v", c, err)
	}
}

//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestCoursesConfigEmptyIsAnError(t *testing.T) {
	dir := isolate(t)
	path := filepath.Join(dir, "c.json")
	for _, body := range []string{`{"site":"https://x.example.org","courses":[]}`, `{"site":"https://x.example.org","courses":null}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "courses") {
			t.Errorf("%s: %v", body, err)
		}
	}
	_ = os.WriteFile(path, []byte(`{"site":"https://x.example.org","courses":[0]}`), 0o600)
	if _, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard); err == nil {
		t.Error("course id 0 in the config accepted")
	}
	_ = os.WriteFile(path, []byte(`{"site":"https://x.example.org"}`), 0o600)
	if c, err := loadConfig(t.Context(), []string{"--config", path}, envOf(nil), io.Discard); err != nil || c.Courses != nil {
		t.Errorf("no courses key: %v %v", c, err)
	}
}
