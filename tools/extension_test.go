// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/tools"
)

// wrapPolicy is a host's policy wrapper: only Unwrap reaches the inner
// policy's extensions.
type wrapPolicy struct{ tools.Policy }

func (w wrapPolicy) Unwrap() tools.Policy { return w.Policy }

// wrapSession is a host's session wrapper.
type wrapSession struct{ tools.Session }

func (w wrapSession) Unwrap() tools.Session { return w.Session }

// Extensions are found through any number of wrappers: a course filter
// two policy wrappers deep, a zone two session wrappers deep.
func TestExtensionsFoundThroughWrappers(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	h := &filterHost{hostPolicy: hostPolicy{courses: []int64{testmoodle.CourseAlgo}}}
	if _, err := e.reg.Call(t.Context(), e.sess, wrapPolicy{wrapPolicy{h}}, tools.ToolMyCourses, nil, tools.Confirm{}); err != nil {
		t.Fatal(err)
	}
	if h.filters.Load() != 1 || h.single.Load() != 0 {
		t.Errorf("wrapped filter: %d filter calls, %d CourseAllowed calls", h.filters.Load(), h.single.Load())
	}

	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	s := wrapSession{wrapSession{&zoneSession{StaticSession: e.sess, zone: "America/New_York"}}}
	if v := okAs(t, e, s, tools.ToolDue); v["timezone"] != "America/New_York" {
		t.Errorf("wrapped zone session: %v", v["timezone"])
	}
}

// A Session never widens access: a course filter on the session is not
// asked.
func TestSessionCannotBeACourseFilter(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	type filterSession struct {
		*tools.StaticSession
		*filterHost
	}
	fh := &filterHost{hostPolicy: hostPolicy{courses: []int64{testmoodle.CourseAlgo, testmoodle.CourseDB}}}
	s := filterSession{e.sess, fh}
	pol := hostPolicy{courses: []int64{testmoodle.CourseAlgo}}
	a, err := e.reg.Call(t.Context(), s, pol, tools.ToolCourseContents, []byte(`{"courseId":13}`), tools.Confirm{})
	if err != nil || a.Err == "" || fh.filters.Load() != 0 {
		t.Errorf("the session's filter was used: %v %+v, %d calls", err, a, fh.filters.Load())
	}
}

// ctxZoneSession looks the zone up with a context and may fail.
type ctxZoneSession struct {
	*tools.StaticSession
	zone string
	err  error
}

func (s *ctxZoneSession) TimeZoneContext(context.Context) (string, error) { return s.zone, s.err }

// The context form of the zone extension is used; its error leaves the
// zone to Moodle's profile.
func TestZoneContextSession(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		want string
	}{{nil, "Europe/Berlin"}, {errors.New("db down"), "Asia/Tokyo"}} {
		e := newEnv(t)
		withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
		if v := okAs(t, e, &ctxZoneSession{StaticSession: e.sess, zone: "Europe/Berlin", err: c.err}, tools.ToolDue); v["timezone"] != c.want {
			t.Errorf("error %v: zone %v, want %s", c.err, v["timezone"], c.want)
		}
	}
}

// toolFilter allows the tools named in allow; fail makes it fail.
type toolFilter struct {
	hostPolicy
	allow []string
	fail  bool
}

func (f *toolFilter) AllowTool(_ context.Context, t tools.ToolView) (bool, error) {
	if f.fail {
		return false, errors.New("db down at 10.0.0.5")
	}
	return slices.Contains(f.allow, t.Name), nil
}

func TestToolFilterPolicy(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	f := &toolFilter{hostPolicy: hostPolicy{courses: []int64{testmoodle.CourseAlgo}}, allow: []string{tools.ToolMyCourses}}
	listed := e.reg.AllowedContext(t.Context(), wrapPolicy{f})
	if len(listed) != 1 || listed[0].Name != tools.ToolMyCourses {
		t.Errorf("listed %d tools", len(listed))
	}
	if _, err := e.reg.Call(t.Context(), e.sess, f, tools.ToolDue, nil, tools.Confirm{}); !errors.Is(err, tools.ErrUnknownTool) {
		t.Errorf("a filtered tool ran: %v", err)
	}
	if a, err := e.reg.Call(t.Context(), e.sess, f, tools.ToolMyCourses, nil, tools.Confirm{}); err != nil || a.Err != "" {
		t.Errorf("an allowed tool failed: %v %+v", err, a)
	}
	f.fail = true
	if l := e.reg.AllowedContext(t.Context(), f); len(l) != 0 {
		t.Errorf("a failing filter listed %d tools", len(l))
	}
	a, err := e.reg.Call(t.Context(), e.sess, f, tools.ToolMyCourses, nil, tools.Confirm{})
	if err != nil || a.Err != "the tool access check failed; try again later" {
		t.Errorf("failing filter: %v %+v", err, a)
	}
}

// A host tool opens its call through OpenCall: the session runs only the
// tool's Functions, courses go through the policy, times are in the
// user's zone.
func TestHostToolOpensItsCall(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	withZone(e, testmoodle.Zone{User: "Asia/Tokyo", Site: "UTC", Force: "99"})
	err := e.reg.Add(&tools.Tool{Name: "host_courses", Group: tools.GroupRead, InputSchema: map[string]any{"type": "object"},
		Annotations: tools.Annotations{ReadOnly: true}, Functions: append([]string{moodle.FnUsersCourses}, moodle.ZoneFunctions()...),
		Handler: func(ctx context.Context, s tools.Session, p tools.Policy, r tools.Request) (*tools.Result, error) {
			c, err := tools.OpenCall(ctx, s, p, r)
			if err != nil {
				return nil, err
			}
			cs, err := c.Courses(0)
			if err != nil {
				return nil, err
			}
			ids := []int64{}
			for _, co := range cs {
				ids = append(ids, co.ID)
			}
			res, err := c.Run([]moodle.Req{{Function: moodle.FnForums}})
			outside := err != nil || res[0].Err != nil
			zone, _ := c.Zone()
			return c.Result(map[string]any{"courses": ids, "outsideRefused": outside, "zone": zone,
				"site": c.WS().Info.SiteName != ""})
		}})
	if err != nil {
		t.Fatal(err)
	}
	pol := &recPolicy{StaticPolicy: tools.StaticPolicy{Courses: []int64{testmoodle.CourseAlgo}}}
	a, err := e.reg.Call(t.Context(), e.sess, pol, "host_courses", nil, tools.Confirm{})
	if err != nil || a.Err != "" {
		t.Fatalf("%v %+v", err, a)
	}
	var v map[string]any
	_ = json.Unmarshal(a.Value, &v)
	if ids := list(v["courses"]); len(ids) != 1 || ids[0] != float64(testmoodle.CourseAlgo) {
		t.Errorf("courses %v, want only the policy's", v["courses"])
	}
	if v["outsideRefused"] != true || v["zone"] != "Asia/Tokyo" || v["site"] != true {
		t.Errorf("answer %v", v)
	}
	if n := e.f.Count(moodle.FnForums); n != 0 {
		t.Errorf("a function outside the tool's list reached Moodle %d times", n)
	}
	// A Request the registry did not make opens nothing.
	if _, err := tools.OpenCall(t.Context(), e.sess, pol, tools.Request{}); err == nil || !strings.Contains(err.Error(), "internal") {
		t.Errorf("OpenCall without the registry's request: %v", err)
	}
}
