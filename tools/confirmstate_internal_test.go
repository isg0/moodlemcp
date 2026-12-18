// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// failStore fails every operation, as a shared store that is down does.
type failStore struct{ err error }

func (s failStore) PutToken(context.Context, string, string, time.Time, time.Time) error {
	return s.err
}
func (s failStore) TakeToken(context.Context, string, time.Time) (string, bool, error) {
	return "", false, s.err
}
func (s failStore) ClaimNonce(context.Context, string, time.Time, time.Time) (bool, error) {
	return false, s.err
}

func testConfirmer(t *testing.T, store ConfirmStore, now time.Time) *confirmer {
	t.Helper()
	c, err := newConfirmer(nil, time.Minute, func() time.Time { return now }, store, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A request state is accepted only when it is signed, well formed,
// fresh and for this call: a signed state whose body is no base64, no
// JSON or has no nonce, an expired one and one for another call are all
// refused.
func TestVerifyStateRefusesBadStates(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	c := testConfirmer(t, nil, now)
	signed := func(b string) string { return b + "." + c.sign(b) }
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, st := range map[string]string{
		"not base64": signed("!!!"),
		"not JSON":   signed(enc("nope")),
		"no nonce":   signed(enc(`{"e":1800000060,"b":"x","p":"y"}`)),
		"expired":    signed(enc(`{"n":"abc","e":1799999999,"b":"x","p":"y"}`)),
		"unsigned":   enc(`{"n":"abc","e":1800000060,"b":"x","p":"y"}`) + ".sig",
	} {
		if _, err := c.verifyState(t.Context(), st, "x"); !errors.Is(err, errConfirmUnknown) {
			t.Errorf("%s: %v", name, err)
		}
	}
	good, err := c.newState("bind", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.verifyState(t.Context(), good, "other"); !errors.Is(err, errConfirmOther) {
		t.Errorf("another call: %v", err)
	}
	if _, err := c.verifyState(t.Context(), good, "bind"); !errors.Is(err, errConfirmUnknown) {
		t.Errorf("a used nonce: %v", err)
	}
}

// A store that fails refuses the confirmation with a fixed text that
// never carries the store's own error (it may name hosts or keys); a
// full store says so.
func TestConfirmStoreFailureIsPublicText(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	secret := errors.New("redis at 10.0.0.7:6379 refused AUTH")
	c := testConfirmer(t, failStore{secret}, now)
	if _, err := c.issue(t.Context(), "bind", "hash"); !errors.Is(err, errConfirmStore) || strings.Contains(err.Error(), "10.0.0.7") {
		t.Errorf("issue: %v", err)
	}
	st, err := c.newState("bind", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.verifyState(t.Context(), st, "bind"); !errors.Is(err, errConfirmStore) {
		t.Errorf("verify: %v", err)
	}
	full := testConfirmer(t, failStore{ErrConfirmFull}, now)
	if _, err := full.issue(t.Context(), "bind", "hash"); !errors.Is(err, ErrConfirmFull) {
		t.Errorf("full: %v", err)
	}
}

// The confirm argument must be a string and the arguments an object.
func TestSplitConfirmRefusesOtherShapes(t *testing.T) {
	t.Parallel()
	if _, _, err := splitConfirm([]byte(`[1,2]`)); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Errorf("array: %v", err)
	}
	if _, _, err := splitConfirm([]byte(`{"cmid":5,"confirm":7}`)); err == nil || !strings.Contains(err.Error(), "token string") {
		t.Errorf("number: %v", err)
	}
	if args, tok, err := splitConfirm([]byte(`{"b":1,"confirm":"mc_x","a":2}`)); err != nil || tok != "mc_x" || string(args) != `{"a":2,"b":1}` {
		t.Errorf("split: %s %q %v", args, tok, err)
	}
}
