// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/isg0/moodlemcp/admission"
)

// AdmissionRules is an optional extension of a Policy or a Session: a
// host that keeps the exam admission rule the user confirmed for a course
// (the host app's module admission rule) hands it to
// moodle_admission_progress. A nil rule means none is known. moodlemcp
// never makes a rule up: without one from the call or from the host the
// tool counts the points only and says that the rule is unknown.
type AdmissionRules interface {
	AdmissionRule(ctx context.Context, courseID int64) (*admission.Rule, error)
}

// hostRules finds the AdmissionRules of a call: the Policy's first, then
// the Session's (unwrapped from the registry's per-call session).
func hostRules(p Policy, s Session) AdmissionRules {
	if r, ok := p.(AdmissionRules); ok {
		return r
	}
	if u, ok := s.(interface{ Unwrap() Session }); ok {
		s = u.Unwrap()
	}
	if r, ok := s.(AdmissionRules); ok {
		return r
	}
	return nil
}

// CourseFilterPolicy is an optional extension of a Policy: a host that
// answers the course question for many courses at once (one database
// query) implements CourseFilter, and the tools ask it instead of
// CourseAllowed per course. It returns the ids of courseIDs the caller
// may use (any order); an error fails the tool call with a fixed text
// ("the course access check failed; try again later"), never the error's
// own. CourseAllowed must still answer alike: parts of the tools ask it
// for a single course.
type CourseFilterPolicy interface {
	CourseFilter(ctx context.Context, courseIDs []int64) ([]int64, error)
}

// StaticPolicy is a fixed policy for a single user (the standalone
// binary): read and discovery tools on, write tools only with Write, every
// course or only Courses, an optional rate limit and an audit log line per
// call (tool, outcome, duration; never arguments or answers).
type StaticPolicy struct {
	// Write turns the write tools on.
	Write bool
	// Courses limits the courses (Moodle ids); nil allows every course.
	// With a course limit the generic read-only call is off, since its
	// arguments cannot be scoped reliably (see UnscopedPolicy).
	Courses []int64
	// Limit counts calls (nil: no limit).
	Limit *Limiter
	// Log receives the audit lines (nil: none).
	Log *slog.Logger
}

// ToolAllowed implements Policy.
func (p *StaticPolicy) ToolAllowed(t *Tool) bool {
	switch {
	case t.Group == GroupWrite:
		return p.Write
	case t.Name == ToolCallReadOnly:
		return p.Courses == nil
	}
	return true
}

// AllowsUnscopedReads implements UnscopedPolicy: the generic read-only
// call runs only without a course limit.
func (p *StaticPolicy) AllowsUnscopedReads() bool { return p.Courses == nil }

// BeforeCall implements Policy.
func (p *StaticPolicy) BeforeCall(_ context.Context, _ *Tool) error {
	if p.Limit == nil {
		return nil
	}
	if ok, wait := p.Limit.Allow("all"); !ok {
		return fmt.Errorf("too many Moodle calls; try again in %d seconds", int(wait/time.Second)+1)
	}
	return nil
}

// CourseAllowed implements Policy.
func (p *StaticPolicy) CourseAllowed(_ context.Context, id int64) bool {
	if p.Courses == nil {
		return true
	}
	for _, c := range p.Courses {
		if c == id {
			return true
		}
	}
	return false
}

// AfterCall implements Policy.
func (p *StaticPolicy) AfterCall(ctx context.Context, e Event) {
	if p.Log == nil {
		return
	}
	attrs := []slog.Attr{slog.String("tool", e.Tool), slog.String("group", string(e.Group)),
		slog.String("outcome", string(e.Outcome)), slog.String("error", e.Error), slog.Int("requests", e.Requests),
		slog.Duration("duration", e.Duration)}
	if e.CourseID > 0 {
		attrs = append(attrs, slog.Int64("course", e.CourseID))
	}
	if e.Preview != "" {
		attrs = append(attrs, slog.String("preview", e.Preview))
	}
	p.Log.LogAttrs(ctx, slog.LevelInfo, "moodle tool call", attrs...)
}

// StaticSession is a session with a fixed site and token (the standalone
// binary). String, GoString and LogValue never print the token, also for
// a copy of the value.
type StaticSession struct {
	SiteURL *url.URL
	// TokenValue is the user's token; never logged.
	TokenValue string
}

// ID implements Session.
func (s StaticSession) ID() string {
	if s.SiteURL == nil {
		return "moodle"
	}
	return s.SiteURL.Host
}

// Site implements Session.
func (s StaticSession) Site() *url.URL { return s.SiteURL }

// Token implements Session.
func (s StaticSession) Token(context.Context) (string, error) { return s.TokenValue, nil }

func (s StaticSession) String() string { return "tools.StaticSession{" + s.ID() + "}" }

// GoString keeps the token out of %#v.
func (s StaticSession) GoString() string { return s.String() }

// LogValue keeps the token out of structured logs.
func (s StaticSession) LogValue() slog.Value { return slog.StringValue(s.String()) }
