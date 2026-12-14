// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"
)

func TestDecodeArgsRejectsTrailingData(t *testing.T) {
	var in struct {
		N int `json:"n"`
	}
	for _, raw := range []string{`{"n":1} {"n":2}`, `{"n":1}x`, `{"n":1}]`} {
		err := decodeArgs([]byte(raw), &in)
		if err == nil || !strings.Contains(err.Error(), "trailing data") {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"n":1}`, " {\"n\":1}\n ", ``, `null`} {
		if err := decodeArgs([]byte(raw), &in); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
