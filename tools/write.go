// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// Write tools (ADR 0001). Each one checks everything it can (scope, the
// site offers the function, the activity allows it) and describes the
// write as a Preview; only a confirmed call (Request.Confirmed) sends it,
// once, through moodle.WS.Write and the write allowlist.

// writeNote ends every write tool's description: the server instructions
// explain the confirmation flow.
const writeNote = "Needs the user's confirmation; shows a preview first."

// writeTool builds a write tool: plan checks and returns the preview and
// the request to send.
func writeTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string,
	plan func(c *call, in In) (*Preview, moodle.Req, error),
) *Tool {
	t := &Tool{
		Name: name, Title: title, Description: desc + " " + writeNote, Group: GroupWrite,
		InputSchema: schema, Annotations: writeAnn, Functions: fns,
	}
	t.Handler = func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
		var in In
		if err := decodeArgs(r.Args, &in); err != nil {
			return nil, err
		}
		c, err := k.open(ctx, s, p, t.Functions...)
		if err != nil {
			return nil, err
		}
		c.wantZone = t.zoned
		if t.zoned {
			c.hostZone()
		}
		pv, req, err := plan(c, in)
		if err != nil {
			return &Result{Requests: c.ws.Requests}, err
		}
		if err := c.ws.Need(req.Function); err != nil {
			return &Result{Requests: c.ws.Requests}, err
		}
		if !r.Confirmed {
			return &Result{Preview: pv, Requests: c.ws.Requests}, nil
		}
		// A confirmed call hands back its preview too, so the
		// event names the write's course whatever the outcome.
		if !r.Matches(pv) {
			return &Result{Preview: pv, Requests: c.ws.Requests}, errPreviewChanged
		}
		raw, err := c.ws.Write(ctx, req)
		if err != nil {
			return &Result{Preview: pv, Requests: c.ws.Requests}, afterSend(err)
		}
		res := c.result(writeAnswer(req.Function, pv.Summary, raw))
		res.Preview = pv
		return res, nil
	}
	return t
}

// errMaybeWritten answers a write whose request left but whose answer did
// not come back readable: Moodle may have applied it.
var errMaybeWritten = errors.New("the write may have been applied; check Moodle before trying again")

// afterSend maps an error of a sent write. Moodle's own refusal (an
// exception answer with its error code), a refused token and a check that
// stopped the write before it left keep their text; a timeout, a
// cancellation, a cut or unreadable answer, an HTTP error or web page of
// a proxy in front of Moodle (codes in sentCodes) may hide an applied
// write.
func afterSend(err error) error {
	var me *moodle.Error
	switch {
	case errors.Is(err, moodle.ErrAuth), errors.Is(err, moodle.ErrNotWritable),
		errors.Is(err, netguard.ErrBlocked):
		return err
	case errors.As(err, &me) && me.Code != "" && !sentCodes[me.Code]:
		return err
	}
	return errMaybeWritten
}

// sentCodes are the codes moodle gives answers that did not come from
// Moodle's web service: the request may have reached Moodle behind them.
var sentCodes = map[string]bool{
	"unavailable": true, "refused": true, "notmoodle": true, moodle.CodeMismatch: true,
}

// writeAnswer is the answer of a sent write. accepted is false when Moodle
// answered with status false or with warnings (their codes are listed;
// their messages may quote input and are dropped).
func writeAnswer(function, summary string, raw json.RawMessage) map[string]any {
	w := warnings(raw)
	var obj map[string]json.RawMessage
	isObj := json.Unmarshal(raw, &obj) == nil && obj != nil
	refused := isObj && string(bytes.TrimSpace(obj["status"])) == "false"
	out := map[string]any{"sent": true, "accepted": !refused && len(w) == 0, "function": function, "summary": summary}
	if len(w) > 0 {
		out["moodleWarnings"] = w
	}
	if isObj {
		delete(obj, "warnings")
		if len(obj) > 0 {
			out["answer"] = obj
		}
	}
	return out
}

// warnings reads the warning codes of a write answer.
func warnings(raw json.RawMessage) []string {
	var list []struct {
		WarningCode string `json:"warningcode"`
	}
	var obj struct {
		Warnings []struct {
			WarningCode string `json:"warningcode"`
		} `json:"warnings"`
	}
	if json.Unmarshal(raw, &list) != nil {
		if json.Unmarshal(raw, &obj) != nil {
			return nil
		}
		list = obj.Warnings
	}
	var out []string
	for _, w := range list {
		out = append(out, moodleCode(w.WarningCode))
	}
	return out
}

func moodleCode(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	return moodle.Clip(b.String(), 60)
}

// cmOf reads one activity and checks its course.
func (c *call) cmOf(r moodle.Req) (moodle.CourseModule, error) {
	res, err := c.one(r)
	if err != nil {
		return moodle.CourseModule{}, err
	}
	cm, err := moodle.DecodeCourseModule(res)
	if err != nil {
		return cm, err
	}
	if err := c.allowed(cm.Course); err != nil {
		return cm, err
	}
	return cm, nil
}

// moodle_mark_activity_done

type markDoneIn struct {
	CMID int64 `json:"cmid"`
	Done *bool `json:"done,omitempty"`
}

func (k *kit) markDoneTool() *Tool {
	return writeTool(k, ToolMarkDone, "Mark an activity done",
		"Marks an activity with manual completion as done (or, with done=false, not done) for the user.",
		obj(map[string]any{"cmid": intProp("course module id of the activity (cmid of moodle_course_contents)", 1, 0),
			"done": boolProp("true marks done (default), false marks not done")}, "cmid"),
		[]string{moodle.FnCourseModule, moodle.FnCompletionManually},
		func(c *call, in markDoneIn) (*Preview, moodle.Req, error) {
			if in.CMID < 1 {
				return nil, moodle.Req{}, inputError("cmid must be a positive number")
			}
			done := in.Done == nil || *in.Done
			cm, err := c.cmOf(moodle.CourseModuleReq(in.CMID))
			if err != nil {
				return nil, moodle.Req{}, err
			}
			if cm.Completion != 1 {
				return nil, moodle.Req{}, inputError("this activity has no manual completion; Moodle marks it itself")
			}
			verb := "done"
			if !done {
				verb = "not done"
			}
			return &Preview{
				Summary: "Mark the activity \"" + cm.Name + "\" (" + cm.ModName + ") in course " + itoa(cm.Course) + " as " + verb + ".",
				Details: map[string]any{"cmid": cm.ID, "activity": cm.Name, "type": cm.ModName, "courseId": cm.Course, "done": done},
			}, moodle.CompletionReq(cm.ID, done), nil
		})
}

// moodle_save_submission

type saveIn struct {
	AssignmentID int64  `json:"assignmentId"`
	Text         string `json:"text"`
}

const maxSubmissionChars = 60_000

func (k *kit) saveSubmissionTool() *Tool {
	return writeTool(k, ToolSaveSubmission, "Save my assignment submission",
		"Saves text as the online text of the user's submission of an assignment (it replaces the current online text; "+
			"on sites with a separate hand-in step it stays a draft until moodle_submit_assignment). Plain text; line breaks are kept. "+
			"No files. Remember the course's rules on authorship before submitting AI-written work.",
		obj(map[string]any{
			"assignmentId": intProp("assignment id (id of moodle_assignments)", 1, 0),
			"text":         strProp("the submission's online text, plain text", 1, maxSubmissionChars),
		}, "assignmentId", "text"),
		[]string{moodle.FnModuleByInstance, moodle.FnSubmissionStatus, moodle.FnSaveSubmission},
		func(c *call, in saveIn) (*Preview, moodle.Req, error) {
			body := strings.TrimSpace(in.Text)
			if in.AssignmentID < 1 || body == "" || utf8.RuneCountInString(body) > maxSubmissionChars || !utf8.ValidString(body) {
				return nil, moodle.Req{}, inputError("assignmentId must be positive and text 1 to 60000 characters")
			}
			cm, err := c.cmOf(moodle.ModuleByInstanceReq("assign", in.AssignmentID))
			if err != nil {
				return nil, moodle.Req{}, err
			}
			st, err := c.submissionState(in.AssignmentID)
			if err != nil {
				return nil, moodle.Req{}, err
			}
			details := map[string]any{"assignmentId": in.AssignmentID, "assignment": cm.Name, "courseId": cm.Course,
				"text": body, "characters": utf8.RuneCountInString(body)}
			warn := "Replaces the online text of your current submission."
			if st != nil {
				details["currentStatus"] = statusOf(st, c.location())
				if la := st.LastAttempt; la != nil && (bool(la.Locked) || (st.Own() != nil && st.Own().Status == "submitted" && !bool(la.CanEdit))) {
					return nil, moodle.Req{}, inputError("this submission is locked or already handed in; Moodle does not allow editing it")
				}
			}
			return &Preview{
				Summary: "Save the online text of your submission to \"" + cm.Name + "\" in course " + itoa(cm.Course) + ".",
				Details: details, Warning: warn,
			}, moodle.SaveSubmissionReq(in.AssignmentID, plainToHTML(body)), nil
		})
}

// submissionState reads the user's submission status when the site offers
// it (nil without).
func (c *call) submissionState(assignID int64) (*moodle.SubmissionStatus, error) {
	if !c.ws.Has(moodle.FnSubmissionStatus) {
		return nil, nil
	}
	res, err := c.one(moodle.SubmissionStatusReq(assignID))
	if err != nil {
		return nil, err
	}
	var st moodle.SubmissionStatus
	if err := moodle.Decode(res, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// statementOf is the submission statement a hand-in accepts: its text
// (empty when the assignment needs none or Moodle gives none), or unread
// when the assignments read failed.
type statementOf struct {
	text   string
	unread bool
}

// submitState reads the user's submission status and the assignment's
// submission statement in one batch. The status is needed (its error
// ends the preview); the statement is shown when Moodle gives one
// (mod_assign_get_assignments sends it with requiresubmissionstatement).
func (c *call) submitState(assignID, courseID int64) (*moodle.SubmissionStatus, statementOf, error) {
	var reqs []moodle.Req
	if c.ws.Has(moodle.FnSubmissionStatus) {
		reqs = append(reqs, moodle.SubmissionStatusReq(assignID))
	}
	withStatement := c.ws.Has(moodle.FnAssignments)
	if withStatement {
		reqs = append(reqs, moodle.AssignmentsReq([]int64{courseID}))
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, statementOf{}, err
	}
	var st *moodle.SubmissionStatus
	if c.ws.Has(moodle.FnSubmissionStatus) {
		st = &moodle.SubmissionStatus{}
		if err := moodle.Decode(res[0], st); err != nil {
			return nil, statementOf{}, err
		}
		res = res[1:]
	}
	var stm statementOf
	if withStatement {
		byCourse, err := moodle.AssignmentsByCourse(res[0])
		stm.unread = err != nil
		for _, a := range byCourse[courseID] {
			if a.ID == assignID && bool(a.RequireStatement) {
				stm.text = text(a.Statement, 2000)
			}
		}
	}
	return st, stm, nil
}

// moodle_submit_assignment

type submitIn struct {
	AssignmentID int64 `json:"assignmentId"`
}

func (k *kit) submitTool() *Tool {
	return writeTool(k, ToolSubmit, "Hand in my assignment",
		"Hands the user's saved submission of an assignment in for grading, accepting the submission statement. "+
			"On most sites this is final: the submission can no longer be edited.",
		obj(map[string]any{"assignmentId": intProp("assignment id (id of moodle_assignments)", 1, 0)}, "assignmentId"),
		[]string{moodle.FnModuleByInstance, moodle.FnSubmissionStatus, moodle.FnAssignments, moodle.FnSubmitForGrading},
		func(c *call, in submitIn) (*Preview, moodle.Req, error) {
			if in.AssignmentID < 1 {
				return nil, moodle.Req{}, inputError("assignmentId must be a positive number")
			}
			cm, err := c.cmOf(moodle.ModuleByInstanceReq("assign", in.AssignmentID))
			if err != nil {
				return nil, moodle.Req{}, err
			}
			st, statement, err := c.submitState(in.AssignmentID, cm.Course)
			if err != nil {
				return nil, moodle.Req{}, err
			}
			details := map[string]any{"assignmentId": in.AssignmentID, "assignment": cm.Name, "courseId": cm.Course,
				"acceptSubmissionStatement": true}
			switch {
			case statement.unread:
				details["submissionStatementUnread"] = true
			case statement.text != "":
				details["submissionStatement"] = statement.text
			}
			if st != nil {
				sub := st.Own()
				if sub == nil || sub.Status == "new" {
					return nil, moodle.Req{}, inputError("there is nothing to hand in yet; save a submission first")
				}
				if sub.Status == "submitted" {
					return nil, moodle.Req{}, inputError("this submission is already handed in")
				}
				details["currentStatus"] = statusOf(st, c.location())
			}
			return &Preview{
				Summary: "Hand in your submission to \"" + cm.Name + "\" in course " + itoa(cm.Course) + " for grading, accepting the submission statement.",
				Details: details,
				Warning: "Final on most sites: after handing in you can no longer change the submission.",
			}, moodle.SubmitReq(in.AssignmentID), nil
		})
}

// moodle_forum_post

type forumPostIn struct {
	DiscussionID  int64  `json:"discussionId,omitempty"`
	ReplyToPostID int64  `json:"replyToPostId,omitempty"`
	ForumID       int64  `json:"forumId,omitempty"`
	CourseID      int64  `json:"courseId,omitempty"`
	Subject       string `json:"subject,omitempty"`
	Message       string `json:"message"`
}

const maxPostMessage = 20_000

func (k *kit) forumPostTool() *Tool {
	return writeTool(k, ToolForumPost, "Post to a forum",
		"Posts to a Moodle forum under the user's name: a reply in a discussion (discussionId, and replyToPostId "+
			"for a post other than the first) or a new discussion (forumId with its courseId and a subject). Plain text; "+
			"line breaks are kept. Public to everyone in the forum and permanent; subscribers are notified.",
		obj(map[string]any{
			"discussionId":  intProp("reply in this discussion", 1, 0),
			"replyToPostId": intProp("the post to reply to (default: the discussion's first post)", 1, 0),
			"forumId":       intProp("start a new discussion in this forum", 1, 0),
			"courseId":      intProp("the forum's course (with forumId)", 1, 0),
			"subject":       strProp("subject (required for a new discussion; default for a reply: Re: <subject>)", 1, 255),
			"message":       strProp("the message, plain text", 1, maxPostMessage),
		}, "message"),
		[]string{moodle.FnPosts, moodle.FnForums, moodle.FnAddPost, moodle.FnAddDiscussion},
		func(c *call, in forumPostIn) (*Preview, moodle.Req, error) {
			msg := strings.TrimSpace(in.Message)
			if msg == "" || utf8.RuneCountInString(msg) > maxPostMessage || !utf8.ValidString(msg) {
				return nil, moodle.Req{}, inputError("message must be 1 to 20000 characters")
			}
			switch {
			case in.DiscussionID > 0 && in.ForumID == 0:
				return c.planReply(in, msg)
			case in.ForumID > 0 && in.DiscussionID == 0 && in.ReplyToPostID == 0:
				return c.planDiscussion(in, msg)
			}
			return nil, moodle.Req{}, inputError("give discussionId (to reply) or forumId with courseId (to start a discussion), not both")
		})
}

func (c *call) planReply(in forumPostIn, msg string) (*Preview, moodle.Req, error) {
	res, err := c.one(moodle.PostsReq(in.DiscussionID))
	if err != nil {
		return nil, moodle.Req{}, err
	}
	dp, err := moodle.Posts(res)
	if err != nil {
		return nil, moodle.Req{}, err
	}
	if err := c.allowed(dp.CourseID); err != nil {
		return nil, moodle.Req{}, err
	}
	var parent *moodle.Post
	for i, p := range dp.Posts {
		if (in.ReplyToPostID == 0 && !p.HasParent && (p.ParentID == nil || *p.ParentID == 0)) || p.ID == in.ReplyToPostID {
			parent = &dp.Posts[i]
			break
		}
	}
	if parent == nil {
		return nil, moodle.Req{}, inputError("the post to reply to is not in this discussion")
	}
	subject := trimSubject(in.Subject)
	if subject == "" {
		subject = trimSubject("Re: " + strings.TrimPrefix(parent.Subject, "Re: "))
	}
	return &Preview{
		Summary: "Reply to \"" + parent.Subject + "\" by " + parent.Author.FullName + " in course " + itoa(dp.CourseID) + " under your name.",
		Details: map[string]any{"courseId": dp.CourseID, "forumId": dp.ForumID, "discussionId": in.DiscussionID,
			"replyToPostId": parent.ID, "subject": subject, "message": msg},
		Warning: "Public to everyone in the forum and permanent; subscribers get it by e-mail.",
	}, moodle.AddPostReq(parent.ID, subject, plainToHTML(msg)), nil
}

func (c *call) planDiscussion(in forumPostIn, msg string) (*Preview, moodle.Req, error) {
	subject := trimSubject(in.Subject)
	if in.CourseID < 1 || subject == "" {
		return nil, moodle.Req{}, inputError("a new discussion needs courseId and a subject")
	}
	if err := c.allowed(in.CourseID); err != nil {
		return nil, moodle.Req{}, err
	}
	res, err := c.one(moodle.ForumsReq([]int64{in.CourseID}))
	if err != nil {
		return nil, moodle.Req{}, err
	}
	forums, err := moodle.Forums(res)
	if err != nil {
		return nil, moodle.Req{}, err
	}
	for _, f := range forums {
		if f.ID == in.ForumID && f.Course == in.CourseID {
			if f.Type == "news" {
				return nil, moodle.Req{}, inputError("this is the course's announcements forum; students cannot post there")
			}
			return &Preview{
				Summary: "Start the discussion \"" + subject + "\" in forum \"" + f.Name + "\" of course " + itoa(in.CourseID) + " under your name.",
				Details: map[string]any{"courseId": in.CourseID, "forumId": f.ID, "forum": f.Name, "subject": subject, "message": msg},
				Warning: "Public to everyone in the forum and permanent; subscribers get it by e-mail.",
			}, moodle.AddDiscussionReq(f.ID, subject, plainToHTML(msg)), nil
		}
	}
	return nil, moodle.Req{}, inputError("this forum is not in that course")
}

// plainToHTML turns plain text into safe HTML: escaped, paragraphs and
// line breaks kept. No markup from the AI reaches Moodle.
func plainToHTML(s string) string {
	paras := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n\n")
	var b strings.Builder
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(strings.ReplaceAll(html.EscapeString(p), "\n", "<br>"))
		b.WriteString("</p>")
	}
	return b.String()
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
