// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"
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

// writePlan is a planned write: its preview and the request to send.
type writePlan struct {
	preview *Preview
	// function is the write function of the request.
	function string
	// prepare makes the request once the user confirmed the preview; what
	// it does first (uploads into a draft area) changes nothing others see.
	prepare func() (moodle.Req, error)
	// after, when set, completes the answer of a sent write.
	after func(answer map[string]any)
}

// writeTool builds a write tool: plan checks and returns the preview and
// the request to send.
func writeTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string,
	plan func(c *call, in In) (*Preview, moodle.Req, error),
) *Tool {
	return plannedWriteTool(k, name, title, desc, schema, fns, func(c *call, in In) (*writePlan, error) {
		pv, req, err := plan(c, in)
		if err != nil {
			return nil, err
		}
		return &writePlan{preview: pv, function: req.Function, prepare: func() (moodle.Req, error) { return req, nil }}, nil
	})
}

// plannedWriteTool is writeTool for a write that has steps before or
// after its request.
func plannedWriteTool[In any](k *kit, name, title, desc string, schema map[string]any, fns []string,
	plan func(c *call, in In) (*writePlan, error),
) *Tool {
	t := &Tool{
		Name: name, Title: title, Description: desc + " " + writeNote, Group: GroupWrite,
		InputSchema: schema, Annotations: writeAnn, Functions: append(slices.Clone(fns), moodle.FnUsersCourses),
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
		w, err := plan(c, in)
		if err != nil {
			return &Result{Requests: c.ws.Requests}, err
		}
		if err := c.ws.Need(w.function); err != nil {
			return &Result{Requests: c.ws.Requests}, err
		}
		var zone *time.Location
		if c.zone.done {
			zone = c.zone.loc
		}
		if !r.Confirmed {
			return &Result{Preview: w.preview, Requests: c.ws.Requests, Zone: zone}, nil
		}
		// A confirmed call hands back its preview too, so the
		// event names the write's course whatever the outcome.
		if !r.Matches(w.preview) {
			return &Result{Preview: w.preview, Requests: c.ws.Requests}, errPreviewChanged
		}
		req, err := w.prepare()
		if err != nil {
			return &Result{Preview: w.preview, Requests: c.ws.Requests}, err
		}
		raw, err := c.ws.Write(ctx, req)
		if err != nil {
			return &Result{Preview: w.preview, Requests: c.ws.Requests}, afterSend(err)
		}
		answer := writeAnswer(req.Function, w.preview.Summary, raw)
		if w.after != nil {
			w.after(answer)
		}
		res := c.result(answer)
		res.Preview = w.preview
		if accepted, _ := answer["accepted"].(bool); !accepted {
			res.Accepted = &accepted
		}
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
// their messages may quote input and are dropped). Of Moodle's answer
// only the ids (postid, discussionid) and status are kept: the rest
// (a new post's whole export) repeats what was sent.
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
		kept := map[string]json.RawMessage{}
		for k, v := range obj {
			var n json.Number
			isID := strings.HasSuffix(k, "id") && json.Unmarshal(v, &n) == nil
			if k == "status" || isID {
				kept[k] = v
			}
		}
		if len(kept) > 0 {
			out["answer"] = kept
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

// courseLabel names a course in a preview: its short name and id
// ("ALGO (id 12)"), or the id alone when the user's courses cannot be
// read. One request more; the course is checked before.
func (c *call) courseLabel(id int64) string {
	if c.ws.Has(moodle.FnUsersCourses) {
		if cs, err := c.courses(id); err == nil {
			for _, co := range cs {
				if co.ID == id && strings.TrimSpace(co.ShortName) != "" {
					return moodle.Clip(strings.TrimSpace(co.ShortName), 100) + " (id " + itoa(id) + ")"
				}
			}
		}
	}
	return itoa(id)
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
				Summary: "Mark the activity \"" + cm.Name + "\" (" + cm.ModName + ") in course " + c.courseLabel(cm.Course) + " as " + verb + ".",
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
			"For files use moodle_save_submission_files where it is offered. Remember the course's rules on authorship before submitting AI-written work.",
		obj(map[string]any{
			"assignmentId": intProp("assignment id (id of moodle_assignments)", 1, 0),
			"text":         strProp("the submission's online text, plain text", 1, maxSubmissionChars),
		}, "assignmentId", "text"),
		[]string{moodle.FnModuleByInstance, moodle.FnSubmissionStatus, moodle.FnAssignments, moodle.FnSaveSubmission},
		func(c *call, in saveIn) (*Preview, moodle.Req, error) {
			body := strings.TrimSpace(in.Text)
			if in.AssignmentID < 1 || body == "" || utf8.RuneCountInString(body) > maxSubmissionChars || !utf8.ValidString(body) {
				return nil, moodle.Req{}, inputError("assignmentId must be positive and text 1 to 60000 characters")
			}
			cm, err := c.cmOf(moodle.ModuleByInstanceReq("assign", in.AssignmentID))
			if err != nil {
				return nil, moodle.Req{}, err
			}
			as, err := c.assignState(in.AssignmentID, cm.Course)
			if err != nil {
				return nil, moodle.Req{}, err
			}
			st := as.status
			details := map[string]any{"assignmentId": in.AssignmentID, "assignment": cm.Name, "courseId": cm.Course,
				"text": body, "characters": utf8.RuneCountInString(body)}
			warn := "Replaces the online text of your current submission."
			if as.drafts != nil && !*as.drafts {
				// mod_assign save_submission: without drafts the
				// saved submission is submitted at once.
				warn = "This assignment has no separate hand-in step: saving hands the text in for grading. " + warn
			}
			if st != nil {
				details["currentStatus"] = statusOf(st, c.location())
				if submissionClosed(st) {
					return nil, moodle.Req{}, errSubmissionClosed
				}
			}
			return &Preview{
				Summary: "Save the online text of your submission to \"" + cm.Name + "\" in course " + c.courseLabel(cm.Course) + ".",
				Details: details, Warning: warn,
			}, moodle.SaveSubmissionReq(in.AssignmentID, plainToHTML(body)), nil
		})
}

var errSubmissionClosed = inputError("this submission is locked or already handed in; Moodle does not allow editing it")

// submissionClosed: Moodle takes no more changes to the submission.
func submissionClosed(st *moodle.SubmissionStatus) bool {
	la := st.LastAttempt
	return la != nil && (bool(la.Locked) || st.Own() != nil && st.Own().Status == "submitted" && !bool(la.CanEdit))
}

// statementOf is the submission statement a hand-in accepts: its text
// (empty when the assignment needs none or Moodle gives none), or unread
// when the assignments read failed.
type statementOf struct {
	text   string
	unread bool
}

// assignView is what a write preview knows of an assignment: the user's
// submission status (nil when the site does not offer it), the
// submission statement and whether the hand-in is a separate step (nil
// when unread). settings is the assignment itself (nil when unread).
type assignView struct {
	settings  *moodle.Assignment
	status    *moodle.SubmissionStatus
	statement statementOf
	drafts    *bool
}

// assignState reads the user's submission status and the assignment's
// settings in one batch. The status is needed (its error ends the
// preview); the statement (mod_assign_get_assignments sends it with
// requiresubmissionstatement) and submissiondrafts are shown when
// Moodle gives them.
func (c *call) assignState(assignID, courseID int64) (assignView, error) {
	var reqs []moodle.Req
	if c.ws.Has(moodle.FnSubmissionStatus) {
		reqs = append(reqs, moodle.SubmissionStatusReq(assignID))
	}
	withSettings := c.ws.Has(moodle.FnAssignments)
	if withSettings {
		reqs = append(reqs, moodle.AssignmentsReq([]int64{courseID}))
	}
	res, err := c.batch(reqs)
	if err != nil {
		return assignView{}, err
	}
	var out assignView
	if c.ws.Has(moodle.FnSubmissionStatus) {
		out.status = &moodle.SubmissionStatus{}
		if err := moodle.Decode(res[0], out.status); err != nil {
			return assignView{}, err
		}
		res = res[1:]
	}
	if withSettings {
		byCourse, err := moodle.AssignmentsByCourse(res[0])
		out.statement.unread = err != nil
		for _, a := range byCourse[courseID] {
			if a.ID != assignID {
				continue
			}
			out.settings = &a
			drafts := bool(a.SubmissionDrafts)
			out.drafts = &drafts
			if bool(a.RequireStatement) {
				out.statement.text = text(a.Statement, 2000)
			}
		}
	}
	return out, nil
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
			as, err := c.assignState(in.AssignmentID, cm.Course)
			if err != nil {
				return nil, moodle.Req{}, err
			}
			st, statement := as.status, as.statement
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
				Summary: "Hand in your submission to \"" + cm.Name + "\" in course " + c.courseLabel(cm.Course) + " for grading, accepting the submission statement.",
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
		[]string{moodle.FnPosts, moodle.FnForums, moodle.FnDiscussions, moodle.FnAddPost, moodle.FnAddDiscussion},
		func(c *call, in forumPostIn) (*Preview, moodle.Req, error) {
			msg := strings.TrimSpace(in.Message)
			if msg == "" || utf8.RuneCountInString(msg) > maxPostMessage || !utf8.ValidString(msg) {
				return nil, moodle.Req{}, inputError("message must be 1 to 20000 characters")
			}
			switch {
			case in.DiscussionID > 0 && in.ForumID == 0:
				return c.planReply(in, msg, k.now())
			case in.ForumID > 0 && in.DiscussionID == 0 && in.ReplyToPostID == 0:
				return c.planDiscussion(in, msg, k.now())
			}
			return nil, moodle.Req{}, inputError("give discussionId (to reply) or forumId with courseId (to start a discussion), not both")
		})
}

// postWarning is the warning of every forum post preview.
const postWarning = "Public to everyone in the forum and permanent; subscribers get it by e-mail."

// duplicateWarning leads a post preview's warning when the user posted
// the same text there recently: a send whose outcome was unknown may
// have gone through.
const duplicateWarning = "You posted this same text here in the last 24 hours; an earlier send may have gone through, so check the forum before sending it again. "

// duplicateWindow is how far back a post counts as a recent duplicate.
const duplicateWindow = 24 * 60 * 60

// sameText: two forum messages read the same (HTML and spacing aside).
func sameText(moodleHTML, plain string) bool {
	return strings.Join(strings.Fields(moodle.HTMLText(moodleHTML)), " ") ==
		strings.Join(strings.Fields(moodle.HTMLText(plainToHTML(plain))), " ")
}

// recentDuplicate: one of the user's own posts, created within
// duplicateWindow before now, has the text msg.
func (c *call) recentDuplicate(userID, created int64, message, msg string, now time.Time) bool {
	return userID != 0 && userID == c.ws.Info.UserID && created >= now.Unix()-duplicateWindow && sameText(message, msg)
}

func (c *call) planReply(in forumPostIn, msg string, now time.Time) (*Preview, moodle.Req, error) {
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
	warn := postWarning
	for _, p := range dp.Posts {
		if p.Author.ID != nil && c.recentDuplicate(*p.Author.ID, p.TimeCreated, p.Message, msg, now) {
			warn = duplicateWarning + postWarning
			break
		}
	}
	return &Preview{
		Summary: "Reply to \"" + parent.Subject + "\" by " + parent.Author.FullName + " in course " + c.courseLabel(dp.CourseID) + " under your name.",
		Details: map[string]any{"courseId": dp.CourseID, "forumId": dp.ForumID, "discussionId": in.DiscussionID,
			"replyToPostId": parent.ID, "subject": subject, "message": msg},
		Warning: warn,
	}, moodle.AddPostReq(parent.ID, subject, plainToHTML(msg)), nil
}

func (c *call) planDiscussion(in forumPostIn, msg string, now time.Time) (*Preview, moodle.Req, error) {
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
				return nil, moodle.Req{}, inputError("moodlemcp does not post to the announcements forum; post it in Moodle")
			}
			warn := postWarning
			if c.discussionDuplicate(f.ID, msg, now) {
				warn = duplicateWarning + postWarning
			}
			return &Preview{
				Summary: "Start the discussion \"" + subject + "\" in forum \"" + f.Name + "\" of course " + c.courseLabel(in.CourseID) + " under your name.",
				Details: map[string]any{"courseId": in.CourseID, "forumId": f.ID, "forum": f.Name, "subject": subject, "message": msg},
				Warning: warn,
			}, moodle.AddDiscussionReq(f.ID, subject, plainToHTML(msg)), nil
		}
	}
	return nil, moodle.Req{}, inputError("this forum is not in that course")
}

// discussionDuplicate: the forum's latest discussions hold one the user
// started recently with the text msg. Best effort: without the function
// or on a failed read there is no warning.
func (c *call) discussionDuplicate(forumID int64, msg string, now time.Time) bool {
	if !c.ws.Has(moodle.FnDiscussions) {
		return false
	}
	res, err := c.one(moodle.DiscussionsReq(forumID, 0, 20))
	if err != nil {
		return false
	}
	ds, err := moodle.Discussions(res)
	if err != nil {
		return false
	}
	for _, d := range ds {
		if c.recentDuplicate(d.UserID, d.Created, d.Message, msg, now) {
			return true
		}
	}
	return false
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
