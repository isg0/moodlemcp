// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o deadline reached" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestPublicErrorFindsTimeoutsByType(t *testing.T) {
	t.Parallel()
	const late = "Moodle did not answer in time"
	if got := tools.PublicError(fmt.Errorf("post: %w", timeoutError{})); got != late {
		t.Errorf("a net.Error timeout: %q", got)
	}
	if got := tools.PublicError(errors.New("lookup timeout.example.org: no such host")); got == late {
		t.Errorf("a text with timeout in it counts as a timeout: %q", got)
	}
}
