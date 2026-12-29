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
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/isg0/moodlemcp/drift"
	"github.com/isg0/moodlemcp/moodle"
)

// Session is one user's Moodle connection as the host sees it.
type Session interface {
	// ID names the user's connection (for example "connection 7" or the
	// site's host). A multi-user host makes it unique per user and
	// connection. It binds write confirmations to the connection (with
	// the user's token, so a shared ID never lets one user confirm
	// another's write) and may show in logs; it must never contain the
	// token.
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
	// GroupLocal: tools that write to the user's own disk: into the data
	// folder (Options.DataDir), or into a folder the user approved in the
	// client (Options.FolderApproval). Registered only when a host sets
	// either; they change nothing in Moodle.
	GroupLocal Group = "local"
	// GroupGraph: the course knowledge graph, one SQLite file in the data
	// folder (Options.DataDir): a sync from Moodle, queries, the agent's
	// own topics and links, exports. Registered only when a host sets a
	// data folder; they change nothing in Moodle.
	GroupGraph Group = "graph"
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

// UnscopedPolicy is an optional extension of a Policy (found through
// Unwrap too, never on the Session): a policy that
// lets the caller read without a course scope. The generic read-only call
// (moodle_call_readonly) takes free-form arguments that cannot be checked
// against CourseAllowed, so the registry offers and runs it only for a
// Policy that implements UnscopedPolicy and returns true; any other
// policy never sees it (not listed, answered as unknown), whatever its
// ToolAllowed says. StaticPolicy opts in only without a course limit.
type UnscopedPolicy interface {
	AllowsUnscopedReads() bool
}

// toolAllowedCtx is toolAllowed and, for a ToolFilterPolicy, its
// AllowTool; the policy sees t, a copy.
func toolAllowedCtx(ctx context.Context, p Policy, t *Tool) (bool, error) {
	if !toolAllowed(p, t) {
		return false, nil
	}
	if f, ok := policyExtension[ToolFilterPolicy](p); ok {
		return f.AllowTool(ctx, viewOf(t))
	}
	return true, nil
}

// toolAllowed is the policy's ToolAllowed plus the registry's own rule:
// the generic call and the notifications (about every course of the
// user) need the UnscopedPolicy opt-in. The policy is shown t itself:
// callers pass a copy.
func toolAllowed(p Policy, t *Tool) bool {
	if t.Name == ToolCallReadOnly || t.Name == ToolNotifications {
		u, ok := policyExtension[UnscopedPolicy](p)
		if !ok || !u.AllowsUnscopedReads() {
			return false
		}
	}
	return p.ToolAllowed(t)
}

// Event is one finished tool call, for the audit log.
type Event struct {
	Tool     string
	Group    Group
	Session  string
	Outcome  Outcome
	Error    string // the public error text, for OutcomeError and OutcomeUnknown
	Duration time.Duration
	// Requests counts the Moodle web service requests of the call.
	Requests int
	// CourseID is the Moodle course a write acts on, when known (from its
	// preview); 0 otherwise.
	CourseID int64
	// Preview is the hash of a write's preview (the one shown, or the
	// one confirmed): it ties a written event to its pending one without
	// carrying the content.
	Preview string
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
	// OutcomeRefused: the call never ran (an unknown tool or one the
	// policy refuses; Tool is empty for an unknown name), or Moodle
	// answered a confirmed write but did not accept it (Result.Accepted).
	OutcomeRefused Outcome = "refused"
	// OutcomeUnknown: a confirmed write whose request left but whose
	// answer did not come back readable; Moodle may have applied it.
	OutcomeUnknown Outcome = "unknown"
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
	// tool and kit let OpenCall open the call's Moodle session.
	tool *Tool
	kit  *kit
	// roots are the client's root folders (Confirm.Roots).
	roots func(context.Context) ([]string, error)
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
	// Value is the structured answer; the registry redacts it. A read
	// handler that runs out of time (a timeout error) may return what it
	// read so far here together with the error: an object Value is then
	// answered with incomplete: true and a note in its errors list.
	Value any
	// Preview, from a write handler that was not confirmed: what the call
	// would do, shown to the user for the confirmation.
	Preview *Preview
	// Requests counts the Moodle requests made (for the audit event).
	Requests int
	// Zone, from a write handler: the user's time zone, in which the
	// pending confirmation's Expires is given (nil: the host's zone, else
	// UTC).
	Zone *time.Location
	// Accepted, from a confirmed write handler: whether Moodle accepted
	// the write it sent. A pointer to false (Moodle answered status false
	// or with warnings) makes the audit event OutcomeRefused instead of
	// OutcomeWritten; nil means accepted. The answer itself is unchanged.
	Accepted *bool
	// Attachments, from a read handler: binary content answered next to
	// Value (an image, a file). Value states what they cost first.
	Attachments []Attachment
}

// Attachment is binary content of an answer: an image (MIME image/...)
// or a file. Its bytes are sent as they are (redaction never touches
// them); its name is redacted. MIME is the type Moodle sent or the reader
// found, a hint only: a host decides by the bytes what to send as an
// image (mcpserver sends only PNG, JPEG, GIF and WebP as images).
type Attachment struct {
	MIME string
	Data []byte
	Name string
}

// MaxAttachmentBytes caps the attachments of one answer (5 MB in all).
const MaxAttachmentBytes = 5 << 20

// errAttachmentTooLarge is the public text of attachments past the cap.
var errAttachmentTooLarge = inputError("the file is larger than 5 MB, the most sent as a file or image; read its text instead")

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
	// NoToken marks a host's tool that runs without the user's token, such
	// as a sign-in: Call does not ask the Session for one, and the handler
	// must not open a Moodle session. It cannot be a write tool.
	NoToken bool
	// args is InputSchema compiled by Add; Call checks the arguments
	// against it before the handler runs.
	args *argSchema
	// zoned: the tool's answers carry times in the user's zone; it reads
	// the zone with its first requests (zone.go, builtins).
	zoned bool
	// asks: a tool outside GroupWrite that may need the user's approval
	// (moodle_download into a folder): it takes the confirm argument, and
	// a Result.Preview of an unconfirmed call waits for the user as a
	// write's does.
	asks bool
	// slow: a call moves files, and has the time of a download.
	slow bool
}

// AsksUser tells whether a call of the tool may wait for the user's
// confirmation (a Pending answer): every write tool, and a local tool
// that writes into a folder only after the user approved it.
func (t *Tool) AsksUser() bool { return t.Group == GroupWrite || t.asks }

// Options configure a Registry.
type Options struct {
	// Timeout bounds one tool call (default 25 s).
	Timeout time.Duration
	// MaxOutputBytes caps one answer (default 80 000 bytes: below
	// Claude Code's default limit for one tool answer, so the registry's
	// own trimming, with truncated: true, runs first).
	MaxOutputBytes int
	// ConfirmTTL is how long a write confirmation stays valid (default
	// 10 minutes).
	ConfirmTTL time.Duration
	// ConfirmKey signs MRTR request states; empty draws a random key, so
	// pending confirmations end with the process. Hosts with several
	// instances share one key (at least 32 bytes) and one ConfirmStore:
	// New refuses a ConfirmKey without a ConfirmStore.
	ConfirmKey []byte
	// ConfirmStore keeps pending tokens and used nonces; nil uses an
	// in-memory store of this registry. Hosts with several replicas must
	// share one (see ConfirmStore), or a confirmation used on one replica
	// verifies once more on another.
	ConfirmStore ConfirmStore
	// FileReadBytes caps the Moodle files that this registry's calls
	// read and parse at once, in bytes (default 64 MB). A file read
	// reserves the largest file it may download (10 MB) before it
	// starts and keeps it until its answer is made; a read that finds
	// the budget taken waits within its time budget, then fails with a
	// fixed "budget for files" text without downloading anything.
	// moodle_search's includeFiles takes from the same budget but does
	// not wait: it skips the files and says why. Each read's parsing is
	// bounded on its own by the reader's limits.
	FileReadBytes int64
	// DataDir is the folder on the user's disk that moodlemcp writes to
	// without asking (moodlemcp --data-dir): downloads go into
	// DownloadFolder inside it, the course graph in GraphFolder (and
	// later the files a hand-in uploads live there). Empty, the default,
	// registers no tool of group local or graph. A host that serves other
	// people (HTTP) leaves it empty: the folder is the local user's.
	DataDir string
	// FolderApproval lets moodle_download write into a folder the user
	// names (its to argument, or the client's first root) once the user
	// approved that folder in the client: through an elicitation where
	// the client offers one, else through the preview and confirm token
	// of the write tools. An approval holds for that folder, session and
	// token while the registry lives (nothing is stored on disk). It
	// registers moodle_download also without a DataDir. Only a host whose
	// one user sits at the client sets it (stdio), never an HTTP host.
	FolderApproval bool
	// DownloadFolder is the folder inside DataDir that moodle_download
	// writes to (default DefaultDownloadFolder; "." is DataDir itself).
	DownloadFolder string
	// DownloadLimits bound one moodle_download call.
	DownloadLimits DownloadLimits
	// DownloadTimeout bounds one call of a tool of group local or graph instead of
	// Timeout (default DefaultDownloadTimeout): files take longer than
	// answers.
	DownloadTimeout time.Duration
	// Drift notices when a Moodle update changes what the site answers
	// (package drift); nil: off. A tool whose answers an update changed
	// then says so in the answer's field "drift".
	Drift *drift.Watch
	// Now is the clock (tests).
	Now func() time.Time
	// Log receives operational messages, never tokens or content.
	Log *slog.Logger
	// NoTokenHint is added to the error of a call the Session has no token
	// for, such as how the user signs in (a host with a sign-in tool).
	NoTokenHint string
}

// Registry holds the tools. It is safe for concurrent use: Add may run
// while calls are served (a tool added then is listed by servers built
// after it).
type Registry struct {
	client  *moodle.Client
	opts    Options
	mu      sync.RWMutex // guards tools and byName
	tools   []*Tool
	byName  map[string]*Tool
	confirm *confirmer
	kit     *kit
	// files is the budget of file reads running at once.
	files *fileGate
	// decodes lets one picture be shrunk at a time: a decode may take
	// doctext.MaxDecodedBytes, more than the whole files budget.
	decodes *fileGate
	// transfers are the downloads to disk running at once.
	transfers *fileGate
	// approved are the folders the user approved (keyed hashes of the
	// folder, session and token), for the registry's life.
	approvedMu sync.Mutex
	approved   map[string]bool
	// texts are the extracted texts of recent file reads, checks the
	// recent checks that a file belongs to a course (textcache.go).
	texts  *lru[cachedText]
	checks *lru[fileMeta]
}

// Defaults of Options.
const (
	DefaultTimeout        = 25 * time.Second
	DefaultMaxOutputBytes = 80_000
	DefaultConfirmTTL     = 10 * time.Minute
	DefaultFileReadBytes  = 64 << 20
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
	if opts.FileReadBytes <= 0 {
		opts.FileReadBytes = DefaultFileReadBytes
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.DownloadTimeout <= 0 {
		opts.DownloadTimeout = DefaultDownloadTimeout
	}
	opts.DownloadFolder = cmp.Or(opts.DownloadFolder, DefaultDownloadFolder)
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	c, err := newConfirmer(opts.ConfirmKey, opts.ConfirmTTL, opts.Now, opts.ConfirmStore, opts.Log)
	if err != nil {
		return nil, err
	}
	r := &Registry{client: client, opts: opts, byName: map[string]*Tool{}, confirm: c, files: newFileGate(opts.FileReadBytes),
		decodes: newFileGate(1), transfers: newFileGate(downloadTransfers),
		texts:  newLRU[cachedText](textCacheEntries, textCacheBytes, textCacheTTL, opts.Now),
		checks: newLRU[fileMeta](checkCacheEntries, checkCacheEntries, checkCacheTTL, opts.Now)}
	k := &kit{client: client, now: opts.Now, reg: r}
	r.kit = k
	ts := builtins(k)
	if opts.DataDir != "" || opts.FolderApproval {
		ts = append(ts, k.downloadTool())
	}
	if opts.DataDir != "" {
		ts = append(ts, k.saveFilesTool())
		ts = append(ts, k.graphTools()...)
	}
	for _, t := range ts {
		if opts.Drift != nil {
			withDriftField(t)
		}
		if err := r.Add(t); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Add registers a tool (a host may add its own). It is safe to call
// while the registry serves calls; hosts usually add their tools before
// serving, so every caller's tool list has them from the start.
func (r *Registry) Add(t *Tool) error {
	if t == nil || t.Name == "" || t.Handler == nil || t.InputSchema == nil {
		return errors.New("tools: a tool needs a name, a schema and a handler")
	}
	if t.NoToken && t.AsksUser() {
		return fmt.Errorf("tools: tool %s runs without a token and cannot write or ask", t.Name)
	}
	if t.Group == GroupWrite && (t.Annotations.ReadOnly || !t.Annotations.Destructive) {
		return fmt.Errorf("tools: write tool %s must be destructive and not read-only", t.Name)
	}
	// The registry keeps its own copy: schema maps shared between tools
	// or registries, or changed by the caller later, never change it.
	t = t.clone()
	if t.AsksUser() {
		t.InputSchema = withConfirmProperty(t.InputSchema)
	}
	args, err := compileArgs(t.InputSchema)
	if err != nil {
		return fmt.Errorf("tools: tool %s: %w", t.Name, err)
	}
	t.args = args
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.byName[t.Name]; dup {
		return fmt.Errorf("tools: duplicate tool %s", t.Name)
	}
	r.tools = append(r.tools, t)
	r.byName[t.Name] = t
	return nil
}

// lookup returns the registry's own tool by name (never handed out).
func (r *Registry) lookup(name string) (*Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byName[name]
	return t, ok
}

// all returns the registry's own tools in their order (never handed out).
func (r *Registry) all() []*Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.tools)
}

// Tools lists every registered tool in a fixed order (copies: changing
// them changes nothing in the registry).
func (r *Registry) Tools() []*Tool {
	all := r.all()
	out := make([]*Tool, 0, len(all))
	for _, t := range all {
		out = append(out, t.clone())
	}
	return out
}

// Allowed lists the tools a policy allows, in a fixed order (copies). A
// ToolFilterPolicy is asked without a request context; servers use
// AllowedContext.
func (r *Registry) Allowed(p Policy) []*Tool { return r.AllowedContext(context.Background(), p) }

// AllowedContext lists the tools a policy allows for a request, in a
// fixed order (copies). A tool whose ToolFilterPolicy check fails is left
// out (and logged without the error's text).
func (r *Registry) AllowedContext(ctx context.Context, p Policy) []*Tool {
	var out []*Tool
	for _, t := range r.all() {
		ok, err := toolAllowedCtx(ctx, p, t.clone())
		if err != nil {
			r.opts.Log.WarnContext(ctx, "the tool access check failed", "tool", t.Name)
		}
		if ok && err == nil {
			out = append(out, t.clone())
		}
	}
	return out
}

// Lookup returns a copy of a tool by name.
func (r *Registry) Lookup(name string) (*Tool, bool) {
	t, ok := r.lookup(name)
	if !ok {
		return nil, false
	}
	return t.clone(), true
}

// clone copies a tool with its schemas and functions; the handler and
// the compiled argument schema (never changed) are shared.
func (t *Tool) clone() *Tool {
	c := *t
	c.InputSchema, _ = deepCopy(t.InputSchema).(map[string]any)
	c.OutputSchema, _ = deepCopy(t.OutputSchema).(map[string]any)
	c.Functions = slices.Clone(t.Functions)
	return &c
}

// deepCopy copies a JSON-like value (maps, lists and the []string of
// enums and required lists); scalars are returned as they are.
func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		if t == nil {
			return t
		}
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = deepCopy(e)
		}
		return out
	case []any:
		out := slices.Clone(t)
		for i, e := range out {
			out[i] = deepCopy(e)
		}
		return out
	case []string:
		return slices.Clone(t)
	}
	return v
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
	// Roots, when the client offers MCP roots, lists its root folders
	// (absolute paths): moodle_download proposes the first usable one
	// when no folder is named. nil: none.
	Roots func(context.Context) ([]string, error)
}

// Answer is the outcome of Registry.Call.
type Answer struct {
	// Value is the redacted JSON answer of a finished call.
	Value json.RawMessage
	// Err is the public error text of a failed call ("" when it worked).
	Err string
	// Pending is set when a write waits for a confirmation.
	Pending *Pending
	// Attachments are the binary content of a finished read call, their
	// names redacted.
	Attachments []Attachment
}

// Pending is a write waiting for its confirmation.
type Pending struct {
	Preview Preview
	// Token (ModeToken): the one-time token for confirm.
	Token string
	// State (ModeMRTR): the signed request state the retry echoes.
	State string
	// Expires is when the confirmation runs out, in the user's zone
	// (Result.Zone or the host's; UTC when unknown).
	Expires time.Time
}

// Call runs one tool for one caller. args are the JSON arguments as
// received; c says how a write is confirmed. An unknown or refused tool
// returns ErrUnknownTool (and an Event with OutcomeRefused); every other
// failure is a public text in Answer.Err. A handler that panics answers
// errInternal's text; the panic is logged by its type only, never its
// value. The Policy's AfterCall runs for every call, with a context that
// keeps the caller's values but not its deadline or cancellation.
func (r *Registry) Call(ctx context.Context, s Session, p Policy, name string, args json.RawMessage, c Confirm) (*Answer, error) {
	after := context.WithoutCancel(ctx)
	t, ok := r.lookup(name)
	if !ok {
		p.AfterCall(after, Event{Session: s.ID(), Outcome: OutcomeRefused})
		return nil, ErrUnknownTool
	}
	view := t.clone()
	allowed, err := toolAllowedCtx(ctx, p, view)
	if err != nil {
		r.opts.Log.WarnContext(after, "the tool access check failed", "tool", t.Name)
		p.AfterCall(after, Event{Tool: t.Name, Group: t.Group, Session: s.ID(), Outcome: OutcomeRefused, Error: errToolCheck.Error()})
		return &Answer{Err: errToolCheck.Error()}, nil
	}
	if !allowed {
		p.AfterCall(after, Event{Tool: t.Name, Group: t.Group, Session: s.ID(), Outcome: OutcomeRefused})
		return nil, ErrUnknownTool
	}
	run := &callRun{r: r, t: t, view: view, s: s, p: p, after: after, start: r.opts.Now(),
		ev: Event{Tool: t.Name, Group: t.Group, Session: s.ID()}}
	return run.do(ctx, args, c)
}

// errToolCheck is the public text of a failing ToolFilterPolicy.
var errToolCheck = errors.New("the tool access check failed; try again later")

// callRun is one Registry.Call of an allowed tool.
type callRun struct {
	r     *Registry
	t     *Tool // the registry's tool
	view  *Tool // the copy the policy sees
	s     Session
	p     Policy
	after context.Context // AfterCall's context: never canceled
	start time.Time
	ev    Event
	// finished: AfterCall ran (or runs); a panic after it does not run it
	// again.
	finished bool
}

// finish sends the audit event and returns a.
func (cr *callRun) finish(a *Answer, o Outcome, requests int) (*Answer, error) {
	cr.ev.Outcome, cr.ev.Requests, cr.ev.Duration = o, requests, cr.r.opts.Now().Sub(cr.start)
	if o == OutcomeError || o == OutcomeUnknown {
		cr.ev.Error = a.Err
	}
	cr.finished = true
	cr.p.AfterCall(cr.after, cr.ev)
	return a, nil
}

// fail answers err's public text. A write that may have been applied
// (errMaybeWritten) is audited as OutcomeUnknown.
func (cr *callRun) fail(err error, requests int) (*Answer, error) {
	o := OutcomeError
	if errors.Is(err, errMaybeWritten) {
		o = OutcomeUnknown
	}
	return cr.finish(&Answer{Err: PublicError(err)}, o, requests)
}

// do runs the call and turns a panic into errInternal.
func (cr *callRun) do(ctx context.Context, args json.RawMessage, c Confirm) (a *Answer, err error) {
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		cr.r.opts.Log.ErrorContext(cr.after, "a tool call panicked", "tool", cr.t.Name, "type", fmt.Sprintf("%T", rec))
		if cr.finished {
			a, err = &Answer{Err: errInternal.Error()}, nil
			return
		}
		a, err = cr.fail(errInternal, 0)
	}()
	if err := cr.p.BeforeCall(ctx, cr.view); err != nil {
		return cr.finish(&Answer{Err: moodle.RedactString(err.Error())}, OutcomeError, 0)
	}
	if cr.t.args != nil {
		if err := cr.t.args.check(args); err != nil {
			return cr.fail(err, 0)
		}
	}
	timeout := cr.r.opts.Timeout
	if cr.t.Group == GroupLocal || cr.t.Group == GroupGraph || cr.t.slow {
		timeout = cr.r.opts.DownloadTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var token string
	if !cr.t.NoToken {
		var err error
		token, err = cr.s.Token(ctx)
		if err != nil || token == "" {
			if err != nil {
				cr.r.opts.Log.DebugContext(ctx, "the session gave no token", "tool", cr.t.Name, "cause", fmt.Sprintf("%T", err))
			}
			if cr.r.opts.NoTokenHint != "" {
				return cr.fail(inputError(errNoToken.Error()+": "+cr.r.opts.NoTokenHint), 0)
			}
			return cr.fail(errNoToken, 0)
		}
	}
	req := Request{Args: args, tool: cr.t, kit: cr.r.kit, roots: c.Roots}
	var bind string
	if cr.t.AsksUser() {
		var done *Answer
		req, bind, done, err = cr.confirmWrite(ctx, args, token, c)
		if err != nil {
			return cr.fail(err, 0)
		}
		if done != nil {
			return cr.finish(done, OutcomeDecline, 0)
		}
	}
	res, err := cr.t.Handler(ctx, &fixedSession{Session: cr.s, token: token}, cr.p, req)
	return cr.answer(ctx, res, err, req, bind, token, c)
}

// confirmWrite takes the confirmation part of a write call: the arguments
// without confirm, the binding of the call and, for a confirmed call, the
// hash of the preview the user confirmed. done is the answer of a
// declined MRTR confirmation (nothing runs).
func (cr *callRun) confirmWrite(ctx context.Context, args json.RawMessage, token string, c Confirm) (Request, string, *Answer, error) {
	clean, confirmToken, err := splitConfirm(args)
	if err != nil {
		return Request{}, "", nil, err
	}
	req := Request{Args: clean, tool: cr.t, kit: cr.r.kit, roots: c.Roots}
	bind := cr.r.confirm.binding(cr.t.Name, clean, cr.s.ID(), token)
	switch {
	case c.Mode == ModeToken && confirmToken != "":
		pv, err := cr.r.confirm.redeem(ctx, confirmToken, bind)
		if err != nil {
			return req, bind, nil, err
		}
		req.Confirmed, req.preview = true, pv
	case c.Mode == ModeMRTR && c.State != "":
		pv, err := cr.r.confirm.verifyState(ctx, c.State, bind)
		if err != nil {
			return req, bind, nil, err
		}
		if !c.Answered || !c.Accepted {
			cr.ev.Preview = pv
			v, _ := json.Marshal(map[string]any{"sent": false, "status": "declined",
				"message": "Nothing was sent to Moodle: the user did not confirm."})
			if cr.t.Group != GroupWrite {
				v, _ = json.Marshal(map[string]any{"saved": false, "status": "declined", "message": FolderNotApproved})
			}
			return req, bind, &Answer{Value: v}, nil
		}
		req.Confirmed, req.preview = true, pv
	}
	return req, bind, nil, nil
}

// answer turns a handler's result into the call's answer: a failure, a
// pending write (preview and confirmation), or the redacted value.
func (cr *callRun) answer(ctx context.Context, res *Result, err error, req Request, bind, token string, c Confirm) (*Answer, error) {
	requests := 0
	if res != nil {
		requests = res.Requests
		if res.Preview != nil {
			cr.ev.CourseID = previewCourse(*res.Preview)
		}
	}
	if req.Confirmed {
		cr.ev.Preview = req.preview
	}
	partial := false
	if err != nil {
		// A read tool that ran out of time may hand back what it read so
		// far (Result.Value with the error): it is answered, marked
		// incomplete, instead of failing as a whole.
		if !isTimeout(err) || res == nil || res.Value == nil || cr.t.Group == GroupWrite {
			return cr.fail(err, requests)
		}
		partial = true
	}
	if res == nil {
		return cr.fail(errInternal, requests)
	}
	if !req.Confirmed && (cr.t.Group == GroupWrite || cr.t.asks && res.Preview != nil) {
		return cr.pending(ctx, res, bind, token, c)
	}
	clean, err := cr.r.answer(res.Value, token, partial, cr.r.driftNote(cr.s, cr.t))
	if err != nil {
		return cr.fail(err, requests)
	}
	atts, err := attachments(res.Attachments, token)
	if err != nil {
		return cr.fail(err, requests)
	}
	outcome := OutcomeOK
	switch {
	case req.Confirmed && res.Accepted != nil && !*res.Accepted:
		outcome = OutcomeRefused
	case req.Confirmed:
		outcome = OutcomeWritten
	}
	return cr.finish(&Answer{Value: clean, Attachments: atts}, outcome, requests)
}

// attachments checks the size of a handler's attachments and redacts
// their names; the bytes stay as they are.
func attachments(as []Attachment, token string) ([]Attachment, error) {
	if len(as) == 0 {
		return nil, nil
	}
	total := 0
	out := make([]Attachment, 0, len(as))
	for _, a := range as {
		total += len(a.Data)
		if total > MaxAttachmentBytes {
			return nil, errAttachmentTooLarge
		}
		out = append(out, Attachment{MIME: a.MIME, Data: a.Data, Name: moodle.RedactString(a.Name, token)})
	}
	return out, nil
}

// zone is the user's zone for a pending write's expiry: the handler's
// (Result.Zone), else the host's (ZoneContextSession, ZoneSession), else
// UTC.
func (cr *callRun) zone(ctx context.Context, res *Result) *time.Location {
	if res.Zone != nil {
		return res.Zone
	}
	c := &call{ctx: ctx, p: cr.p, s: cr.s}
	c.hostZone()
	if c.zone.loc != nil {
		return c.zone.loc
	}
	return time.UTC
}

// pending answers an unconfirmed write: its preview with a one-time
// token (ModeToken) or a signed request state (ModeMRTR).
func (cr *callRun) pending(ctx context.Context, res *Result, bind, token string, c Confirm) (*Answer, error) {
	if res.Preview == nil {
		return cr.fail(errInternal, res.Requests)
	}
	pv := redactPreview(*res.Preview, token)
	pend := &Pending{Preview: pv, Expires: cr.r.opts.Now().Add(cr.r.opts.ConfirmTTL).In(cr.zone(ctx, res))}
	ph := previewHash(*res.Preview)
	cr.ev.Preview = ph
	var err error
	if c.Mode == ModeMRTR {
		pend.State, err = cr.r.confirm.newState(bind, ph)
	} else {
		pend.Token, err = cr.r.confirm.issue(ctx, bind, ph)
	}
	if err != nil {
		return cr.fail(err, res.Requests)
	}
	return cr.finish(&Answer{Pending: pend}, OutcomePending, res.Requests)
}

// passcodeKeeper is an answer that keeps meeting passcodes: the user
// asked for a meeting's link with its passcode (includePasscode). Every
// other answer loses them (moodle.RedactValue).
type passcodeKeeper interface{ keepsPasscodes() bool }

// answer fits a handler's value into the output cap and redacts it: a
// value far above the cap is trimmed to about 1.2 times the cap first, so
// redaction never walks megabytes only to drop them; after redaction it
// is trimmed to the cap (truncated: true) or fails as too large. It is
// marshaled without HTML escaping. drifted is the answer's field "drift"
// ("" for none).
func (r *Registry) answer(value any, token string, partial bool, drifted string) (json.RawMessage, error) {
	raw, err := marshalPlain(value)
	if err != nil {
		return nil, errInternal
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, errInternal
	}
	limit := r.opts.MaxOutputBytes
	if pre := limit + limit/5; len(raw) > pre {
		// Trimmed above the cap: redaction may change the size a little.
		trimLists(v, len(raw), pre)
	}
	if pk, ok := value.(passcodeKeeper); ok && pk.keepsPasscodes() {
		v = moodle.RedactValueKeepPasscodes(v, token)
	} else {
		v = moodle.RedactValue(v, token)
	}
	if partial {
		top, ok := v.(map[string]any)
		if !ok {
			return nil, context.DeadlineExceeded
		}
		errs, _ := top["errors"].([]any)
		top["errors"] = append(errs, lateText+"; the answer is incomplete")
		top["incomplete"] = true
	}
	if top, ok := v.(map[string]any); ok && drifted != "" && top["drift"] == nil {
		top["drift"] = drifted
	}
	out, ok := fitAnswer(v, limit)
	if !ok {
		return nil, errTooLarge
	}
	return out, nil
}

// previewCourse is the courseId of a preview's details, 0 when it has
// none.
func previewCourse(p Preview) int64 {
	switch v := p.Details["courseId"].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	case float64:
		return int64(v)
	}
	return 0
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

// fixedSession is the session a handler gets: the host's Session with the
// token asked for once per call.
type fixedSession struct {
	Session
	token string
}

func (f *fixedSession) Token(context.Context) (string, error) { return f.token, nil }

// Unwrap returns the host's own Session, so a handler (or hostRules) can
// reach extensions the host's type implements, such as AdmissionRules.
// Handlers find it through interface{ Unwrap() Session }.
func (f *fixedSession) Unwrap() Session { return f.Session }

// Limiter allows n calls per window per key (a sliding window), for a
// Policy's BeforeCall. It counts tool calls, not Moodle requests (one
// tool call may make several; Event.Requests counts those). Keys whose
// window has passed are forgotten.
type Limiter struct {
	mu        sync.Mutex
	n         int
	window    time.Duration
	now       func() time.Time
	hits      map[string][]time.Time
	lastSweep time.Time
}

// NewLimiter allows n calls per window per key; n below 1 counts as 1.
func NewLimiter(n int, window time.Duration) *Limiter {
	return &Limiter{n: max(n, 1), window: window, now: time.Now, hits: map[string][]time.Time{}}
}

// Allow counts one call of key; false (with the wait) when over the limit.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastSweep) >= l.window {
		l.sweep(now)
	}
	keep := l.recent(key, now)
	if len(keep) >= l.n {
		l.hits[key] = keep
		return false, l.window - now.Sub(keep[0])
	}
	l.hits[key] = append(keep, now)
	return true, 0
}

// recent are the calls of key inside the window; the caller holds mu.
func (l *Limiter) recent(key string, now time.Time) []time.Time {
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	return keep
}

// sweep forgets keys without calls in the window; the caller holds mu.
func (l *Limiter) sweep(now time.Time) {
	l.lastSweep = now
	for key := range l.hits {
		if keep := l.recent(key, now); len(keep) == 0 {
			delete(l.hits, key)
		} else {
			l.hits[key] = keep
		}
	}
}

// argSchema is a tool's input schema, ready to check arguments with: each
// property on its own, so an error names the argument.
type argSchema struct {
	props    map[string]*jsonschema.Resolved
	raw      map[string]map[string]any
	required []string
	closed   bool
}

// compileArgs resolves a tool's input schema.
func compileArgs(schema map[string]any) (*argSchema, error) {
	a := &argSchema{props: map[string]*jsonschema.Resolved{}, raw: map[string]map[string]any{}}
	a.closed = schema["additionalProperties"] == false
	switch req := schema["required"].(type) {
	case []string:
		a.required = slices.Clone(req)
	case []any:
		for _, r := range req {
			if s, ok := r.(string); ok {
				a.required = append(a.required, s)
			}
		}
	}
	props, _ := schema["properties"].(map[string]any)
	for name, p := range props {
		pm, ok := p.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("tools: property %s is not a schema", name)
		}
		raw, err := json.Marshal(pm)
		if err != nil {
			return nil, err
		}
		var s jsonschema.Schema
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("tools: property %s: %w", name, err)
		}
		rs, err := s.Resolve(nil)
		if err != nil {
			return nil, fmt.Errorf("tools: property %s: %w", name, err)
		}
		a.props[name], a.raw[name] = rs, pm
	}
	return a, nil
}

var reSafeName = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

// check validates arguments as received. Its errors name the argument and
// the rule, never the value.
func (a *argSchema) check(raw json.RawMessage) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		t = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	var v any
	if err := dec.Decode(&v); err != nil {
		return inputError("the arguments must be a JSON object")
	}
	if _, err := dec.Token(); err != io.EOF {
		return inputError("invalid arguments: trailing data after the JSON object")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return inputError("the arguments must be a JSON object")
	}
	for _, r := range a.required {
		if _, ok := m[r]; !ok {
			return inputError("invalid arguments: " + r + " is required")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		rs, ok := a.props[name]
		if !ok {
			if !a.closed {
				continue
			}
			if reSafeName.MatchString(name) {
				return inputError("invalid arguments: unknown argument " + name)
			}
			return inputError("invalid arguments: an unknown argument")
		}
		if err := rs.Validate(m[name]); err != nil {
			return inputError("invalid arguments: " + rulePhrase(name, a.raw[name], err))
		}
	}
	return nil
}

// ruleWords are the schema keywords whose failure rulePhrase explains.
var ruleWords = []string{"type", "enum", "const", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
	"minLength", "maxLength", "pattern", "minItems", "maxItems", "uniqueItems", "required", "unexpected additional properties"}

// rulePhrase turns a validation error of argument name into a fixed
// phrase from the argument's schema: the JSON path of the failed rule
// (roles[], rows[].kind) and what the rule wants, such as the allowed
// values of an enum. The error text quotes the value, so only the
// keyword and the schema path are taken from it.
func rulePhrase(name string, prop map[string]any, err error) string {
	msg := err.Error()
	kw, at := "", len(msg)
	for _, w := range ruleWords {
		if i := strings.Index(msg, ": "+w); i >= 0 && i < at {
			kw, at = w, i
		}
	}
	node, suffix := schemaAt(prop, schemaPath(msg[:at]))
	return name + suffix + " " + rule(node, kw)
}

// schemaPath is the schema location of the failed rule in a validation
// error text ("validating root: validating /items/properties/kind").
func schemaPath(msg string) string {
	i := strings.LastIndex(msg, "validating ")
	if i < 0 {
		return ""
	}
	p := msg[i+len("validating "):]
	p, _, _ = strings.Cut(p, ":")
	if p == "root" {
		return ""
	}
	return p
}

// schemaAt walks a schema along a schema path (items, properties/<name>)
// and returns the schema there with the JSON path it stands for ([] for
// list entries, .name for fields). A part it does not know (anyOf and
// the like) ends the walk there.
func schemaAt(s map[string]any, path string) (map[string]any, string) {
	var suffix strings.Builder
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := 0; i < len(parts) && parts[i] != ""; i++ {
		switch parts[i] {
		case "items":
			next, ok := s["items"].(map[string]any)
			if !ok {
				return nil, suffix.String()
			}
			s = next
			suffix.WriteString("[]")
		case "properties":
			props, _ := s["properties"].(map[string]any)
			if i+1 >= len(parts) {
				return nil, suffix.String()
			}
			next, ok := props[parts[i+1]].(map[string]any)
			if !ok {
				return nil, suffix.String()
			}
			suffix.WriteString("." + parts[i+1])
			s = next
			i++
		default:
			return nil, suffix.String()
		}
	}
	return s, suffix.String()
}

// listText joins the values of a schema list ([]string or []any).
func listText(v any) (string, bool) {
	switch l := v.(type) {
	case []string:
		return strings.Join(l, ", "), len(l) > 0
	case []any:
		parts := make([]string, 0, len(l))
		for _, e := range l {
			parts = append(parts, fmt.Sprint(e))
		}
		return strings.Join(parts, ", "), len(l) > 0
	}
	return "", false
}

// rule is the phrase of a failed keyword, with the numbers and values of
// the schema node (nil: unknown).
func rule(node map[string]any, kw string) string {
	minV, hasMin := node["minimum"]
	maxV, hasMax := node["maximum"]
	switch kw {
	case "type":
		return "has the wrong type"
	case "enum", "const":
		if vals, ok := listText(node["enum"]); ok {
			return "must be one of: " + vals
		}
		return "has a value that is not allowed"
	case "exclusiveMinimum", "exclusiveMaximum":
		v, ok := node[kw]
		switch {
		case !ok:
			return "is out of range"
		case kw == "exclusiveMinimum":
			return fmt.Sprintf("must be more than %v", v)
		}
		return fmt.Sprintf("must be less than %v", v)
	case "minimum", "maximum":
		switch {
		case hasMin && hasMax:
			return fmt.Sprintf("must be between %v and %v", minV, maxV)
		case hasMin && fmt.Sprint(minV) == "1":
			return "must be a positive number"
		case hasMin:
			return fmt.Sprintf("must be at least %v", minV)
		case hasMax:
			return fmt.Sprintf("must be at most %v", maxV)
		}
		return "is out of range"
	case "minLength":
		return "is too short"
	case "maxLength":
		return "is too long"
	case "pattern":
		if form := patternForm(node); form != "" {
			return "has the wrong form: use " + form
		}
		return "has the wrong form"
	case "minItems":
		return "has too few entries"
	case "maxItems":
		return "has too many entries"
	case "uniqueItems":
		return "has an entry twice"
	case "required":
		if req, ok := listText(node["required"]); ok {
			return "needs " + req
		}
		return "has missing fields"
	case "unexpected additional properties":
		return "has an unknown field"
	}
	return "is not valid"
}

// patternForm names the form a pattern wants, for the patterns of the
// built-in tools ("" for others): a date, a date or date-time, a function
// name.
func patternForm(node map[string]any) string {
	p, _ := node["pattern"].(string)
	switch {
	case p == `^\d{4}-\d{2}-\d{2}$`:
		return "YYYY-MM-DD"
	case strings.HasPrefix(p, `^\d{4}-\d{2}-\d{2}(T`):
		return "a date YYYY-MM-DD or a date-time such as 2026-12-10T08:00:00+01:00"
	case p == `^[a-z0-9_]{3,100}$`:
		return "lower-case letters, digits and _"
	}
	return ""
}

// fitAnswer marshals v and, when it is above limit bytes, trims its
// top-level lists (trimLists) until it fits. ok is false when it does not
// fit even then.
func fitAnswer(v any, limit int) ([]byte, bool) {
	out, err := marshalPlain(v)
	if err != nil {
		return nil, false
	}
	for len(out) > limit {
		if !trimLists(v, len(out), limit) {
			return nil, false
		}
		if out, err = marshalPlain(v); err != nil {
			return nil, false
		}
	}
	return out, true
}

// trimLists shortens the top-level lists of an answer object (entries
// from the end) until its JSON, size bytes now, fits limit bytes. Only
// top-level lists are trimmed, never errors, the largest list first and,
// on a tie, by key name, so the same answer is always trimmed alike. It
// sets truncated: true and adds the dropped entries to a top-level
// omitted count when the answer has one. It returns false when nothing
// could be trimmed.
func trimLists(v any, size, limit int) bool {
	top, ok := v.(map[string]any)
	if !ok {
		return false
	}
	type entry struct {
		key   string
		list  []any
		bytes int
	}
	var lists []entry
	for _, k := range slices.Sorted(maps.Keys(top)) {
		l, isList := top[k].([]any)
		if !isList || k == "errors" || len(l) == 0 {
			continue
		}
		raw, err := marshalPlain(l)
		if err != nil {
			return false
		}
		lists = append(lists, entry{k, l, len(raw)})
	}
	// Largest first; the sort is stable, so ties keep the key order.
	slices.SortStableFunc(lists, func(a, b entry) int { return b.bytes - a.bytes })
	dropped := 0
	for i := 0; size > limit && i < len(lists); i++ {
		e := &lists[i]
		n := len(e.list)
		per := max(e.bytes/n, 1)
		// Drop about as many entries as the excess takes, at least one.
		drop := min(n, (size-limit)/per+1)
		size -= drop * per
		dropped += drop
		top[e.key] = e.list[:n-drop]
	}
	if dropped == 0 {
		return false
	}
	top["truncated"] = true
	if n, ok := top["omitted"].(json.Number); ok {
		if c, err := n.Int64(); err == nil {
			top["omitted"] = json.Number(strconv.FormatInt(c+int64(dropped), 10))
		}
	}
	return true
}

// fileGate is a weighted semaphore: the bytes of file reads running at
// once (Options.FileReadBytes). Waiters are served in order, so a large
// read is not passed over by small ones forever. A nil gate lets every
// read run.
type fileGate struct {
	mu      sync.Mutex
	size    int64
	used    int64
	waiters []*gateWaiter
}

type gateWaiter struct {
	n     int64
	ready chan struct{}
}

func newFileGate(size int64) *fileGate { return &fileGate{size: max(size, 1)} }

// acquire takes n bytes of the budget (at most all of it), waiting while
// they are taken, until ctx ends.
func (g *fileGate) acquire(ctx context.Context, n int64) error {
	if g == nil {
		return nil
	}
	n = min(max(n, 1), g.size)
	g.mu.Lock()
	if len(g.waiters) == 0 && g.used+n <= g.size {
		g.used += n
		g.mu.Unlock()
		return nil
	}
	w := &gateWaiter{n: n, ready: make(chan struct{})}
	g.waiters = append(g.waiters, w)
	g.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-w.ready:
		// Served while ctx ended: give the bytes back.
		g.used -= n
	default:
		g.waiters = slices.DeleteFunc(g.waiters, func(x *gateWaiter) bool { return x == w })
	}
	g.wake()
	return ctx.Err()
}

// tryAcquire takes n bytes if they are free and nobody waits.
func (g *fileGate) tryAcquire(n int64) bool {
	if g == nil {
		return true
	}
	n = min(max(n, 1), g.size)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.waiters) > 0 || g.used+n > g.size {
		return false
	}
	g.used += n
	return true
}

// release gives back n bytes taken by acquire or tryAcquire.
func (g *fileGate) release(n int64) {
	if g == nil {
		return
	}
	n = min(max(n, 1), g.size)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.used = max(g.used-n, 0)
	g.wake()
}

// waiting is the number of waiters (tests).
func (g *fileGate) waiting() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.waiters)
}

// wake serves the waiters in order while their bytes are free; g.mu is
// held.
func (g *fileGate) wake() {
	for len(g.waiters) > 0 {
		w := g.waiters[0]
		if g.used+w.n > g.size {
			return
		}
		g.used += w.n
		g.waiters = g.waiters[1:]
		close(w.ready)
	}
}
