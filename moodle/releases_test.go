// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

func TestFetchReleases(t *testing.T) {
	t.Parallel()
	status, body := http.StatusOK, `[{"ref":"refs/tags/v5.3.2"},{"ref":"refs/tags/v4.5.17"},{"ref":"refs/tags/v4.5.9"},
		{"ref":"refs/tags/v5.4.0-beta"},{"ref":"refs/tags/v4.5"},{"ref":"refs/heads/v9.9.9"}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != "moodlemcp" || r.Header.Get("Authorization") != "" {
			t.Errorf("request headers: %v", r.Header)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	got, err := moodle.FetchReleases(t.Context(), srv.Client(), srv.URL)
	if want := []moodle.Release{{Major: 4, Minor: 5, Patch: 9}, {Major: 4, Minor: 5, Patch: 17}, {Major: 5, Minor: 3, Patch: 2}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("releases = %v, %v, want %v", got, err, want)
	}
	body = `{"message":"no"}`
	if _, err := moodle.FetchReleases(t.Context(), srv.Client(), srv.URL); err == nil {
		t.Error("an answer of another shape is taken")
	}
	status = http.StatusForbidden
	if _, err := moodle.FetchReleases(t.Context(), srv.Client(), srv.URL); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("status 403: %v", err)
	}
	srv.Close()
	if _, err := moodle.FetchReleases(t.Context(), srv.Client(), srv.URL); err == nil {
		t.Error("no error without a server")
	}
}

func TestReleasesText(t *testing.T) {
	t.Parallel()
	all := []moodle.Release{{Major: 4, Minor: 5, Patch: 9}, {Major: 4, Minor: 5, Patch: 17}, {Major: 5, Minor: 3, Patch: 2}}
	for site, want := range map[string]string{
		"4.5.2+ (Build: 1)": "4.5.17 is the newest of 4.5, newer than the site's; 5.3.2 is the newest Moodle",
		"4.5.17":            "4.5.17 is the newest of 4.5; 5.3.2 is the newest Moodle",
		"5.3.2 (Build: 1)":  "5.3.2 is the newest of 5.3",
		"5.3":               "5.3.2 is the newest of 5.3, newer than the site's",
		"4.4.1":             "5.3.2 is the newest Moodle",
		"unknown":           "",
	} {
		if got := moodle.ReleasesText(site, all); got != want {
			t.Errorf("ReleasesText(%q) = %q, want %q", site, got, want)
		}
	}
	if got := moodle.ReleasesText("4.5.1", nil); got != "" {
		t.Errorf("without releases: %q", got)
	}
}
