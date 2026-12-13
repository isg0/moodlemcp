// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0
// Ported from the host app (the host app, the host app's code).

package tools

import (
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_forum_discussions

type discussionsIn struct {
	CourseID int64 `json:"courseId,omitempty"`
	ForumID  int64 `json:"forumId,omitempty"`
	Page     int   `json:"page,omitempty"`
	PerPage  int   `json:"perPage,omitempty"`
}

func (k *kit) forumsTool() *Tool {
	return readTool(k, ToolForums, "Forums and discussions",
		"With courseId, the course's forums (id, type, name, intro, number of discussions); with forumId, a page of its discussions, newest first (discussion id, subject, first message as text, author, times, replies, pinned). With a course limit, a forum must belong to an allowed course.",
		obj(map[string]any{
			"courseId": intProp("Moodle course id: list its forums", 1, 0),
			"forumId":  intProp("Moodle forum id: read its discussions", 1, 0),
			"page":     intProp("page of discussions, from 0", 0, 1000),
			"perPage":  intProp("discussions per page (default 20)", 1, maxPerPage),
		}),
		[]string{moodle.FnForums, moodle.FnDiscussions},
		func(c *call, in discussionsIn) (any, error) {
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
			out := map[string]any{"page": in.Page, "perPage": perPage, "stored": false}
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
			found := in.ForumID == 0
			list := []map[string]any{}
			for _, f := range forums {
				if !c.p.CourseAllowed(c.ctx, f.Course) {
					continue
				}
				if f.ID == in.ForumID {
					found = true
				}
				if in.CourseID > 0 && f.Course == in.CourseID {
					list = append(list, map[string]any{"id": f.ID, "cmid": f.CMID, "courseId": f.Course, "type": f.Type,
						"name": f.Name, "intro": text(f.Intro, 2000), "discussions": f.NumDiscussions})
				}
			}
			if !found {
				return nil, errNotInScope
			}
			if in.CourseID > 0 {
				out["forums"] = list
			}
			if in.ForumID == 0 {
				return out, nil
			}
			res, err = c.one(moodle.DiscussionsReq(in.ForumID, in.Page, perPage))
			if err != nil {
				return nil, err
			}
			ds, err := moodle.Discussions(res)
			if err != nil {
				return nil, err
			}
			out["forumId"] = in.ForumID
			budget := textBudget
			items := []map[string]any{}
			for _, d := range ds {
				if budget <= 0 {
					out["truncated"] = true
					break
				}
				subject := strings.TrimSpace(d.Subject)
				if subject == "" {
					subject = strings.TrimSpace(d.Name)
				}
				msg := text(d.Message, maxTextPerItem)
				budget -= len([]rune(msg))
				items = append(items, map[string]any{"discussionId": d.DiscussionID(), "firstPostId": d.ID, "subject": subject,
					"author": d.UserFullName, "message": msg, "created": unixAt(d.Created), "modified": unixAt(d.TimeModified),
					"replies": d.NumReplies, "pinned": d.Pinned})
				if len(items) >= perPage {
					break
				}
			}
			out["discussions"] = items
			return out, nil
		})
}

// moodle_forum_posts

type postsIn struct {
	DiscussionID int64 `json:"discussionId"`
}

func (k *kit) postsTool() *Tool {
	return readTool(k, ToolForumPosts, "Forum posts",
		"The posts of one forum discussion, oldest first: id, parent, subject, author, message as text, times and attachments (name, size, type, link without token), at most 200.",
		obj(map[string]any{"discussionId": intProp("Moodle discussion id", 1, 0)}, "discussionId"),
		[]string{moodle.FnPosts},
		func(c *call, in postsIn) (any, error) {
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
			out := map[string]any{"discussionId": in.DiscussionID, "forumId": dp.ForumID, "courseId": dp.CourseID, "stored": false}
			budget := textBudget
			posts := []map[string]any{}
			for i, p := range dp.Posts {
				if i >= maxPostsPerCall || budget <= 0 {
					out["truncated"] = true
					break
				}
				full := moodle.HTMLText(p.Message)
				msg := moodle.Clip(full, maxTextPerItem)
				budget -= len([]rune(msg))
				atts := []map[string]any{}
				for _, a := range p.Attachments {
					atts = append(atts, map[string]any{"name": a.FileName, "size": a.FileSize, "mime": a.MimeType, "url": moodle.RedactURL(a.URL)})
				}
				post := map[string]any{"id": p.ID, "subject": p.Subject, "author": p.Author.FullName, "message": msg,
					"created": unixAt(p.TimeCreated), "modified": unixAt(p.TimeModified), "attachments": atts}
				if len(msg) < len(full) {
					post["truncated"] = true
				}
				if p.HasParent || (p.ParentID != nil && *p.ParentID > 0) {
					post["parentId"] = p.ParentID
				}
				posts = append(posts, post)
			}
			out["posts"] = posts
			return out, nil
		})
}

// moodle_course_participants

type participantsIn struct {
	CourseID int64 `json:"courseId"`
}

func (k *kit) participantsTool() *Tool {
	return readTool(k, ToolParticipants, "Course participants",
		"The participants of a course with full name and roles only (at most 1000), for questions such as who the tutors are. Never e-mail addresses or profiles.",
		obj(map[string]any{"courseId": courseIDProp}, "courseId"),
		[]string{moodle.FnParticipants},
		func(c *call, in participantsIn) (any, error) {
			if err := c.allowed(in.CourseID); err != nil {
				return nil, err
			}
			res, err := c.one(moodle.ParticipantsReq(in.CourseID))
			if err != nil {
				return nil, err
			}
			ps, err := moodle.Participants(res)
			if err != nil {
				return nil, err
			}
			out := map[string]any{"courseId": in.CourseID, "stored": false}
			list := []map[string]any{}
			for _, p := range ps {
				if len(list) >= moodle.MaxParticipants {
					out["truncated"] = true
					break
				}
				roles := []string{}
				for _, r := range p.Roles {
					name := r.ShortName
					if name == "" {
						name = r.Name
					}
					roles = append(roles, name)
				}
				list = append(list, map[string]any{"fullName": moodle.Clip(p.FullName, 200), "roles": roles})
			}
			out["participants"], out["count"] = list, len(list)
			return out, nil
		})
}
