// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"sync/atomic"
)

// lateCancel is a context that turns canceled after its Err was asked
// after times: a deadline that passes while a reader is in the middle of
// a long loop.
type lateCancel struct {
	context.Context //nolint:containedctx // a test context that wraps Background.
	after           int64
	calls           atomic.Int64
}

func cancelAfter(n int64) *lateCancel {
	return &lateCancel{Context: context.Background(), after: n}
}

func (c *lateCancel) Err() error {
	if c.calls.Add(1) > c.after {
		return context.Canceled
	}
	return nil
}
