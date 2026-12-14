// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A request that did not pass the resolver gets no server (the SDK then
// refuses it), never an empty one.
func TestNoCallerNoServer(t *testing.T) {
	t.Parallel()
	if srv := serverFromContext(httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", nil)); srv != nil {
		t.Error("a request without a caller got a server")
	}
}
