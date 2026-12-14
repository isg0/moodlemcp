// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// kit is what the built-in handlers share: the Moodle client and the
// clock. It holds no user state.
type kit struct {
	client *moodle.Client
	now    func() time.Time
	reg    *Registry
}

// call is one handler run: the opened Moodle session and the policy.
type call struct {
	ctx context.Context
	ws  *moodle.WS
	p   Policy
	s   Session
	// partial: the tool answers what it read when time runs out (see
	// run); late is then the timeout that cut a run short.
	partial bool
	late    error
}

// partialTools answer what they read before the tool budget ran out:
// every failed read is in their errors list, so a cut-short answer says
// what it misses. The registry marks such an answer incomplete.
var partialTools = map[string]bool{ToolDue: true, ToolOverview: true, ToolGradeSum: true, ToolAdmission: true, ToolWhatsNew: true}

// open checks the token with the site info and starts one call's
// session, limited to fns (the tool's Functions): a request for any other
// function is refused before it is sent (moodle.WS.Only). No fns means
// no Moodle function beyond the site info.
func (k *kit) open(ctx context.Context, s Session, p Policy, fns ...string) (*call, error) {
	c, err := k.openUnrestricted(ctx, s, p)
	if err != nil {
		return nil, err
	}
	c.ws = c.ws.Only(fns...)
	return c, nil
}

// openUnrestricted starts a session that may run any function: only the
// generic call uses it, bounded by the read-only allowlist and the read
// path's write gate instead.
func (k *kit) openUnrestricted(ctx context.Context, s Session, p Policy) (*call, error) {
	tok, err := s.Token(ctx)
	if err != nil {
		return nil, errNoToken
	}
	ws, err := k.client.Open(ctx, s.Site(), tok)
	if err != nil {
		return nil, err
	}
	return &call{ctx: ctx, ws: ws, p: p, s: s}, nil
}

// result wraps a value with the request count.
func (c *call) result(v any) *Result { return &Result{Value: v, Requests: c.ws.Requests} }

// one runs one request the site must offer and decodes it with dec.
func (c *call) one(r moodle.Req) (moodle.Res, error) {
	if err := c.ws.Need(r.Function); err != nil {
		return moodle.Res{}, err
	}
	res, err := c.ws.Run(c.ctx, []moodle.Req{r})
	if err != nil {
		return moodle.Res{}, err
	}
	return res[0], res[0].Err
}

// run runs requests (batched when the site allows) and returns the answers.
// For a tool of partialTools, a timeout is not an error of the run: the
// answers not read carry it, c.late keeps it, and the tool goes on with
// what it has (later runs end at once, their answers carrying it too).
func (c *call) run(reqs []moodle.Req) ([]moodle.Res, error) {
	if len(reqs) == 0 {
		return nil, nil
	}
	res, err := c.ws.Run(c.ctx, reqs)
	if err != nil && c.partial && isTimeout(err) && len(res) == len(reqs) {
		c.late = err
		return res, nil
	}
	return res, err
}

// allowed checks a course against the policy.
func (c *call) allowed(courseID int64) error {
	if courseID <= 0 {
		return errNotInScope
	}
	ok, err := c.allowedCourses([]int64{courseID})
	if err != nil {
		return err
	}
	if len(ok) == 0 {
		return errNotInScope
	}
	return nil
}

// allowedCourses returns the ids the policy allows, in their order: one
// CourseFilter call when the policy has one (CourseFilterPolicy), else
// CourseAllowed per id. A failing filter is errCourseCheck.
func (c *call) allowedCourses(ids []int64) ([]int64, error) {
	if f, ok := c.p.(CourseFilterPolicy); ok {
		got, err := f.CourseFilter(c.ctx, slices.Clone(ids))
		if err != nil {
			return nil, errCourseCheck
		}
		return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return !slices.Contains(got, id) }), nil
	}
	var out []int64
	for _, id := range ids {
		if c.p.CourseAllowed(c.ctx, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// allowedSet is the set of the ids the policy allows among ids (zero and
// repeated ids are asked once or not at all): one allowedCourses call, for
// re-checking the courses of the items Moodle answered with.
func (c *call) allowedSet(ids []int64) (map[int64]bool, error) {
	seen := map[int64]bool{}
	var ask []int64
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			ask = append(ask, id)
		}
	}
	ok, err := c.allowedCourses(ask)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(ok))
	for _, id := range ok {
		out[id] = true
	}
	return out, nil
}

// courses returns the given course (checked) or, for 0, every course of
// the user the policy allows, with their names.
func (c *call) courses(courseID int64) ([]moodle.Course, error) {
	if courseID < 0 {
		return nil, inputError("courseId must be a positive number")
	}
	if courseID > 0 {
		if err := c.allowed(courseID); err != nil {
			return nil, err
		}
	}
	res, err := c.one(moodle.UsersCoursesReq(c.ws.Info.UserID))
	if err != nil {
		return nil, err
	}
	var all []moodle.Course
	if err := moodle.Decode(res, &all); err != nil {
		return nil, err
	}
	var ids []int64
	for _, co := range all {
		if courseID == 0 || co.ID == courseID {
			ids = append(ids, co.ID)
		}
	}
	ok, err := c.allowedCourses(ids)
	if err != nil {
		return nil, err
	}
	var out []moodle.Course
	for _, co := range all {
		if slices.Contains(ok, co.ID) {
			out = append(out, co)
		}
	}
	if courseID > 0 && len(out) == 0 {
		return nil, inputError("the user is not enrolled in this Moodle course")
	}
	return out, nil
}

func courseIDs(cs []moodle.Course) []int64 {
	ids := make([]int64, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	return ids
}

// decodeArgs reads tool arguments strictly; absent arguments are {}.
func decodeArgs(raw json.RawMessage, v any) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return inputError("invalid arguments: " + argProblem(err))
	}
	if _, err := dec.Token(); err != io.EOF {
		return inputError("invalid arguments: trailing data after the JSON object")
	}
	return nil
}

// argProblem names what is wrong without quoting the input: the field
// of a type error (a name of the tool's own argument struct), else a
// fixed text.
func argProblem(err error) string {
	if te, ok := errors.AsType[*json.UnmarshalTypeError](err); ok && te.Field != "" {
		return te.Field + " has the wrong type"
	}
	return "unknown or malformed argument"
}

// wantsFull tells whether a detail argument asks for the full answer.
// The input schema's enum (concise, full) has checked the value before a
// handler runs, so it needs no error.
func wantsFull(detail string) bool { return detail == detailFull }

// unixAt is a Unix time as a UTC time, nil for none.
func unixAt(sec int64) *time.Time {
	if sec <= 0 {
		return nil
	}
	t := time.Unix(sec, 0).UTC()
	return &t
}

// text turns Moodle HTML into capped plain text.
func text(html string, n int) string { return moodle.Clip(moodle.HTMLText(html), n) }

// Schema helpers.

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func intProp(desc string, minimum, maximum int) map[string]any {
	p := map[string]any{"type": "integer", "description": desc, "minimum": minimum}
	if maximum > 0 {
		p["maximum"] = maximum
	}
	return p
}

func strProp(desc string, minLen, maxLen int) map[string]any {
	return map[string]any{"type": "string", "description": desc, "minLength": minLen, "maxLength": maxLen}
}

func boolProp(desc string) map[string]any {
	return map[string]any{"type": "boolean", "description": desc}
}

var courseIDProp = intProp("Moodle course id (id of moodle_my_courses)", 1, 0)

var optionalCourseProp = intProp("Moodle course id; leave out for every course", 1, 0)

// readAnn are the annotations of a read tool: nothing changes, the world
// (a Moodle site) is open.
var readAnn = Annotations{ReadOnly: true, Idempotent: true, OpenWorld: true}

// writeAnn are the annotations of a write tool.
var writeAnn = Annotations{Destructive: true, OpenWorld: true}
