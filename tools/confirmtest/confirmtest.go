// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package confirmtest is the conformance suite of a tools.ConfirmStore.
// A host that shares confirmations between replicas (a database or a
// cache with expiring keys) runs it against its own store:
//
//	func TestMyStore(t *testing.T) {
//		confirmtest.Run(t, func(t *testing.T) tools.ConfirmStore { return newMyStore(t) })
//	}
//
// newStore must return an empty store for every subtest. The suite runs
// at the wall clock's time, and a store must decide expiry by the now
// argument of each call (a key TTL is for cleanup only). The suite
// checks that a token is taken once, also under concurrent calls; that a
// nonce is claimed once, also under concurrent calls; that expired
// entries are gone; that a store that refuses for being full returns
// tools.ErrConfirmFull and keeps what it holds; and that unknown keys are
// no errors.
package confirmtest

import (
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/tools"
)

// check is one conformance check of a store at the time now (the wall
// clock when the suite runs: a store whose keys expire in real time
// passes; a store compares expiry with the now it is given).
type check func(t testing.TB, s tools.ConfirmStore, now time.Time)

// checks are the conformance checks by subtest name, in order.
var checks = []struct {
	name string
	run  check
}{
	{"TokenTakenOnce", tokenTakenOnce}, {"ConcurrentTake", concurrentTake}, {"NonceClaimedOnce", nonceClaimedOnce},
	{"ConcurrentClaim", concurrentClaim}, {"Expiry", expiry}, {"Cap", capacity}, {"UnknownKeys", unknownKeys},
}

// Run runs the conformance suite against stores from newStore.
func Run(t *testing.T, newStore func(t *testing.T) tools.ConfirmStore) {
	t.Helper()
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) { c.run(t, newStore(t), time.Now()) })
	}
}

func tokenTakenOnce(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := s.PutToken(ctx, "k1", "bind-1", now.Add(time.Minute), now); err != nil {
		t.Fatalf("put: %v", err)
	}
	bind, ok, err := s.TakeToken(ctx, "k1", now)
	if err != nil || !ok || bind != "bind-1" {
		t.Fatalf("take: %q %v %v", bind, ok, err)
	}
	if _, ok, err := s.TakeToken(ctx, "k1", now); ok || err != nil {
		t.Errorf("second take: %v %v", ok, err)
	}
}

func concurrentTake(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	if err := s.PutToken(ctx, "k", "b", now.Add(time.Minute), now); err != nil {
		t.Fatalf("put: %v", err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if _, ok, err := s.TakeToken(ctx, "k", now); ok && err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("a token was taken %d times by concurrent calls", wins.Load())
	}
}

func nonceClaimedOnce(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	exp := now.Add(time.Minute)
	if ok, err := s.ClaimNonce(ctx, "n1", exp, now); !ok || err != nil {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	if ok, err := s.ClaimNonce(ctx, "n1", exp, now); ok || err != nil {
		t.Errorf("second claim: %v %v", ok, err)
	}
}

func concurrentClaim(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			if ok, err := s.ClaimNonce(ctx, "n", now.Add(time.Minute), now); ok && err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("a nonce was claimed %d times by concurrent calls", wins.Load())
	}
}

func expiry(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	exp := now.Add(time.Minute)
	if err := s.PutToken(ctx, "k", "b", exp, now); err != nil {
		t.Fatalf("put: %v", err)
	}
	if _, ok, err := s.TakeToken(ctx, "k", exp.Add(time.Second)); ok || err != nil {
		t.Errorf("an expired token was taken: %v %v", ok, err)
	}
	if ok, err := s.ClaimNonce(ctx, "n", exp, now); !ok || err != nil {
		t.Fatalf("claim: %v %v", ok, err)
	}
	// A nonce is kept until it expires.
	if ok, err := s.ClaimNonce(ctx, "n", exp, now.Add(30*time.Second)); ok || err != nil {
		t.Errorf("a nonce before its expiry was claimed again: %v %v", ok, err)
	}
}

// capacity fills a store past tools.MaxPendingConfirmations: a store
// may hold them all, or refuse with tools.ErrConfirmFull, but never
// forget what it holds to make room.
func capacity(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	exp := now.Add(time.Minute)
	n := tools.MaxPendingConfirmations + 1
	for i := range n {
		k := "c" + strconv.Itoa(i)
		if err := s.PutToken(ctx, k, "b", exp, now); err != nil && !errors.Is(err, tools.ErrConfirmFull) {
			t.Fatalf("put %d: %v, want nil or tools.ErrConfirmFull", i, err)
		}
		if _, err := s.ClaimNonce(ctx, k, exp, now); err != nil && !errors.Is(err, tools.ErrConfirmFull) {
			t.Fatalf("claim %d: %v, want nil or tools.ErrConfirmFull", i, err)
		}
	}
	if _, ok, err := s.TakeToken(ctx, "c0", now); !ok || err != nil {
		t.Errorf("the first token went when the store filled up: %v %v", ok, err)
	}
	if ok, err := s.ClaimNonce(ctx, "c0", exp, now); ok || err != nil {
		t.Errorf("the first nonce was forgotten when the store filled up: %v %v", ok, err)
	}
}

func unknownKeys(t testing.TB, s tools.ConfirmStore, now time.Time) {
	t.Helper()
	ctx := t.Context()
	if bind, ok, err := s.TakeToken(ctx, "never-put", now); ok || err != nil || bind != "" {
		t.Errorf("unknown token: %q %v %v", bind, ok, err)
	}
}
