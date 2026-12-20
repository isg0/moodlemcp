// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// HTTP 300 (Multiple Choices) is a redirect like 301 to 308, on the web
// service and on file reads alike: the user is told to open the site and
// use the address it ends on, not that the token or the file was
// refused, which would send them to make a new key for nothing.
func TestHTTP300IsARedirect(t *testing.T) {
	t.Parallel()
	const text = "the address redirects; open the site in a browser and use the address it ends on"
	var out map[string]any
	err := moodle.New(fixed(http.StatusMultipleChoices, "", -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
	if !errors.Is(err, moodle.ErrNotMoodle) || err.Error() != text {
		t.Errorf("web service, HTTP 300: %v", err)
	}
	_, err = fileSite(http.StatusMultipleChoices, "", -1, nil).File(t.Context(), edgeFile, 100)
	if !errors.Is(err, moodle.ErrNotMoodle) || errors.Is(err, moodle.ErrFileRefused) || err.Error() != text {
		t.Errorf("file, HTTP 300: %v", err)
	}
}
