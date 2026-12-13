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
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// Write confirmations (ADR 0001). A write call is bound to its tool, its
// exact arguments and the session; the confirmation of one call never
// confirms another. Token mode keeps a hash of each one-time token in
// memory; MRTR mode signs the request state with an HMAC and keeps the
// nonces it has seen, so a state confirms once.

// ConfirmArg is the argument of the token flow.
const ConfirmArg = "confirm"

var (
	errConfirmUnknown = errors.New("this confirmation is unknown, used or expired; call the tool again without confirm to get a new one")
	errConfirmOther   = errors.New("this confirmation belongs to another call: the arguments must be exactly those of the preview")
)

type confirmer struct {
	key  []byte
	ttl  time.Duration
	now  func() time.Time
	mu   sync.Mutex
	open map[string]pendingToken // by sha256 of the token
	used map[string]time.Time    // MRTR nonces seen, until they expire
}

type pendingToken struct {
	bind    string
	expires time.Time
}

func newConfirmer(key []byte, ttl time.Duration, now func() time.Time) (*confirmer, error) {
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
	}
	if len(key) < 32 {
		return nil, errors.New("tools: ConfirmKey must have at least 32 bytes")
	}
	return &confirmer{key: bytes.Clone(key), ttl: ttl, now: now, open: map[string]pendingToken{}, used: map[string]time.Time{}}, nil
}

// binding is the hash of what a confirmation confirms.
func binding(tool string, args json.RawMessage, session string) string {
	h := sha256.New()
	for _, part := range [][]byte{[]byte(tool), args, []byte(session)} {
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

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return string(s[:])
}

// sweep drops expired entries; the caller holds mu.
func (c *confirmer) sweep(now time.Time) {
	for k, p := range c.open {
		if now.After(p.expires) {
			delete(c.open, k)
		}
	}
	for k, exp := range c.used {
		if now.After(exp) {
			delete(c.used, k)
		}
	}
}

// issue returns a new one-time token for a binding.
func (c *confirmer) issue(bind string) (string, error) {
	tok, err := randomString(24)
	if err != nil {
		return "", err
	}
	tok = "mc_" + tok
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.sweep(now)
	if len(c.open) > 10_000 {
		return "", errors.New("too many pending confirmations; try again later")
	}
	c.open[hashToken(tok)] = pendingToken{bind: bind, expires: now.Add(c.ttl)}
	return tok, nil
}

// redeem uses up a token; it must belong to bind.
func (c *confirmer) redeem(tok, bind string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.sweep(now)
	key := hashToken(tok)
	p, ok := c.open[key]
	if !ok {
		return errConfirmUnknown
	}
	if !hmac.Equal([]byte(p.bind), []byte(bind)) {
		// A token offered for other arguments is burned too: it was seen.
		delete(c.open, key)
		return errConfirmOther
	}
	delete(c.open, key)
	return nil
}

type stateBody struct {
	Nonce   string `json:"n"`
	Expires int64  `json:"e"`
	Bind    string `json:"b"`
}

// newState signs a request state for bind.
func (c *confirmer) newState(bind string) (string, error) {
	nonce, err := randomString(16)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(stateBody{Nonce: nonce, Expires: c.now().Add(c.ttl).Unix(), Bind: bind})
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

// verifyState checks a request state and uses up its nonce.
func (c *confirmer) verifyState(state, bind string) error {
	b, sig, ok := strings.Cut(state, ".")
	if !ok || len(state) > 1000 || !hmac.Equal([]byte(sig), []byte(c.sign(b))) {
		return errConfirmUnknown
	}
	raw, err := base64.RawURLEncoding.DecodeString(b)
	if err != nil {
		return errConfirmUnknown
	}
	var body stateBody
	if json.Unmarshal(raw, &body) != nil || body.Nonce == "" {
		return errConfirmUnknown
	}
	exp := time.Unix(body.Expires, 0)
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.sweep(now)
	if now.After(exp) {
		return errConfirmUnknown
	}
	if _, seen := c.used[body.Nonce]; seen {
		return errConfirmUnknown
	}
	c.used[body.Nonce] = exp
	if !hmac.Equal([]byte(body.Bind), []byte(bind)) {
		return errConfirmOther
	}
	return nil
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
		"description": "Only for clients without MCP multi round-trip confirmation: the one-time token of the " +
			"preview, sent after the user agreed to exactly that preview. Leave it out on the first call.",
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
)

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
	case errors.Is(err, moodle.ErrAuth):
		return moodle.ErrAuth.Error()
	case errors.As(err, &me):
		return me.Msg
	case errors.Is(err, moodle.ErrNotReadOnly), errors.Is(err, moodle.ErrNotWritable),
		errors.Is(err, errConfirmUnknown), errors.Is(err, errConfirmOther), errors.Is(err, errNoToken),
		errors.Is(err, errTooLarge), errors.Is(err, errNotInScope), errors.Is(err, errInternal):
		return err.Error()
	case errors.Is(err, netguard.ErrBlocked):
		return "the Moodle address is not allowed"
	case errors.Is(err, netguard.ErrTooLarge):
		return "Moodle sent too much data"
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout"):
		return "Moodle did not answer in time"
	case errors.Is(err, context.Canceled):
		return "the call was canceled"
	default:
		return "Moodle could not be reached; try again later"
	}
}
