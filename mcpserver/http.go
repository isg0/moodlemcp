// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/tools"
)

// Resolver maps an authenticated HTTP request to the caller's Moodle
// session and policy. A host checks its own credentials here (the app: the
// bearer token of an AI grant) and returns an error to refuse the call
// with 401; the error text is not shown.
type Resolver func(r *http.Request) (tools.Session, tools.Policy, error)

type callerKey struct{}

type caller struct {
	s tools.Session
	p tools.Policy
}

// maxBody caps one request body.
const maxBody = 1 << 20

// HTTPHandler serves Streamable HTTP, stateless: each POST is answered on
// its own (2026-07-28 needs no session; the initialize of earlier
// revisions gets a temporary one), JSON responses, no GET stream. resolve
// runs for every request before the MCP layer.
func HTTPHandler(reg *tools.Registry, resolve Resolver, o Options) http.Handler {
	o.defaults()
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		c, _ := r.Context().Value(callerKey{}).(*caller)
		if c == nil { // not reached: the wrapper below always sets it
			return mcp.NewServer(&mcp.Implementation{Name: o.Name, Version: o.Version}, nil)
		}
		return NewServer(reg, c.s, c.p, o)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: o.Log, MaxRequestBodyBytes: maxBody})
	protect := http.NewCrossOriginProtection()
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if tokenInURL(r) {
			httpError(w, http.StatusUnauthorized, "send credentials in the Authorization header, never in the URL")
			return
		}
		s, p, err := resolve(r)
		if err != nil || s == nil || p == nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="moodlemcp"`)
			httpError(w, http.StatusUnauthorized, "missing or invalid bearer token")
			return
		}
		ctx := context.WithValue(r.Context(), callerKey{}, &caller{s: s, p: p})
		mcpHandler.ServeHTTP(w, r.WithContext(ctx))
	})
	return protect.Handler(inner)
}

// BearerResolver accepts one fixed bearer token (compared in constant
// time) and serves every caller with the same session and policy: the
// standalone binary.
func BearerResolver(token string, s tools.Session, p tools.Policy) Resolver {
	want := sha256.Sum256([]byte(token))
	return func(r *http.Request) (tools.Session, tools.Policy, error) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(got))
		if !ok || token == "" || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			return nil, nil, errUnauthorized
		}
		return s, p, nil
	}
}

type httpErr string

func (e httpErr) Error() string { return string(e) }

const errUnauthorized = httpErr("unauthorized")

// tokenParams are query parameters that would carry a credential.
var tokenParams = []string{"token", "access_token", "accesstoken", "auth", "authorization", "key", "api_key", "apikey", "bearer", "wstoken"}

func tokenInURL(r *http.Request) bool {
	q := r.URL.Query()
	for k := range q {
		for _, p := range tokenParams {
			if strings.EqualFold(k, p) {
				return true
			}
		}
	}
	return false
}

func httpError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg}) // the client may be gone
}

// ServeStdio serves one caller over stdin and stdout until ctx ends or
// the client closes stdin.
func ServeStdio(ctx context.Context, reg *tools.Registry, s tools.Session, p tools.Policy, o Options) error {
	return NewServer(reg, s, p, o).Run(ctx, &mcp.StdioTransport{})
}
