// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"strings"
	"testing"
)

// endless is input that never ends a line; it counts what was read.
type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	const most = 64 << 20
	if e.n >= most {
		return 0, nil
	}
	for i := range p {
		p[i] = 'a'
	}
	e.n += len(p)
	return len(p), nil
}

// A prompt reads at most a little more than a token: input without a
// line end is refused without being read to its end.
func TestAPromptReadsABoundedLine(t *testing.T) {
	t.Parallel()
	in := &endless{}
	_, err := readLine(t.Context(), bufio.NewReader(in))
	if err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("an endless line: %v", err)
	}
	if in.n > 4*maxTokenFile+bufio.MaxScanTokenSize {
		t.Errorf("read %d bytes of an endless line", in.n)
	}
}
