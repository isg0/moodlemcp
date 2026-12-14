// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// Write confirmations (ADR 0001). A write call is bound to its tool, its
// exact arguments and the session; the confirmation of one call never
// confirms another. Token mode keeps a hash of each one-time token in a
// ConfirmStore; MRTR mode signs the request state with an HMAC and claims
// its nonce in the store, so a state confirms once.

// ConfirmArg is the argument of the token flow.
const ConfirmArg = "confirm"

var (
	errConfirmUnknown = errors.New("this confirmation is unknown, used or expired; call the tool again without confirm to get a new one")
	errConfirmOther   = errors.New("this confirmation belongs to another call: the arguments must be exactly those of the preview")
	errPreviewChanged = errors.New("the preview changed since the confirmation (Moodle's data changed); call the tool again without confirm to get a new preview")
)

// ErrConfirmFull is what a ConfirmStore returns when it is full: it
// refuses new entries rather than forget used ones. Its text is shown to
// the caller. Any other store error is shown as errConfirmStore's fixed
// text and logged without its content.
var ErrConfirmFull = errors.New("too many pending confirmations; try again later")

// errConfirmStore is the public text of a failing ConfirmStore.
var errConfirmStore = errors.New("confirmation storage is unavailable; try again")

// ConfirmStore keeps what makes a write confirmation single-use: the
// pending one-time tokens of the token flow and the MRTR nonces already
// used. It never sees a token itself (only its hash), arguments or
// answers; every entry ends at its expiry.
//
// The default (NewMemoryConfirmStore, one per Registry) lives in the
// process. A host that runs several replicas behind one ConfirmKey must
// give every replica the same shared store (a database or cache with
// expiring keys): otherwise a request state used on one replica verifies
// once more on another, and a token issued by one replica is unknown to
// the others.
type ConfirmStore interface {
	// PutToken keeps the binding of a token (by its hash, key) until
	// expires.
	PutToken(ctx context.Context, key, bind string, expires, now time.Time) error
	// TakeToken removes a token and returns its binding; ok is false for a
	// token that is unknown, already taken or expired. A token is taken
	// at most once, also under concurrent calls.
	TakeToken(ctx context.Context, key string, now time.Time) (bind string, ok bool, err error)
	// ClaimNonce records a nonce until expires; it returns false when the
	// nonce was claimed before. A nonce is claimed at most once, also
	// under concurrent calls.
	ClaimNonce(ctx context.Context, nonce string, expires, now time.Time) (bool, error)
}

// A ConfirmStore's behavior is checked by the conformance suite in
// package github.com/isg0/moodlemcp/tools/confirmtest; run it against a
// host's own store.

// MaxPendingConfirmations caps the entries of the in-memory store (tokens
// and nonces each); a full store refuses new confirmations rather than
// forget used ones.
const MaxPendingConfirmations = 10_000

// NewMemoryConfirmStore returns the in-process ConfirmStore. Registries in
// one process may share it.
func NewMemoryConfirmStore() ConfirmStore {
	return &memoryStore{open: map[string]pendingToken{}, used: map[string]time.Time{}}
}

type memoryStore struct {
	mu   sync.Mutex
	open map[string]pendingToken // by hash of the token
	used map[string]time.Time    // MRTR nonces seen, until they expire
}

type pendingToken struct {
	bind    string
	expires time.Time
}

// sweep drops expired entries; the caller holds mu.
func (m *memoryStore) sweep(now time.Time) {
	for k, p := range m.open {
		if now.After(p.expires) {
			delete(m.open, k)
		}
	}
	for k, exp := range m.used {
		if now.After(exp) {
			delete(m.used, k)
		}
	}
}

// The store sweeps only when it is full, so a call costs O(1) until
// then; lookups check the expiry themselves.

func (m *memoryStore) PutToken(_ context.Context, key, bind string, expires, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.open) >= MaxPendingConfirmations {
		m.sweep(now)
	}
	if len(m.open) >= MaxPendingConfirmations {
		return ErrConfirmFull
	}
	m.open[key] = pendingToken{bind: bind, expires: expires}
	return nil
}

func (m *memoryStore) TakeToken(_ context.Context, key string, now time.Time) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.open[key]
	if !ok {
		return "", false, nil
	}
	delete(m.open, key)
	if now.After(p.expires) {
		return "", false, nil
	}
	return p.bind, true, nil
}

func (m *memoryStore) ClaimNonce(_ context.Context, nonce string, expires, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if exp, seen := m.used[nonce]; seen {
		if !now.After(exp) {
			return false, nil
		}
		delete(m.used, nonce)
	}
	if len(m.used) >= MaxPendingConfirmations {
		m.sweep(now)
	}
	if len(m.used) >= MaxPendingConfirmations {
		return false, ErrConfirmFull
	}
	m.used[nonce] = expires
	return true, nil
}

type confirmer struct {
	key   []byte
	ttl   time.Duration
	now   func() time.Time
	store ConfirmStore
	log   *slog.Logger
}

func newConfirmer(key []byte, ttl time.Duration, now func() time.Time, store ConfirmStore, log *slog.Logger) (*confirmer, error) {
	shared := len(key) > 0
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	}
	if len(key) < 32 {
		return nil, errors.New("tools: ConfirmKey must have at least 32 bytes")
	}
	if store == nil {
		if shared {
			// Replicas sharing a key but not a store would each accept
			// an MRTR state once: fail closed.
			return nil, errors.New("tools: a ConfirmKey needs a shared ConfirmStore")
		}
		store = NewMemoryConfirmStore()
	}
	return &confirmer{key: bytes.Clone(key), ttl: ttl, now: now, store: store, log: log}, nil
}

// storeError is the public error of a failed store operation: the store's
// own ErrConfirmFull, else errConfirmStore. The failure is logged with
// the operation only, never the store's error text (it may name hosts or
// keys).
func (c *confirmer) storeError(ctx context.Context, op string, err error) error {
	if errors.Is(err, ErrConfirmFull) {
		return ErrConfirmFull
	}
	c.log.WarnContext(ctx, "the confirmation store failed", "operation", op)
	return errConfirmStore
}

// binding is the keyed hash of what a confirmation confirms: the tool,
// its exact arguments, the session's ID and the user's token. The token
// binds it to the user also where a host's Session.ID is shared; the
// key (the ConfirmKey) keeps the token out of reach of anyone who reads
// a request state, which carries the binding.
func (c *confirmer) binding(tool string, args json.RawMessage, session, token string) string {
	h := hmac.New(sha256.New, c.key)
	h.Write([]byte("moodlemcp-bind-v1\x00"))
	for _, part := range [][]byte{[]byte(tool), args, []byte(session), []byte(token)} {
		h.Write(part)
		h.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is the store key of a token: the token itself is never kept.
func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return base64.RawURLEncoding.EncodeToString(s[:])
}

// zoneName is the name of the zone a preview's times are shown in; the
// preview hash leaves it out.
type zoneName string

// previewHash is the hash of a preview's summary, details and warning:
// the confirmation of a call is bound to what the user was shown. Times
// count as Unix seconds and the display zone not at all, so the same
// preview shown in another zone still matches.
func previewHash(p Preview) string {
	p.Details, _ = zoneFree(p.Details).(map[string]any)
	raw, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	s := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(s[:])
}

// zoneFree copies v with every stamp as its Unix time and every zone
// name left out.
func zoneFree(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			if _, ok := e.(zoneName); !ok {
				out[k] = zoneFree(e)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = zoneFree(e)
		}
		return out
	case *stamp:
		if x == nil {
			return nil
		}
		return x.Unix()
	case stamp:
		return x.Unix()
	}
	return v
}

// issue returns a new one-time token for a binding and a preview hash.
func (c *confirmer) issue(ctx context.Context, bind, preview string) (string, error) {
	tok, err := randomString(24)
	if err != nil {
		return "", err
	}
	tok = "mc_" + tok
	now := c.now()
	if err := c.store.PutToken(ctx, hashToken(tok), bind+"."+preview, now.Add(c.ttl), now); err != nil {
		return "", c.storeError(ctx, "put token", err)
	}
	return tok, nil
}

// redeem uses up a token; it must belong to bind. It returns the hash of
// the confirmed preview. A token offered for other arguments is used up
// too: it was seen.
func (c *confirmer) redeem(ctx context.Context, tok, bind string) (string, error) {
	stored, ok, err := c.store.TakeToken(ctx, hashToken(tok), c.now())
	if err != nil {
		return "", c.storeError(ctx, "take token", err)
	}
	if !ok {
		return "", errConfirmUnknown
	}
	b, preview, _ := strings.Cut(stored, ".")
	if !hmac.Equal([]byte(b), []byte(bind)) {
		return "", errConfirmOther
	}
	return preview, nil
}

type stateBody struct {
	Nonce   string `json:"n"`
	Expires int64  `json:"e"`
	Bind    string `json:"b"`
	Preview string `json:"p"`
}

// newState signs a request state for bind and a preview hash.
func (c *confirmer) newState(bind, preview string) (string, error) {
	nonce, err := randomString(16)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(stateBody{Nonce: nonce, Expires: c.now().Add(c.ttl).Unix(), Bind: bind, Preview: preview})
	if err != nil {
		return "", err
	}
	b := base64.RawURLEncoding.EncodeToString(body)
	return b + "." + c.sign(b), nil
}

func (c *confirmer) sign(s string) string {
	m := hmac.New(sha256.New, c.key)
	m.Write([]byte("moodlemcp-confirm-v1\x00" + s))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// verifyState checks a request state and uses up its nonce; it returns
// the hash of the confirmed preview.
func (c *confirmer) verifyState(ctx context.Context, state, bind string) (string, error) {
	b, sig, ok := strings.Cut(state, ".")
	if !ok || len(state) > 1000 || !hmac.Equal([]byte(sig), []byte(c.sign(b))) {
		return "", errConfirmUnknown
	}
	raw, err := base64.RawURLEncoding.DecodeString(b)
	if err != nil {
		return "", errConfirmUnknown
	}
	var body stateBody
	if json.Unmarshal(raw, &body) != nil || body.Nonce == "" {
		return "", errConfirmUnknown
	}
	exp := time.Unix(body.Expires, 0)
	now := c.now()
	if now.After(exp) {
		return "", errConfirmUnknown
	}
	fresh, err := c.store.ClaimNonce(ctx, body.Nonce, exp, now)
	if err != nil {
		return "", c.storeError(ctx, "claim nonce", err)
	}
	if !fresh {
		return "", errConfirmUnknown
	}
	if !hmac.Equal([]byte(body.Bind), []byte(bind)) {
		return "", errConfirmOther
	}
	return body.Preview, nil
}

// splitConfirm removes the confirm argument and returns the arguments in
// a canonical form (keys sorted), so the binding does not depend on the
// key order a client sends.
func splitConfirm(args json.RawMessage) (json.RawMessage, string, error) {
	m := map[string]any{}
	if len(bytes.TrimSpace(args)) > 0 && string(bytes.TrimSpace(args)) != "null" {
		dec := json.NewDecoder(bytes.NewReader(args))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil {
			return nil, "", inputError("the arguments must be a JSON object")
		}
	}
	tok := ""
	if v, ok := m[ConfirmArg]; ok {
		s, isString := v.(string)
		if !isString {
			return nil, "", inputError("confirm must be the token string of the preview")
		}
		tok = s
		delete(m, ConfirmArg)
	}
	out, err := json.Marshal(m)
	return out, tok, err
}

// withConfirmProperty adds the confirm argument to a write tool's schema.
func withConfirmProperty(schema map[string]any) map[string]any {
	out := maps.Clone(schema)
	props := map[string]any{}
	if p, ok := schema["properties"].(map[string]any); ok {
		props = maps.Clone(p)
	}
	props[ConfirmArg] = map[string]any{
		"type": "string", "maxLength": 100,
		"description": "One-time token of the preview; send it only after the user agreed to that preview. Omit it at first.",
	}
	out["properties"] = props
	return out
}

// Errors with fixed public texts.

// inputError is a mistake in the arguments; its text is shown as is.
type inputError string

func (e inputError) Error() string { return string(e) }

var (
	errInternal   = errors.New("internal error")
	errNoToken    = errors.New("no Moodle token is available for this connection")
	errTooLarge   = errors.New("the answer is too large; narrow the request (one course, a smaller page)")
	errNotInScope = errors.New("this Moodle course is not part of this connection's access")
	// errCourseCheck is a failing CourseFilterPolicy.
	errCourseCheck = errors.New("the course access check failed; try again later")
)

// lateText is the public text of a timeout.
const lateText = "Moodle did not answer in time"

// PublicError reduces an error to a text that may be shown: never a URL,
// token or Moodle answer.
func PublicError(err error) string {
	var me *moodle.Error
	var ie inputError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ie):
		return ie.Error()
	case errors.As(err, &me):
		// Before ErrAuth: a refused token's *Error names the likely cause.
		return me.Msg
	case errors.Is(err, moodle.ErrAuth):
		return moodle.ErrAuth.Error()
	case errors.Is(err, moodle.ErrNotReadOnly), errors.Is(err, moodle.ErrNotWritable),
		errors.Is(err, errConfirmUnknown), errors.Is(err, errConfirmOther), errors.Is(err, ErrConfirmFull), errors.Is(err, errConfirmStore), errors.Is(err, errNoToken),
		errors.Is(err, errPreviewChanged), errors.Is(err, errMaybeWritten),
		errors.Is(err, errTooLarge), errors.Is(err, errNotInScope), errors.Is(err, errCourseCheck), errors.Is(err, errInternal):
		return err.Error()
	case errors.Is(err, netguard.ErrBlocked):
		return "the Moodle address is not allowed"
	case errors.Is(err, netguard.ErrTooLarge):
		return "Moodle sent too much data"
	case isTimeout(err):
		return lateText
	case errors.Is(err, context.Canceled):
		return "the call was canceled"
	default:
		return "Moodle could not be reached; try again later"
	}
}

// isTimeout tells whether an error is a deadline or a network timeout.
func isTimeout(err error) bool {
	var ne net.Error
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}
