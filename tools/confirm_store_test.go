// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// replicas returns two registries as two replicas of one host would run
// them: the same confirm key, and the given store (nil: each its own
// in-memory store).
func replicas(t *testing.T, store tools.ConfirmStore) (a, b *tools.Registry) {
	t.Helper()
	key := []byte(strings.Repeat("k", 32))
	clock := func() time.Time { return time.Unix(testmoodle.Now, 0) }
	storeA, storeB := store, store
	if store == nil {
		storeA, storeB = tools.NewMemoryConfirmStore(), tools.NewMemoryConfirmStore()
	}
	var err error
	if a, err = tools.New(clientFor(), tools.Options{ConfirmKey: key, ConfirmStore: storeA, Now: clock}); err != nil {
		t.Fatal(err)
	}
	if b, err = tools.New(clientFor(), tools.Options{ConfirmKey: key, ConfirmStore: storeB, Now: clock}); err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestSharedStoreStopsCrossReplicaReplay(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	a, b := replicas(t, tools.NewMemoryConfirmStore())
	args := `{"cmid":502}`
	accept := func(state string) tools.Confirm {
		return tools.Confirm{Mode: tools.ModeMRTR, State: state, Answered: true, Accepted: true}
	}
	e.reg = a
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR})
	if ans := e.call(tools.ToolMarkDone, args, accept(p.State)); ans.Err != "" || writes(e) != 1 {
		t.Fatalf("first redeem: %q", ans.Err)
	}
	e.reg = b
	if ans := e.call(tools.ToolMarkDone, args, accept(p.State)); !strings.Contains(ans.Err, "unknown, used or expired") || writes(e) != 1 {
		t.Fatalf("replayed on the other replica: %q, %d writes", ans.Err, writes(e))
	}

	// A token issued by one replica is redeemed once by the other.
	e.reg = a
	p = e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	e.reg = b
	if ans := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{}); ans.Err != "" || writes(e) != 2 {
		t.Fatalf("token across replicas: %q", ans.Err)
	}
	e.reg = a
	if ans := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{}); ans.Err == "" || writes(e) != 2 {
		t.Fatal("a token worked twice across replicas")
	}
}

// Documents the limit of a store per replica: an in-memory store per
// replica cannot know the nonces another replica used, so an MRTR state
// confirmed on one replica verifies once more on another (two writes).
// Hosts with replicas must share one Options.ConfirmStore (see
// TestSharedStoreStopsCrossReplicaReplay); New refuses a ConfirmKey
// without any store, but cannot tell two separate stores apart. A confirm token, by
// contrast, lives only in the store that issued it and is refused
// elsewhere.
func TestPerReplicaStoresDocumentTheReplayLimit(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	a, b := replicas(t, nil)
	args := `{"cmid":502}`
	accept := tools.Confirm{Mode: tools.ModeMRTR, Answered: true, Accepted: true}
	e.reg = a
	p := e.preview(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR})
	accept.State = p.State
	e.call(tools.ToolMarkDone, args, accept)
	e.reg = b
	e.call(tools.ToolMarkDone, args, accept)
	if writes(e) != 2 {
		t.Fatalf("%d writes; the documented per-replica limit changed (update the docs and this test)", writes(e))
	}
	// A token lives only in the store of the replica that issued it.
	e.reg = a
	p = e.preview(tools.ToolMarkDone, args, tools.Confirm{})
	e.reg = b
	if ans := e.call(tools.ToolMarkDone, withConfirm(args, p.Token), tools.Confirm{}); !strings.Contains(ans.Err, "unknown, used or expired") || writes(e) != 2 {
		t.Errorf("a token of another replica's own store: %q, %d writes", ans.Err, writes(e))
	}
}

func TestMemoryConfirmStore(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := tools.NewMemoryConfirmStore()
	now := time.Unix(testmoodle.Now, 0)
	exp := now.Add(time.Minute)
	if ok, err := s.ClaimNonce(ctx, "n1", exp, now); !ok || err != nil {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, _ := s.ClaimNonce(ctx, "n1", exp, now); ok {
		t.Error("a nonce was claimed twice")
	}
	// After its expiry a nonce is forgotten (the state has expired too).
	if ok, _ := s.ClaimNonce(ctx, "n1", now.Add(2*time.Minute), now.Add(90*time.Second)); !ok {
		t.Error("an expired nonce is still kept")
	}
	if err := s.PutToken(ctx, "t1", "bind", exp, now); err != nil {
		t.Fatal(err)
	}
	if b, ok, _ := s.TakeToken(ctx, "t1", now); !ok || b != "bind" {
		t.Fatalf("take: %q %v", b, ok)
	}
	if _, ok, _ := s.TakeToken(ctx, "t1", now); ok {
		t.Error("a token was taken twice")
	}
	if err := s.PutToken(ctx, "t2", "bind", exp, now); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.TakeToken(ctx, "t2", now.Add(2*time.Minute)); ok {
		t.Error("an expired token was taken")
	}
}

func TestMemoryConfirmStoreIsBounded(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := tools.NewMemoryConfirmStore()
	now := time.Unix(testmoodle.Now, 0)
	exp := now.Add(time.Minute)
	var nonceErr, tokenErr error
	for i := range tools.MaxPendingConfirmations + 1 {
		k := strings.Repeat("x", 3) + time.Duration(i).String()
		if _, err := s.ClaimNonce(ctx, k, exp, now); err != nil {
			nonceErr = err
		}
		if err := s.PutToken(ctx, k, "b", exp, now); err != nil {
			tokenErr = err
		}
	}
	if nonceErr == nil || tokenErr == nil {
		t.Errorf("no cap: nonces %v, tokens %v", nonceErr, tokenErr)
	}
	// Once they expire there is room again.
	later := now.Add(2 * time.Minute)
	if ok, err := s.ClaimNonce(ctx, "fresh", later.Add(time.Minute), later); !ok || err != nil {
		t.Errorf("after expiry: %v %v", ok, err)
	}
}
