// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

package tools

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_forum_discussions

type discussionsIn struct {
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	ForumID  int64  `json:"forumId,omitempty"`
	Page     int    `json:"page,omitempty"`
	PerPage  int    `json:"perPage,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type forumItem struct {
	ID          int64  `json:"id"`
	CMID        int64  `json:"cmid"`
	CourseID    int64  `json:"courseId"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Discussions int64  `json:"discussions"`
	// Detail full.
	Intro string `json:"intro,omitempty"`
}

type discussionItem struct {
	DiscussionID int64  `json:"discussionId"`
	Subject      string `json:"subject"`
	Author       string `json:"author,omitempty"`
	Message      string `json:"message,omitempty"`
	Modified     *stamp `json:"modified,omitempty"`
	Replies      int64  `json:"replies"`
	Pinned       bool   `json:"pinned,omitempty"`
	// Detail full.
	FirstPostID int64  `json:"firstPostId,omitempty"`
	Created     *stamp `json:"created,omitempty"`
}

type discussionsOut struct {
	zoned
	Page        int              `json:"page"`
	PerPage     int              `json:"perPage"`
	Forums      []forumItem      `json:"forums,omitempty"`
	ForumID     int64            `json:"forumId,omitempty"`
	Discussions []discussionItem `json:"discussions,omitempty"`
	Truncated   bool             `json:"truncated,omitempty"`
	Stored      bool             `json:"stored"`
}

func (k *kit) forumsTool() *Tool {
	t := readTool(k, ToolForums, "Forums and discussions",
		"With courseId, the course's forums (id, type, name, number of discussions); with forumId, a page of its discussions, newest first (discussion id, subject, first message as text, author, last change, replies, pinned). Detail full adds forum intros, first post ids and creation times. With a course limit, a forum must belong to an allowed course.",
		obj(map[string]any{
			"courseId": intProp("Moodle course id: list its forums", 1, 0),
			"course":   courseNameProp,
			"forumId":  intProp("Moodle forum id: read its discussions", 1, 0),
			"page":     intProp("page of discussions, from 0", 0, 1000),
			"perPage":  intProp("discussions per page (default 20)", 1, maxPerPage),
			"detail":   detailProp(),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnForums, moodle.FnDiscussions},
		func(c *call, in discussionsIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			if in.CourseID < 0 || in.ForumID < 0 || in.Page < 0 || in.PerPage < 0 {
				return nil, inputError("ids, page and perPage must not be negative")
			}
			if in.CourseID == 0 && in.ForumID == 0 {
				return nil, inputError("give courseId (to list its forums) or forumId (to read discussions)")
			}
			perPage := in.PerPage
			if perPage == 0 {
				perPage = defaultPerPage
			}
			perPage = min(perPage, maxPerPage)
			out := discussionsOut{Page: in.Page, PerPage: perPage}
			// The forums of the course, or (to check that a forum belongs to
			// an allowed course) of every course the user may reach.
			cs, err := c.courses(in.CourseID)
			if err != nil {
				return nil, err
			}
			if len(cs) == 0 {
				return nil, errNotInScope
			}
			res, err := c.one(moodle.ForumsReq(courseIDs(cs)))
			if err != nil {
				return nil, err
			}
			forums, err := moodle.Forums(res)
			if err != nil {
				return nil, err
			}
			ids := make([]int64, 0, len(forums))
			for _, f := range forums {
				ids = append(ids, f.Course)
			}
			allowed, err := c.allowedSet(ids)
			if err != nil {
				return nil, err
			}
			found := in.ForumID == 0
			list := []forumItem{}
			for _, f := range forums {
				if !allowed[f.Course] {
					continue
				}
				if f.ID == in.ForumID {
					found = true
				}
				if in.CourseID > 0 && f.Course == in.CourseID {
					fi := forumItem{ID: f.ID, CMID: f.CMID, CourseID: f.Course, Type: f.Type, Name: f.Name, Discussions: f.NumDiscussions}
					if isFull {
						fi.Intro = text(f.Intro, 2000)
					}
					list = append(list, fi)
				}
			}
			if !found {
				return nil, errNotInScope
			}
			if in.CourseID > 0 {
				out.Forums = list
			}
			if in.ForumID == 0 {
				return out, nil
			}
			return c.discussions(out, in.ForumID, in.Page, perPage, isFull)
		})
	t.OutputSchema = outSchema[discussionsOut]()
	return t
}

// discussions reads a page of a forum's discussions into out, within the
// text budget.
func (c *call) discussions(out discussionsOut, forumID int64, page, perPage int, isFull bool) (any, error) {
	res, err := c.one(moodle.DiscussionsReq(forumID, page, perPage))
	if err != nil {
		return nil, err
	}
	ds, err := moodle.Discussions(res)
	if err != nil {
		return nil, err
	}
	out.ForumID = forumID
	budget := textBudget
	out.Discussions = []discussionItem{}
	for _, d := range ds {
		if budget <= 0 {
			out.Truncated = true
			break
		}
		subject := strings.TrimSpace(d.Subject)
		if subject == "" {
			subject = strings.TrimSpace(d.Name)
		}
		msg := text(d.Message, maxTextPerItem)
		budget -= len([]rune(msg))
		di := discussionItem{DiscussionID: d.DiscussionID(), Subject: subject, Author: d.UserFullName, Message: msg,
			Modified: c.at(d.TimeModified), Replies: d.NumReplies, Pinned: d.Pinned}
		if isFull {
			di.FirstPostID, di.Created = d.ID, c.at(d.Created)
		}
		out.Discussions = append(out.Discussions, di)
		if len(out.Discussions) >= perPage {
			break
		}
	}
	return out, nil
}

// moodle_forum_posts

type postsIn struct {
	DiscussionID int64  `json:"discussionId"`
	Detail       string `json:"detail,omitempty"`
}

type postAttachment struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Detail full.
	Size int64 `json:"size,omitempty"`
}

type postItem struct {
	ID          int64            `json:"id"`
	ParentID    *int64           `json:"parentId,omitempty"`
	Subject     string           `json:"subject"`
	Author      string           `json:"author,omitempty"`
	Message     string           `json:"message"`
	Truncated   bool             `json:"truncated,omitempty"`
	Created     *stamp           `json:"created,omitempty"`
	Modified    *stamp           `json:"modified,omitempty"`
	Attachments []postAttachment `json:"attachments"`
}

type postsOut struct {
	zoned
	DiscussionID int64      `json:"discussionId"`
	ForumID      int64      `json:"forumId"`
	CourseID     int64      `json:"courseId"`
	Posts        []postItem `json:"posts"`
	Truncated    bool       `json:"truncated,omitempty"`
	Stored       bool       `json:"stored"`
}

func (k *kit) postsTool() *Tool {
	t := readTool(k, ToolForumPosts, "Forum posts",
		"The posts of one forum discussion, oldest first: id, parent, subject, author, message as text, times and attachments (name and link without token; detail full adds the size), at most 200.",
		obj(map[string]any{"discussionId": intProp("Moodle discussion id", 1, 0), "detail": detailProp()}, "discussionId"),
		[]string{moodle.FnPosts},
		func(c *call, in postsIn) (any, error) {
			isFull := wantsFull(in.Detail)
			if in.DiscussionID < 1 {
				return nil, inputError("discussionId must be a positive number")
			}
			res, err := c.one(moodle.PostsReq(in.DiscussionID))
			if err != nil {
				return nil, err
			}
			dp, err := moodle.Posts(res)
			if err != nil {
				return nil, err
			}
			// Moodle names the course in the answer; nothing is handed out
			// before this check.
			if err := c.allowed(dp.CourseID); err != nil {
				return nil, err
			}
			out := postsOut{DiscussionID: in.DiscussionID, ForumID: dp.ForumID, CourseID: dp.CourseID, Posts: []postItem{}}
			budget := textBudget
			for i, p := range dp.Posts {
				if i >= maxPostsPerCall || budget <= 0 {
					out.Truncated = true
					break
				}
				whole := moodle.HTMLText(p.Message)
				msg := moodle.Clip(whole, maxTextPerItem)
				budget -= len([]rune(msg))
				post := postItem{ID: p.ID, Subject: p.Subject, Author: p.Author.FullName, Message: msg, Truncated: len(msg) < len(whole),
					Created: c.at(p.TimeCreated), Modified: c.at(p.TimeModified), Attachments: []postAttachment{}}
				for _, a := range p.Attachments {
					pa := postAttachment{Name: a.FileName, URL: moodle.RedactURL(a.URL)}
					if isFull {
						pa.Size = a.FileSize
					}
					post.Attachments = append(post.Attachments, pa)
				}
				if p.HasParent || (p.ParentID != nil && *p.ParentID > 0) {
					post.ParentID = p.ParentID
				}
				out.Posts = append(out.Posts, post)
			}
			return out, nil
		})
	t.OutputSchema = outSchema[postsOut]()
	return t
}

// moodle_course_participants

type participantsIn struct {
	CourseID int64    `json:"courseId,omitempty"`
	Course   string   `json:"course,omitempty"`
	Roles    []string `json:"roles,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

type participantItem struct {
	FullName string   `json:"fullName"`
	Roles    []string `json:"roles"`
}

type participantsOut struct {
	CourseID     int64             `json:"courseId"`
	Participants []participantItem `json:"participants"`
	Count        int               `json:"count"`
	// StudentCount counts the participants whose only role is student
	// (concise leaves them out of the list).
	StudentCount int    `json:"studentCount"`
	Truncated    bool   `json:"truncated,omitempty"`
	Note         string `json:"note,omitempty"`
	Stored       bool   `json:"stored"`
}

// participantRoles are the tools' words for Moodle's standard roles; any
// other role keeps its name.
var participantRoles = map[string]string{
	"student": moodle.RoleStudent, "teacher": moodle.RoleTutor,
	"editingteacher": moodle.RoleTeacher, "manager": moodle.RoleTeacher, "coursecreator": moodle.RoleTeacher,
}

// maxFilteredParticipants caps a participants read with a roles filter:
// Moodle filters no roles itself, so the pages are read and filtered here.
const maxFilteredParticipants = 5 * moodle.MaxParticipants

// participantsNote says a course has more participants than one call
// reads; participantsFilteredNote the same with a roles filter.
var (
	participantsNote = "The course has more than " + strconv.Itoa(moodle.MaxParticipants) +
		" participants; only the first were read (in Moodle's order, not by role). Give roles (for example tutor, teacher) to read up to " +
		strconv.Itoa(maxFilteredParticipants) + " and keep only those."
	participantsFilteredNote = "The course has more than " + strconv.Itoa(maxFilteredParticipants) +
		" participants; only the first were read and filtered."
)

// participantPages reads a course's members: one page, or with a roles
// filter up to maxFilteredParticipants in pages (the first alone, the
// rest in one batch when the first was full). truncated: there are more.
func (c *call) participantPages(courseID int64, filtered bool) ([]moodle.Participant, bool, error) {
	// One more than the cap: a course with more says truncated.
	res, err := c.one(moodle.ParticipantsUpToReq(courseID, moodle.MaxParticipants+1))
	if err != nil {
		return nil, false, err
	}
	ps, err := moodle.Participants(res)
	if err != nil {
		return nil, false, err
	}
	if len(ps) <= moodle.MaxParticipants {
		return ps, false, nil
	}
	ps = ps[:moodle.MaxParticipants]
	if !filtered {
		return ps, true, nil
	}
	var reqs []moodle.Req
	for from := moodle.MaxParticipants; from < maxFilteredParticipants; from += moodle.MaxParticipants {
		limit := moodle.MaxParticipants
		if from+limit >= maxFilteredParticipants {
			limit++ // the last page tells a course with more
		}
		reqs = append(reqs, moodle.ParticipantsPageReq(courseID, from, limit))
	}
	pages, err := c.batch(reqs)
	if err != nil {
		return nil, false, err
	}
	for _, r := range pages {
		page, err := moodle.Participants(r)
		if err != nil {
			return nil, false, err
		}
		ps = append(ps, page...)
		if len(page) < moodle.MaxParticipants {
			break
		}
	}
	if len(ps) > maxFilteredParticipants {
		return ps[:maxFilteredParticipants], true, nil
	}
	return ps, false, nil
}

func (k *kit) participantsTool() *Tool {
	t := readTool(k, ToolParticipants, "Course participants",
		"The participants of a course with full name and roles only (student, tutor = non-editing teacher, teacher; other roles "+
			"by their name), for questions such as who the tutors are. Concise lists everyone but the students and counts them; "+
			"full lists all; roles filters. Never e-mail addresses or profiles.",
		obj(map[string]any{
			"courseId": courseIDProp,
			"course":   courseNameProp,
			"roles": map[string]any{"type": "array", "maxItems": 10, "description": "only these roles, e.g. [\"tutor\",\"teacher\"]",
				"items": map[string]any{"type": "string", "minLength": 1, "maxLength": 60}},
			"detail": detailProp(),
		}),
		[]string{moodle.FnUsersCourses, moodle.FnParticipants},
		func(c *call, in participantsIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			if in.CourseID < 1 {
				return nil, errNoCourse
			}
			isFull := wantsFull(in.Detail)
			if err := c.allowed(in.CourseID); err != nil {
				return nil, err
			}
			want := map[string]bool{}
			for _, r := range in.Roles {
				want[strings.ToLower(strings.TrimSpace(r))] = true
			}
			ps, truncated, err := c.participantPages(in.CourseID, len(want) > 0)
			if err != nil {
				return nil, err
			}
			out := participantsOut{CourseID: in.CourseID, Participants: []participantItem{}, Truncated: truncated}
			switch {
			case truncated && len(want) > 0:
				out.Note = participantsFilteredNote
			case truncated:
				out.Note = participantsNote
			}
			for _, p := range ps {
				roles := []string{}
				student, match := len(p.Roles) > 0, len(want) == 0
				for _, r := range p.Roles {
					name := participantRoles[strings.ToLower(r.ShortName)]
					if name == "" {
						name = moodle.Clip(cmp.Or(r.ShortName, r.Name), 60)
					}
					if !slices.Contains(roles, name) {
						roles = append(roles, name)
					}
					student = student && name == moodle.RoleStudent
					match = match || want[strings.ToLower(name)]
				}
				if student {
					out.StudentCount++
				}
				if !match || student && !isFull && !want[moodle.RoleStudent] {
					continue
				}
				out.Participants = append(out.Participants, participantItem{FullName: moodle.Clip(p.FullName, 200), Roles: roles})
			}
			out.Count = len(out.Participants)
			return out, nil
		})
	t.OutputSchema = outSchema[participantsOut]()
	return t
}
