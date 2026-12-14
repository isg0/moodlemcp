// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/tools"
)

// A StaticSession never prints its token, also as a value copy and in a
// structured log.
func TestStaticSessionValueNeverPrintsTheToken(t *testing.T) {
	t.Parallel()
	const secret = "tok-MARKED-0123456789"
	p := &tools.StaticSession{SiteURL: mustURL(t, "https://moodle.example.org"), TokenValue: secret}
	v := *p
	var outs []string
	for _, f := range []string{"%v", "%+v", "%#v", "%s"} {
		outs = append(outs, fmt.Sprintf(f, v), fmt.Sprintf(f, p), fmt.Sprintf(f, []any{v, p}))
	}
	var b bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&b, nil))
	log.Info("x", "session", v, "ptr", p)
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "session", v, "ptr", p)
	outs = append(outs, b.String())
	for _, o := range outs {
		if strings.Contains(o, secret) {
			t.Errorf("the token printed: %s", o)
		}
	}
	if !strings.Contains(b.String(), "moodle.example.org") {
		t.Errorf("the log lost the site: %s", b.String())
	}
}
