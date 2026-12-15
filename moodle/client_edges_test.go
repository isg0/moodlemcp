// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// doerFunc answers requests without a network.
type doerFunc func(*http.Request) (*http.Response, error)

func (f doerFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// fixed answers every request with status and body; length is the
// announced Content-Length (-1: none).
func fixed(status int, body string, length int64) doerFunc {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), ContentLength: length,
			Header: http.Header{}}, nil
	}
}

var edgeSite = &url.URL{Scheme: "https", Host: "moodle.example.org"}

// A form goes out with numeric indexes in number order: PHP answers a
// batch in body order, so requests[20] must follow requests[3].
func TestFormKeepsIndexesInNumberOrder(t *testing.T) {
	t.Parallel()
	var body string
	c := moodle.New(doerFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		return fixed(http.StatusOK, `{}`, -1)(r)
	}))
	params := url.Values{"r[30]": {"c"}, "r[3]": {"a"}, "r[20]": {"b"}, "r[100]": {"d"}, "r[0]": {"z"}}
	var out map[string]any
	if err := c.Call(t.Context(), edgeSite, "tok-0123456789", "f", params, &out); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for pair := range strings.SplitSeq(body, "&") {
		k, _, _ := strings.Cut(pair, "=")
		if k, _ = url.QueryUnescape(k); strings.HasPrefix(k, "r[") {
			keys = append(keys, k)
		}
	}
	if got := strings.Join(keys, " "); got != "r[0] r[3] r[20] r[30] r[100]" {
		t.Errorf("form order %q", got)
	}
}

// An answer of exactly the 32 MiB cap is read; one byte more is
// ErrTooLarge.
func TestAnswerSizeCap(t *testing.T) {
	t.Parallel()
	const capBytes = 32 << 20
	exact := `"` + strings.Repeat("a", capBytes-2) + `"`
	var s string
	err := moodle.New(fixed(http.StatusOK, exact, capBytes)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &s)
	if err != nil || len(s) != capBytes-2 {
		t.Errorf("answer of exactly the cap: %d bytes, %v", len(s), err)
	}
	over := `"` + strings.Repeat("a", capBytes-1) + `"`
	err = moodle.New(fixed(http.StatusOK, over, -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &s)
	if !errors.Is(err, netguard.ErrTooLarge) {
		t.Errorf("answer over the cap: %v", err)
	}
}

// A Content-Length far past the cap does not reserve that much memory;
// the answer is read for what it is.
func TestAnnouncedLengthIsNotTrusted(t *testing.T) {
	t.Parallel()
	var out map[string]int
	err := moodle.New(fixed(http.StatusOK, `{"a":1}`, 1<<62)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
	if err != nil || out["a"] != 1 {
		t.Errorf("answer with a huge Content-Length: %v %v", out, err)
	}
}

// Empty answers give fixed errors, not a crash.
func TestEmptyAnswers(t *testing.T) {
	t.Parallel()
	var out map[string]any
	err := moodle.New(fixed(http.StatusOK, "  ", -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
	if err == nil || !strings.Contains(err.Error(), "unreadable answer") {
		t.Errorf("empty 200: %v", err)
	}
	err = moodle.New(fixed(http.StatusForbidden, "", -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
	if err == nil || err.Error() != "Moodle answered 403" {
		t.Errorf("empty 403: %v", err)
	}
}

// HTTP 400 with a web page is a refusal by something in front of
// Moodle, not a redirect.
func TestHTTP400IsARefusal(t *testing.T) {
	t.Parallel()
	var out map[string]any
	err := moodle.New(fixed(http.StatusBadRequest, "<html>Bad request</html>", -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
	if err == nil || !strings.Contains(err.Error(), "refused the request (HTTP 400)") || errors.Is(err, moodle.ErrNotMoodle) {
		t.Errorf("HTTP 400: %v", err)
	}
}

// An error code keeps letters, digits and underscores only, up to 60.
func TestErrorCodeKeepsSafeCharacters(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"aAzZ09_":                "aAzZ09_",
		"`a{z@A[Z/0:9-_ é.x":     "azAZ09_x",
		strings.Repeat("x", 70):  strings.Repeat("x", 60),
		strings.Repeat("ab", 30): strings.Repeat("ab", 30),
		strings.Repeat("y", 61):  strings.Repeat("y", 60),
		"<script>":               "script",
		"!!!":                    "error",
		"nopermissions x\"y'":    "nopermissionsxy",
	} {
		body := `{"exception":"moodle_exception","errorcode":` + quote(in) + `,"message":"m"}`
		var out map[string]any
		err := moodle.New(fixed(http.StatusOK, body, -1)).Call(t.Context(), edgeSite, "tok-0123456789", "f", nil, &out)
		var me *moodle.Error
		if !errors.As(err, &me) || me.Code != want {
			t.Errorf("code %q: got %v, want %q", in, err, want)
		}
	}
}

func quote(s string) string {
	b := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
	return `"` + b + `"`
}

// Site info without a user (id 0) is refused.
func TestSiteInfoNeedsAUser(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"0", "-1"} {
		c := moodle.New(fixed(http.StatusOK, `{"sitename":"S","userid":`+id+`,"functions":[]}`, -1))
		if _, err := c.SiteInfo(t.Context(), edgeSite, "tok-0123456789"); err == nil {
			t.Errorf("site info with user id %s was accepted", id)
		}
	}
	c := moodle.New(fixed(http.StatusOK, `{"sitename":"S","userid":1,"functions":[]}`, -1))
	if _, err := c.SiteInfo(t.Context(), edgeSite, "tok-0123456789"); err != nil {
		t.Errorf("site info with user id 1: %v", err)
	}
}
