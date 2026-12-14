// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/tools"
)

// Resolver maps an authenticated HTTP request to the caller's Moodle
// session and policy. A host checks its own credentials here (the app: the
// bearer token of an AI grant) and returns an error to refuse the call:
// an *HTTPError chooses the status, any other error is a 401. The error
// text is never shown.
type Resolver func(r *http.Request) (tools.Session, tools.Policy, error)

// HTTPError is a Resolver's refusal with its own HTTP status, such as 403
// for a revoked grant or 429 for a rate limit. A status outside 400-599
// counts as 401.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return "refused with HTTP status " + strconv.Itoa(e.Status) }

// MinBearerLength is the shortest bearer token BearerResolver accepts.
const MinBearerLength = 32

type serverKey struct{}

// serverFromContext is the caller's server, set once the resolver let the
// request in; nil otherwise, which the SDK refuses.
func serverFromContext(r *http.Request) *mcp.Server {
	srv, _ := r.Context().Value(serverKey{}).(*mcp.Server)
	return srv
}

// maxBody caps one request body.
const maxBody = 1 << 20

// HTTPHandler serves Streamable HTTP, stateless: each POST is answered on
// its own (2026-07-28 needs no session; the initialize of earlier
// revisions gets a temporary one), JSON responses, no GET stream. The Host
// header is checked against Options.AllowedHosts when set, then resolve
// runs for every request before the MCP layer.
func HTTPHandler(reg *tools.Registry, resolve Resolver, o Options) http.Handler {
	o.defaults()
	mcpHandler := mcp.NewStreamableHTTPHandler(serverFromContext,
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: o.Log, MaxRequestBodyBytes: maxBody})
	protect := http.NewCrossOriginProtection()
	servers := newServerCache(o.FixedCaller)
	hostRefusal := "this server does not answer to that host name"
	if o.HostHint != "" {
		hostRefusal += "; " + o.HostHint
	}
	hosts := map[string]bool{}
	for _, h := range o.AllowedHosts {
		hosts[strings.ToLower(strings.Trim(h, "[]"))] = true
	}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if len(hosts) > 0 && !hosts[hostName(r.Host)] {
			httpError(w, http.StatusForbidden, hostRefusal)
			return
		}
		if tokenInURL(r) {
			httpError(w, http.StatusUnauthorized, "send credentials in the Authorization header, never in the URL")
			return
		}
		s, p, err := resolve(r)
		if err != nil || s == nil || p == nil {
			refuse(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), callerKey{}, caller{s: s, p: p})
		ctx = context.WithValue(ctx, serverKey{}, servers.get(ctx, reg, s, p, o))
		mcpHandler.ServeHTTP(&noStore{ResponseWriter: w}, r.WithContext(ctx))
	})
	return protect.Handler(inner)
}

// maxServers bounds the servers cached for callers that are not fixed.
const maxServers = 64

// serverCache hands out the caller's mcp.Server. With
// Options.FixedCaller it is built once for the one Session and Policy the
// resolver returns (rebuilt should the pair ever change). Otherwise
// servers are kept in a bounded LRU keyed by the session's ID and the set
// of tools the policy allows for the request: callers with the same ID
// and tool list share one, while their calls still run with the request's
// own Session and Policy (callerKey).
type serverCache struct {
	fixed bool
	mu    sync.Mutex
	s     tools.Session
	p     tools.Policy
	srv   *mcp.Server
	// The LRU: order holds keys, most recent at the end.
	byKey map[string]*mcp.Server
	order []string
}

func newServerCache(fixed bool) *serverCache {
	return &serverCache{fixed: fixed, byKey: map[string]*mcp.Server{}}
}

func (c *serverCache) get(ctx context.Context, reg *tools.Registry, s tools.Session, p tools.Policy, o Options) *mcp.Server {
	if c.fixed {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.srv == nil || !same(c.s, s) || !same(c.p, p) {
			c.s, c.p, c.srv = s, p, newServer(reg, reg.AllowedContext(ctx, p), s, p, o)
		}
		return c.srv
	}
	allowed := reg.AllowedContext(ctx, p)
	h := sha256.New()
	h.Write([]byte(s.ID()))
	for _, t := range allowed {
		h.Write([]byte{0})
		h.Write([]byte(t.Name))
	}
	key := string(h.Sum(nil))
	c.mu.Lock()
	defer c.mu.Unlock()
	if srv, ok := c.byKey[key]; ok {
		c.touch(key)
		return srv
	}
	srv := newServer(reg, allowed, s, p, o)
	c.byKey[key] = srv
	c.order = append(c.order, key)
	if len(c.order) > maxServers {
		delete(c.byKey, c.order[0])
		c.order = c.order[1:]
	}
	return srv
}

// touch moves key to the most recent end; the caller holds mu.
func (c *serverCache) touch(key string) {
	if i := slices.Index(c.order, key); i >= 0 {
		c.order = append(slices.Delete(c.order, i, i+1), key)
	}
}

// size is the number of cached servers (tests).
func (c *serverCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.byKey)
}

// same compares two interface values without panicking on a type that
// is not comparable (such a pair is never taken as the same).
func same(a, b any) bool {
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	return ta == tb && ta != nil && ta.Comparable() && a == b
}

// noStore keeps "Cache-Control: no-store" on an answer: the SDK sets its
// own Cache-Control ("no-cache", which lets a cache store the answer) just
// before it writes, and tool answers hold the user's Moodle data.
type noStore struct {
	http.ResponseWriter
	wrote bool
}

func (w *noStore) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		w.Header().Set("Cache-Control", "no-store")
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *noStore) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Flush sends the header (with no-store) before it flushes.
func (w *noStore) Flush() {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *noStore) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// hostName is the lower-case host of a Host header, without port or
// IPv6 brackets.
func hostName(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// refuse answers a resolver's refusal with a fixed text for its status.
func refuse(w http.ResponseWriter, err error) {
	status := http.StatusUnauthorized
	var he *HTTPError
	if errors.As(err, &he) && he.Status >= 400 && he.Status <= 599 {
		status = he.Status
	}
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", `Bearer realm="moodlemcp"`)
		httpError(w, status, "missing or invalid bearer token")
		return
	}
	httpError(w, status, strings.ToLower(http.StatusText(status)))
}

// BearerResolver accepts one fixed bearer token (compared in constant
// time) and serves every caller with the same session and policy: the
// standalone binary. A token shorter than MinBearerLength refuses every
// request.
func BearerResolver(token string, s tools.Session, p tools.Policy) Resolver {
	want := sha256.Sum256([]byte(token))
	return func(r *http.Request) (tools.Session, tools.Policy, error) {
		scheme, got, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		ok = ok && strings.EqualFold(scheme, "Bearer")
		sum := sha256.Sum256([]byte(got))
		if !ok || len(token) < MinBearerLength || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			return nil, nil, errUnauthorized
		}
		return s, p, nil
	}
}

var errUnauthorized = errors.New("unauthorized")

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

