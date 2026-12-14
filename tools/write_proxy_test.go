// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// A proxy or web page answer after the write reached Moodle says the write
// may have been applied: the model must not send it again.
func TestWriteAfterProxyErrorMayHaveBeenApplied(t *testing.T) {
	t.Parallel()
	const want = "the write may have been applied; check Moodle before trying again"
	cases := map[string]func(w http.ResponseWriter){
		"502 from a proxy": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "<html>Bad Gateway</html>")
		},
		"503 maintenance": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusServiceUnavailable)
		},
		"403 web page": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, "<html>Forbidden</html>")
		},
		"429 without a body": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusTooManyRequests)
		},
		"200 web page": func(w http.ResponseWriter) {
			_, _ = io.WriteString(w, "<html>Login</html>")
		},
		"302 redirect": func(w http.ResponseWriter) {
			w.Header().Set("Location", "/login/index.php")
			w.WriteHeader(http.StatusFound)
		},
	}
	for name, answer := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := writeEnv(t)
			interceptWrites(t, e, moodle.FnAddDiscussion, answer)
			a := e.confirmed(tools.ToolForumPost, `{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`)
			if a.Err != want {
				t.Errorf("error %q, want %q", a.Err, want)
			}
			if writes(e) != 1 {
				t.Errorf("%d writes reached Moodle, want 1", writes(e))
			}
		})
	}
}

// Moodle's own exception answer, also with a 4xx status, says nothing was
// applied and keeps its code.
func TestWriteMoodleExceptionWith4xxIsDefinite(t *testing.T) {
	t.Parallel()
	e := writeEnv(t)
	interceptWrites(t, e, moodle.FnAddDiscussion, func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"exception":"moodle_exception","errorcode":"cannotcreatediscussion","message":"x"}`)
	})
	a := e.confirmed(tools.ToolForumPost, `{"forumId":32,"courseId":12,"subject":"Study group","message":"Who joins?"}`)
	if strings.Contains(a.Err, "may have been") || !strings.Contains(a.Err, "cannotcreatediscussion") {
		t.Errorf("refusal: %q", a.Err)
	}
}
