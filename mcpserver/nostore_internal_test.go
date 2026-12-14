// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A flush before anything was written still sends "no-store" (a streamed
// answer holds the user's Moodle data as well), the SDK's own
// Cache-Control set before the first write does not win, and Unwrap hands
// http.ResponseController the real writer.
func TestNoStoreHoldsOnFlush(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	w := &noStore{ResponseWriter: rec}
	w.Header().Set("Cache-Control", "no-cache")
	w.Flush()
	if got := rec.Header().Get("Cache-Control"); got != "no-store" || !rec.Flushed || rec.Code != http.StatusOK {
		t.Errorf("flush first: Cache-Control %q, flushed %v, status %d", got, rec.Flushed, rec.Code)
	}
	if _, err := w.Write([]byte("x")); err != nil || rec.Body.String() != "x" {
		t.Errorf("write after flush: %v %q", err, rec.Body.String())
	}
	if w.Unwrap() != rec {
		t.Error("Unwrap does not return the wrapped writer")
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Errorf("ResponseController through noStore: %v", err)
	}
}

// A resolver's HTTPError names its status in its text and is found when
// wrapped.
func TestHTTPErrorText(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("grant: %w", &HTTPError{Status: http.StatusForbidden})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusForbidden || he.Error() != "refused with HTTP status 403" {
		t.Errorf("HTTPError: %v", err)
	}
}
