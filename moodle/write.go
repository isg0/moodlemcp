// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"context"
	"encoding/json"
	"net/url"
)

// Write requests (ADR 0001 of moodlemcp; designed in the host app's ADR 0029).
// Each builds the call of one function of the write allowlist; the write
// tools send them only after a confirmation, through WS.Write.

// CompletionReq marks an activity done (or not done) for the user.
func CompletionReq(cmid int64, done bool) Req {
	v := "0"
	if done {
		v = "1"
	}
	return Req{Function: FnCompletionManually, Params: url.Values{"cmid": {itoa(cmid)}, "completed": {v}}}
}

// SaveSubmissionReq saves the online text of the user's submission.
func SaveSubmissionReq(assignID int64, text string) Req {
	return Req{Function: FnSaveSubmission, Params: url.Values{
		"assignmentid":                          {itoa(assignID)},
		"plugindata[onlinetext_editor][text]":   {text},
		"plugindata[onlinetext_editor][format]": {"1"}, // HTML
		"plugindata[onlinetext_editor][itemid]": {"0"},
	}}
}

// SubmitReq hands the user's submission in for grading, accepting the
// submission statement.
func SubmitReq(assignID int64) Req {
	return Req{Function: FnSubmitForGrading, Params: url.Values{
		"assignmentid": {itoa(assignID)}, "acceptsubmissionstatement": {"1"},
	}}
}

// AddPostReq replies to a forum post.
func AddPostReq(parentPostID int64, subject, message string) Req {
	return Req{Function: FnAddPost, Params: url.Values{
		"postid": {itoa(parentPostID)}, "subject": {subject}, "message": {message}, "messageformat": {"1"},
	}}
}

// AddDiscussionReq starts a discussion in a forum. Moodle's
// mod_forum_add_discussion takes no messageformat (the message is HTML)
// and refuses a call that sends one.
func AddDiscussionReq(forumID int64, subject, message string) Req {
	return Req{Function: FnAddDiscussion, Params: url.Values{
		"forumid": {itoa(forumID)}, "subject": {subject}, "message": {message},
	}}
}

// Write sends one write request: only a function of the write allowlist
// that the site offers to the token (and a view of Only names), never
// batched, never retried. It returns Moodle's answer as raw JSON (the
// caller keeps ids and status).
func (s *WS) Write(ctx context.Context, r Req) (json.RawMessage, error) {
	if err := CheckWrite(r.Function); err != nil {
		return nil, err
	}
	if s.only != nil && !s.only[r.Function] {
		return nil, ErrNotForTool
	}
	if err := s.Need(r.Function); err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if err := s.call(ctx, r.Function, r.Params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
