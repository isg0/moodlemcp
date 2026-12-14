// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// ErrWriteFunction is a plain sentinel: no caller can change its text
// for everyone. Each refusal is its own *moodle.Error with the public
// text, and errors.Is still finds the sentinel.
func TestWriteRefusalIsItsOwnError(t *testing.T) {
	t.Parallel()
	if _, ok := errors.AsType[*moodle.Error](moodle.ErrWriteFunction); ok {
		t.Fatal("ErrWriteFunction is a mutable *moodle.Error")
	}
	ws := open(t, testmoodle.New(t))
	var out any
	err := ws.Call(t.Context(), moodle.FnAddPost, nil, &out)
	me, ok := errors.AsType[*moodle.Error](err)
	if !ok || !errors.Is(err, moodle.ErrWriteFunction) || me.Msg != moodle.ErrWriteFunction.Error() || me.Code != "writefunction" {
		t.Fatalf("Call = %#v", err)
	}
	me.Msg = "changed"
	if err := ws.Call(t.Context(), moodle.FnAddPost, nil, &out); err.Error() == "changed" {
		t.Error("a refusal shares its value with the next one")
	}
}
