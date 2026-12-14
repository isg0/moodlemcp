// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package tools is the transport-free core of moodlemcp: a registry of
// MCP tools (name, description, JSON input schema, annotations and
// handler) that read, and with an explicit opt-in write, one user's Moodle
// through its web service.
//
// A host supplies two things per caller:
//
//   - a Session: the Moodle site and a source of the user's token;
//   - a Policy: which tools and which courses the caller may use, a hook
//     before every call (rate limits) and an audit hook after it.
//
// The registry holds no per-user state and no global state; nothing a tool
// reads is stored. The one thing it keeps in memory is the set of pending
// write confirmations (hashes of random tokens and used nonces, each with
// a short lifetime), never their content, in a ConfirmStore a host with
// several replicas shares.
package tools

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// Session is one user's Moodle connection as the host sees it.
type Session interface {
	// ID names the connection (for example "connection 7" or the site's
	// host). It binds write confirmations to the connection and may show
	// in logs; it must never contain the token.
	ID() string
	// Site is the Moodle site's base URL (https://moodle.example.org).
	Site() *url.URL
	// Token returns the user's web service token of the mobile service.
	// It is asked once per tool call and never stored by the registry.
	Token(ctx context.Context) (string, error)
}

// Group sorts tools by what they may do.
type Group string

// Tool groups.
const (
	// GroupRead: curated read-only tools.
	GroupRead Group = "read"
	// GroupDiscovery: what the site offers, and the generic read-only call.
	GroupDiscovery Group = "discovery"
	// GroupWrite: tools that change data in Moodle. Off unless the Policy
	// allows them; every call needs a confirmation.
	GroupWrite Group = "write"
	// GroupTeach: read-only tools for teachers and tutors (grading queue,
	// who submitted). They answer only where Moodle grants the token's
	// user the teacher's capabilities, and they show other people's names
	// live, never stored.
	GroupTeach Group = "teach"
)

// Policy is the host's access management for one caller.
type Policy interface {
	// ToolAllowed decides whether the caller sees and may call a tool.
	// A tool it refuses is not listed and answers as unknown.
	ToolAllowed(t *Tool) bool
	// BeforeCall runs before every call of an allowed tool, for rate
	// limits and similar checks; an error refuses the call and its text is
	// shown to the caller.
	BeforeCall(ctx context.Context, t *Tool) error
	// CourseAllowed decides whether the caller may read or act on a
	// Moodle course (by Moodle course id). Lists leave other courses out;
	// a call naming one is refused.
	CourseAllowed(ctx context.Context, courseID int64) bool
	// AfterCall records a finished call (an audit log). The event never
	// carries arguments or answers.
	AfterCall(ctx context.Context, e Event)
}

// Event is one finished tool call, for the audit log.
type Event struct {
	Tool     string
	Group    Group
	Session  string
	Outcome  Outcome
	Error    string // the public error text, for OutcomeError
	Duration time.Duration
	// Requests counts the Moodle web service requests of the call.
	Requests int
}

// Outcome is how a call ended.
type Outcome string

// Outcomes of a call.
const (
	OutcomeOK      Outcome = "ok"
	OutcomeError   Outcome = "error"
	OutcomePending Outcome = "confirmation_pending"
	OutcomeDecline Outcome = "declined"
	OutcomeWritten Outcome = "written"
)

// Annotations are the MCP tool annotations.
type Annotations struct {
	ReadOnly    bool
	Destructive bool
	Idempotent  bool
	OpenWorld   bool
}

// Request is one call of a handler.
type Request struct {
	// Args are the tool arguments as JSON (the confirm argument of the
	// token flow removed).
	Args json.RawMessage
	// Confirmed tells a write handler that the user confirmed this exact
	// call: it may write now. Without it a write handler only checks and
	// describes what it would do (Result.Preview) and never writes.
	Confirmed bool
	// preview is the hash of the preview the user confirmed.
	preview string
}

// Matches tells a confirmed write handler whether the preview it just
// planned is the one the user confirmed. A handler writes only when it
// matches: if Moodle's data changed between the preview and the
// confirmation (another activity name, a new forum), the user confirmed
// something else and needs a new preview.
func (r Request) Matches(p *Preview) bool {
	return r.Confirmed && p != nil && r.preview != "" && hmac.Equal([]byte(r.preview), []byte(previewHash(*p)))
}

// Result is a handler's answer.
type Result struct {
	// Value is the structured answer; the registry redacts it.
	Value any
	// Preview, from a write handler that was not confirmed: what the call
	// would do, shown to the user for the confirmation.
	Preview *Preview
	// Requests counts the Moodle requests made (for the audit event).
	Requests int
}

// Preview describes a write before it happens.
type Preview struct {
	// Summary is one sentence ("Reply to "Exam dates" in forum
	// "Questions" of course 12 under your name").
	Summary string `json:"summary"`
	// Details are the exact values that will be sent.
	Details map[string]any `json:"details"`
	// Warning names consequences the user should know (final, public).
	Warning string `json:"warning,omitempty"`
}

// Handler runs one tool call.
type Handler func(ctx context.Context, s Session, p Policy, r Request) (*Result, error)

// Tool is one registry entry.
type Tool struct {
	Name        string
	Title       string
	Description string
	Group       Group
	// InputSchema is a JSON Schema (an object) of the arguments.
	InputSchema map[string]any
	// OutputSchema is a JSON Schema (an object) of the structured answer;
	// nil for tools whose answer has no declared shape. A tool with one
	// returns structured content that conforms to it.
	OutputSchema map[string]any
	Annotations  Annotations
	Handler      Handler
	// Functions are the Moodle web service functions the tool may call.
	Functions []string
}

// Options configure a Registry.
type Options struct {
	// Timeout bounds one tool call (default 25 s).
	Timeout time.Duration
	// MaxOutputBytes caps one answer (default 200 000).
	MaxOutputBytes int
	// ConfirmTTL is how long a write confirmation stays valid (default
	// 10 minutes).
	ConfirmTTL time.Duration
	// ConfirmKey signs MRTR request states; empty draws a random key, so
	// pending confirmations end with the process. Hosts with several
	// instances share one key (at least 32 bytes) and one ConfirmStore.
	ConfirmKey []byte
	// ConfirmStore keeps pending tokens and used nonces; nil uses an
	// in-memory store of this registry. Hosts with several replicas must
	// share one (see ConfirmStore), or a confirmation used on one replica
	// verifies once more on another.
	ConfirmStore ConfirmStore
	// Now is the clock (tests).
	Now func() time.Time
	// Log receives operational messages, never tokens or content.
	Log *slog.Logger
}

// Registry holds the tools.
type Registry struct {
	client  *moodle.Client
	opts    Options
	tools   []*Tool
	byName  map[string]*Tool
	confirm *confirmer
}

// Defaults of Options.
const (
	DefaultTimeout        = 25 * time.Second
	DefaultMaxOutputBytes = 200_000
	DefaultConfirmTTL     = 10 * time.Minute
)

// New returns a registry with every built-in tool, calling Moodle through
// client.
func New(client *moodle.Client, opts Options) (*Registry, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	if opts.MaxOutputBytes <= 0 {
		opts.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if opts.ConfirmTTL <= 0 {
		opts.ConfirmTTL = DefaultConfirmTTL
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	c, err := newConfirmer(opts.ConfirmKey, opts.ConfirmTTL, opts.Now, opts.ConfirmStore)
	if err != nil {
		return nil, err
	}
	r := &Registry{client: client, opts: opts, byName: map[string]*Tool{}, confirm: c}
	k := &kit{client: client, now: opts.Now, reg: r}
	for _, t := range builtins(k) {
		if err := r.Add(t); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Add registers a tool (a host may add its own).
func (r *Registry) Add(t *Tool) error {
	if t == nil || t.Name == "" || t.Handler == nil || t.InputSchema == nil {
		return errors.New("tools: a tool needs a name, a schema and a handler")
	}
	if _, dup := r.byName[t.Name]; dup {
		return fmt.Errorf("tools: duplicate tool %s", t.Name)
	}
	if t.Group == GroupWrite {
		if t.Annotations.ReadOnly || !t.Annotations.Destructive {
			return fmt.Errorf("tools: write tool %s must be destructive and not read-only", t.Name)
		}
		t.InputSchema = withConfirmProperty(t.InputSchema)
	}
	r.tools = append(r.tools, t)
	r.byName[t.Name] = t
	return nil
}

// Tools lists every registered tool in a fixed order.
func (r *Registry) Tools() []*Tool { return slices.Clone(r.tools) }

// Allowed lists the tools a policy allows, in a fixed order.
func (r *Registry) Allowed(p Policy) []*Tool {
	var out []*Tool
	for _, t := range r.tools {
		if p.ToolAllowed(t) {
			out = append(out, t)
		}
	}
	return out
}

// Lookup returns a tool by name.
func (r *Registry) Lookup(name string) (*Tool, bool) {
	t, ok := r.byName[name]
	return t, ok
}

// ErrUnknownTool answers a tool that is not registered or not allowed.
var ErrUnknownTool = errors.New("unknown tool")

// Mode is how a write call is confirmed.
type Mode int

// Confirmation modes.
const (
	// ModeToken: the first call returns a preview and a one-time token;
	// a second call with the same arguments and confirm=<token> writes.
	// For protocol revisions without MRTR.
	ModeToken Mode = iota
	// ModeMRTR: the first call returns an input request (MCP 2026-07-28
	// multi round-trip); the client retries with the user's answer and the
	// request state.
	ModeMRTR
)

// Confirm carries the confirmation part of a call.
type Confirm struct {
	Mode Mode
	// State is the requestState a retried MRTR call echoes ("" first).
	State string
	// Answered: the retry carries the user's answer; Accepted: the user
	// confirmed.
	Answered bool
	Accepted bool
}

// Answer is the outcome of Registry.Call.
type Answer struct {
	// Value is the redacted JSON answer of a finished call.
	Value json.RawMessage
	// Err is the public error text of a failed call ("" when it worked).
	Err string
	// Pending is set when a write waits for a confirmation.
	Pending *Pending
}

// Pending is a write waiting for its confirmation.
type Pending struct {
	Preview Preview
	// Token (ModeToken): the one-time token for confirm.
	Token string
	// State (ModeMRTR): the signed request state the retry echoes.
	State string
	// Expires is when the confirmation runs out.
	Expires time.Time
}

// Call runs one tool for one caller. args are the JSON arguments as
// received; c says how a write is confirmed. An unknown or refused tool
// returns ErrUnknownTool; every other failure is a public text in
// Answer.Err.
func (r *Registry) Call(ctx context.Context, s Session, p Policy, name string, args json.RawMessage, c Confirm) (*Answer, error) {
	t, ok := r.byName[name]
	if !ok || !p.ToolAllowed(t) {
		return nil, ErrUnknownTool
	}
	start := r.opts.Now()
	ev := Event{Tool: t.Name, Group: t.Group, Session: s.ID()}
	finish := func(a *Answer, o Outcome, requests int) (*Answer, error) {
		ev.Outcome, ev.Requests, ev.Duration = o, requests, r.opts.Now().Sub(start)
		if o == OutcomeError {
			ev.Error = a.Err
		}
		p.AfterCall(ctx, ev)
		return a, nil
	}
	fail := func(err error, requests int) (*Answer, error) {
		return finish(&Answer{Err: PublicError(err)}, OutcomeError, requests)
	}
	if err := p.BeforeCall(ctx, t); err != nil {
		return finish(&Answer{Err: err.Error()}, OutcomeError, 0)
	}
	ctx, cancel := context.WithTimeout(ctx, r.opts.Timeout)
	defer cancel()
	token, err := s.Token(ctx)
	if err != nil || token == "" {
		return fail(errNoToken, 0)
	}
	sess := &fixedSession{Session: s, token: token}

	req := Request{Args: args}
	var bind string
	if t.Group == GroupWrite {
		clean, confirmToken, err := splitConfirm(args)
		if err != nil {
			return fail(err, 0)
		}
		req.Args = clean
		bind = binding(t.Name, clean, s.ID())
		switch {
		case c.Mode == ModeToken && confirmToken != "":
			pv, err := r.confirm.redeem(ctx, confirmToken, bind)
			if err != nil {
				return fail(err, 0)
			}
			req.Confirmed, req.preview = true, pv
		case c.Mode == ModeMRTR && c.State != "":
			pv, err := r.confirm.verifyState(ctx, c.State, bind)
			if err != nil {
				return fail(err, 0)
			}
			if !c.Answered || !c.Accepted {
				v, _ := json.Marshal(map[string]any{"sent": false, "status": "declined",
					"message": "Nothing was sent to Moodle: the user did not confirm."})
				return finish(&Answer{Value: v}, OutcomeDecline, 0)
			}
			req.Confirmed, req.preview = true, pv
		}
	}

	res, err := t.Handler(ctx, sess, p, req)
	requests := 0
	if res != nil {
		requests = res.Requests
	}
	if err != nil {
		return fail(err, requests)
	}
	if res == nil {
		return fail(errInternal, requests)
	}
	if t.Group == GroupWrite && !req.Confirmed {
		if res.Preview == nil {
			return fail(errInternal, requests)
		}
		pv := redactPreview(*res.Preview, token)
		pend := &Pending{Preview: pv, Expires: r.opts.Now().Add(r.opts.ConfirmTTL)}
		ph := previewHash(*res.Preview)
		if c.Mode == ModeMRTR {
			pend.State, err = r.confirm.newState(bind, ph)
		} else {
			pend.Token, err = r.confirm.issue(ctx, bind, ph)
		}
		if err != nil {
			return fail(err, requests)
		}
		return finish(&Answer{Pending: pend}, OutcomePending, requests)
	}
	raw, err := json.Marshal(res.Value)
	if err != nil {
		return fail(errInternal, requests)
	}
	clean, err := moodle.Redact(raw, token)
	if err != nil {
		return fail(errInternal, requests)
	}
	if len(clean) > r.opts.MaxOutputBytes {
		return fail(errTooLarge, requests)
	}
	outcome := OutcomeOK
	if req.Confirmed {
		outcome = OutcomeWritten
	}
	return finish(&Answer{Value: clean}, outcome, requests)
}

// redactPreview cleans a preview's texts of tokens.
func redactPreview(p Preview, token string) Preview {
	p.Summary = moodle.RedactString(p.Summary, token)
	p.Warning = moodle.RedactString(p.Warning, token)
	if p.Details != nil {
		if v, ok := moodle.RedactValue(jsonCopy(p.Details), token).(map[string]any); ok {
			p.Details = v
		}
	}
	return p
}

func jsonCopy(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if dec.Decode(&out) != nil {
		return nil
	}
	return out
}

// fixedSession hands out the token asked for once per call.
type fixedSession struct {
	Session
	token string
}

func (f *fixedSession) Token(context.Context) (string, error) { return f.token, nil }

// Limiter allows n calls per window per key (a sliding window), for a
// Policy's BeforeCall.
type Limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	now    func() time.Time
	hits   map[string][]time.Time
}

// NewLimiter allows n calls per window per key.
func NewLimiter(n int, window time.Duration) *Limiter {
	return &Limiter{n: n, window: window, now: time.Now, hits: map[string][]time.Time{}}
}

// Allow counts one call of key; false (with the wait) when over the limit.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= l.n {
		l.hits[key] = keep
		return false, l.window - now.Sub(keep[0])
	}
	l.hits[key] = append(keep, now)
	return true, 0
}
