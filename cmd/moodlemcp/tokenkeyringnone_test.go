// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
)

// When the keyring was asked and had nothing, the error says so and that
// a closed unlock prompt looks the same, so "no token" is not a riddle.
//
//nolint:paralleltest // isolate sets environment variables (t.Setenv)
func TestNoTokenNamesTheKeyringItAsked(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("the secret-tool stand-in is for Linux and the BSDs")
	}
	isolate(t)
	f := testmoodle.New(t)
	k := newStandIn(t, "secret-tool", secretToolScript)
	e := map[string]string{"MOODLE_URL": f.URL(), "PATH": k.dir, "DBUS_SESSION_BUS_ADDRESS": testBus}
	code, _, errs := runCmd(t, []string{"check", "--allow-private-site"}, e, "")
	if code != 2 || !strings.Contains(errs, "no Moodle token") || !strings.Contains(errs, "has no token for "+f.URL()) || !strings.Contains(errs, "unlock") {
		t.Errorf("check with an empty keyring: %d %s", code, errs)
	}
}
