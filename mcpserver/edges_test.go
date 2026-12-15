// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/mcpserver"
	"github.com/isg0/moodlemcp/tools"
)

// A bearer token of exactly MinBearerLength is accepted.
func TestBearerOfTheMinimumLength(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	tok := strings.Repeat("b", mcpserver.MinBearerLength)
	h := mcpserver.HTTPHandler(fx.reg, mcpserver.BearerResolver(tok, fx.sess, fx.pol), mcpserver.Options{})
	if code, _, body := send(t, h, "", "Bearer "+tok); code != http.StatusOK {
		t.Errorf("a bearer of %d characters: %d %s", len(tok), code, body)
	}
}

// Every HTTP error status a resolver names, 400 to 599, is kept; any
// other becomes 401.
func TestResolverStatusEdges(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for status, want := range map[int]int{399: 401, 400: 400, 599: 599, 600: 401} {
		h := mcpserver.HTTPHandler(fx.reg, func(*http.Request) (tools.Session, tools.Policy, error) {
			return nil, nil, &mcpserver.HTTPError{Status: status}
		}, mcpserver.Options{})
		if code, _, _ := send(t, h, "", "Bearer x"); code != want {
			t.Errorf("resolver status %d: %d, want %d", status, code, want)
		}
	}
}

// tools/list carries ListTTL as its ttlMs hint, one minute by default.
func TestToolsListTTL(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	for ttl, want := range map[time.Duration]int{0: 60000, 5 * time.Second: 5000} {
		h := mcpserver.HTTPHandler(fx.reg, mcpserver.BearerResolver(bearer, fx.sess, fx.pol), mcpserver.Options{ListTTL: ttl})
		if code, _, body := send(t, h, "", "Bearer "+bearer); code != http.StatusOK || !strings.Contains(body, `"ttlMs":`+strconv.Itoa(want)+",") {
			t.Errorf("ListTTL %v: %d %s", ttl, code, body[:min(len(body), 200)])
		}
	}
}
