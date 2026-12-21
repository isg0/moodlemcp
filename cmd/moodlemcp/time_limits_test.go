// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"
	"time"
)

// The time limits of the login and the link handler. Each bounds a wait
// the user sits through: zero would fail the step at once (no login
// request, no link handler, no click), and a much longer one would leave
// a login hanging on a site or tool that never answers.
//   - loginTimeout: the password login request to login/token.php.
//   - toolTimeout: one run of xdg-mime or reg.exe registering the link.
//   - browserClickWait: how long a login whose stdin ended waits for the
//     click on Moodle's link, which errBrowserNoClick names to the user.
func TestLoginTimeLimits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ got, want time.Duration }{
		"loginTimeout":     {loginTimeout, 30 * time.Second},
		"toolTimeout":      {toolTimeout, 15 * time.Second},
		"browserClickWait": {browserClickWait, 15 * time.Minute},
		"handoffTimeout":   {handoffTimeout, 10 * time.Second},
	} {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
}
