// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// brokenStore fails every operation, as a shared store does when its
// database is down. Its error text must never reach the caller.
type brokenStore struct{}

var errDown = errors.New("db at 10.0.0.5 refused: secret-detail")

func (brokenStore) PutToken(context.Context, string, string, time.Time, time.Time) error {
	return errDown
}
func (brokenStore) TakeToken(context.Context, string, time.Time) (string, bool, error) {
	return "", false, errDown
}
func (brokenStore) ClaimNonce(context.Context, string, time.Time, time.Time) (bool, error) {
	return false, errDown
}

// lockedBuffer is a log sink safe for concurrent writes.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestConfirmStoreFailureHasItsOwnText(t *testing.T) {
	t.Parallel()
	const want = "confirmation storage is unavailable; try again"
	for _, mode := range []tools.Mode{tools.ModeToken, tools.ModeMRTR} {
		e := writeEnv(t)
		var logs lockedBuffer
		reg, err := tools.New(clientFor(), tools.Options{ConfirmStore: brokenStore{}, Log: slog.New(slog.NewTextHandler(&logs, nil)),
			Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
		if err != nil {
			t.Fatal(err)
		}
		e.reg = reg
		args := `{"cmid":502}`
		var a *tools.Answer
		if mode == tools.ModeToken {
			// Issuing the token fails.
			a = e.call(tools.ToolMarkDone, args, tools.Confirm{})
			if a.Err != want {
				t.Errorf("token issue: %q", a.Err)
			}
			a = e.call(tools.ToolMarkDone, withConfirm(args, "mc_whatever"), tools.Confirm{})
		} else {
			p := e.preview(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR})
			a = e.call(tools.ToolMarkDone, args, tools.Confirm{Mode: tools.ModeMRTR, State: p.State, Answered: true, Accepted: true})
		}
		if a.Err != want || writes(e) != 0 {
			t.Errorf("mode %d redeem: %q, %d writes", mode, a.Err, writes(e))
		}
		out := logs.String()
		if !strings.Contains(out, "confirmation store") || strings.Contains(out, "secret-detail") || strings.Contains(out, "cmid") {
			t.Errorf("mode %d log: %s", mode, out)
		}
	}
}
