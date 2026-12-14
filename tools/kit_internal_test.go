// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"strings"
	"testing"
)

func TestDecodeArgsRejectsTrailingData(t *testing.T) {
	t.Parallel()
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

func TestDecodeArgsNamesTheField(t *testing.T) {
	t.Parallel()
	var in struct {
		N int `json:"n"`
	}
	err := decodeArgs([]byte(`{"n":"MARKEDVALUE"}`), &in)
	if err == nil || !strings.Contains(err.Error(), "n has the wrong type") || strings.Contains(err.Error(), "MARKED") {
		t.Errorf("type: %v", err)
	}
	err = decodeArgs([]byte(`{"other":1}`), &in)
	if err == nil || !strings.Contains(err.Error(), "invalid arguments") {
		t.Errorf("unknown field: %v", err)
	}
}

func TestArgProblemNeverQuotesTheInput(t *testing.T) {
	t.Parallel()
	var in struct {
		N int `json:"n"`
	}
	for _, raw := range []string{`{"MARKEDVALUE":1}`, `{"n":1,"n2":{"MARKEDVALUE"}}`} {
		err := decodeArgs([]byte(raw), &in)
		if err == nil || err.Error() != "invalid arguments: unknown or malformed argument" {
			t.Errorf("%s: %v", raw, err)
		}
	}
}
