// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_forum_discussions

type discussionsIn struct {
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	ForumID  int64  `json:"forumId,omitempty"`
	Forum    string `json:"forum,omitempty"`
	Unread   bool   `json:"unread,omitempty"`
	Since    string `json:"since,omitempty"`
	Page     int    `json:"page,omitempty"`
	PerPage  int    `json:"perPage,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// forumAnnouncements is the forum argument for the course's announcements
// forum (Moodle's forum type news).
const forumAnnouncements = "announcements"

type forumItem struct {
	ID          int64  `json:"id"`
	CMID        int64  `json:"cmid"`
	CourseID    int64  `json:"courseId"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Discussions int64  `json:"discussions"`
	// Tracked: Moodle tracks the user's read posts in this forum; Unread
	// counts the unread posts there (Moodle's own tracking; nothing is
	// stored here).
	Tracked bool   `json:"tracked,omitempty"`
	Unread  *int64 `json:"unread,omitempty"`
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
	// Unread counts the discussion's posts the user has not read (in a
	// forum Moodle tracks for the user).
	Unread int64 `json:"unread,omitempty"`
	Pinned bool  `json:"pinned,omitempty"`
	// Detail full.
	FirstPostID int64  `json:"firstPostId,omitempty"`
	Created     *stamp `json:"created,omitempty"`
}

type discussionsOut struct {
	zoned
	// Page and PerPage page the discussions; the forum list has none.
	Page    *int `json:"page,omitempty"`
	PerPage *int `json:"perPage,omitempty"`
	// Forums and Discussions: the list the call asked for is there even
	// when it is empty.
	Forums      *[]forumItem      `json:"forums,omitempty"`
	ForumID     int64             `json:"forumId,omitempty"`
	Discussions *[]discussionItem `json:"discussions,omitempty"`
	// Tracked is the forum's read tracking for the user, with unread.
	Tracked *bool `json:"tracked,omitempty"`
	// Since is the start of the since filter.
	Since *stamp `json:"since,omitempty"`
	// NextPage: the page was full, so the next page may hold more
	// discussions (with since: newer than since).
	NextPage  *int   `json:"nextPage,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Note      string `json:"note,omitempty"`
	Stored    bool   `json:"stored"`
}

// discussionFilter are the unread and since filters of a page.
type discussionFilter struct {
	unread bool
	since  *time.Time
}

// oldPostsNote says what Moodle's read tracking leaves out: a post older
// than the site's forum_oldpostdays (14 days by default) counts as read
// whether the user read it or not (mod/forum/lib.php, 4.5 and 5.3).
const oldPostsNote = "Moodle counts posts older than the site's read-tracking limit (forum_oldpostdays, 14 days by default) as read, " +
	"so unread leaves them out; since finds older posts."

// untrackedNote says why unread cannot filter a forum.
const untrackedNote = "Moodle does not track read posts for the user in this forum, so unread cannot tell: every discussion is listed " +
	"(since and the last change help instead)."

func (k *kit) forumsTool() *Tool {
	t := readTool(k, ToolForums, "Forums and discussions",
		"With courseId, the course's forums (id, type, name, number of discussions, unread posts if tracked); with forumId or forum announcements, a page of its discussions, newest first (discussion id, subject, first message as text, author, last change, replies, unread, pinned). unread and since filter. Detail full adds forum intros, first post ids and creation times. With a course limit, a forum must belong to an allowed course.",
		obj(map[string]any{
			"courseId": intProp("Moodle course id: list its forums", 1, 0),
			"course":   courseNameProp,
			"forumId":  intProp("Moodle forum id: read its discussions", 1, 0),
			"forum":    map[string]any{"type": "string", "enum": []string{forumAnnouncements}},
			"unread":   boolProp("only with unread posts"),
			"since":    map[string]any{"type": "string", "pattern": sincePattern, "description": "changed since (as in moodle_whats_new)"},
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
			if err := in.check(); err != nil {
				return nil, err
			}
			filter, err := c.discussionFilterOf(in, k.now().UTC())
			if err != nil {
				return nil, err
			}
			return c.forums(in, filter)
		})
	t.OutputSchema = outSchema[discussionsOut]()
	return t
}

// check refuses arguments that do not fit together.
func (in discussionsIn) check() error {
	announcements := in.Forum == forumAnnouncements
	switch {
	case in.CourseID < 0 || in.ForumID < 0 || in.Page < 0 || in.PerPage < 0:
		return inputError("ids, page and perPage must not be negative")
	case in.Forum != "" && !announcements:
		return inputError("forum: announcements")
	case announcements && in.ForumID != 0:
		return inputError("give forumId or forum, not both")
	case announcements && in.CourseID == 0:
		return inputError("forum announcements: give courseId or course")
	case in.CourseID == 0 && in.ForumID == 0:
		return inputError("give courseId (to list its forums) or forumId (to read discussions)")
	}
	return nil
}

// discussionFilterOf reads the unread and since arguments; a since date
// starts at midnight of the user's zone.
func (c *call) discussionFilterOf(in discussionsIn, now time.Time) (discussionFilter, error) {
	filter := discussionFilter{unread: in.Unread}
	if in.Since == "" {
		return filter, nil
	}
	since, date, err := sinceOf(in.Since, 0, now)
	if err != nil {
		return filter, err
	}
	if date {
		since = dayStart(since.Year(), since.Month(), since.Day(), c.location())
	}
	filter.since = &since
	return filter, nil
}

// sinceListNote says that the forum list ignored since: Moodle's forum
// list (mod_forum_get_forums_by_courses, Moodle 4.5 and 5.3) has no date of a
// last post (its timemodified is the forum's settings), and
// reading every forum's discussions to find one would cost a request per
// forum. A note keeps the list useful where a refusal would not.
const sinceListNote = "since filters a forum's discussions only: this list of forums is not filtered by it " +
	"(give forumId, or forum announcements, with since)."

// forums answers moodle_forum_discussions: the course's forums, or a
// page of one forum's discussions (forumId, or the course's
// announcements forum).
func (c *call) forums(in discussionsIn, filter discussionFilter) (any, error) {
	isFull := wantsFull(in.Detail)
	perPage := min(cmp.Or(in.PerPage, defaultPerPage), maxPerPage)
	var out discussionsOut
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
	forums, err := moodle.TrackedForums(res)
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
	forums = slices.DeleteFunc(forums, func(f moodle.TrackedForum) bool { return !allowed[f.Course] })
	announcements := in.Forum == forumAnnouncements
	if announcements {
		i := slices.IndexFunc(forums, func(f moodle.TrackedForum) bool {
			return f.Course == in.CourseID && f.Type == moodle.ForumNews
		})
		if i < 0 {
			return nil, inputError("this course has no announcements forum the user may read")
		}
		in.ForumID = forums[i].ID
	}
	if in.ForumID == 0 {
		list, untracked := forumList(forums, in.CourseID, in.Unread, isFull)
		out.Forums = &list
		if untracked > 0 {
			out.Note = strconv.Itoa(untracked) + map[bool]string{true: " forum does not", false: " forums do not"}[untracked == 1] +
				" track read posts for the user: their unread posts are unknown (read their discussions with since)."
		}
		if in.Unread {
			out.Note = joinNote(out.Note, oldPostsNote)
		}
		if filter.since != nil {
			out.Note = joinNote(out.Note, sinceListNote)
		}
		return out, nil
	}
	i := slices.IndexFunc(forums, func(f moodle.TrackedForum) bool { return f.ID == in.ForumID })
	if i < 0 {
		return nil, errNotInScope
	}
	if in.CourseID > 0 && !announcements {
		list, _ := forumList(forums, in.CourseID, in.Unread, isFull)
		out.Forums = &list
	}
	out.Tracked = ptr(bool(forums[i].IsTracked))
	switch {
	case filter.unread && !*out.Tracked:
		out.Note, filter.unread = untrackedNote, false
	case filter.unread:
		out.Note = oldPostsNote
	}
	if filter.since != nil {
		out.Since = ptr(c.in(*filter.since))
	}
	return c.discussions(out, in.ForumID, in.Page, perPage, isFull, filter)
}

// forumList lists the forums of a course with their tracking; unread
// keeps those with unread posts and counts the untracked ones.
func forumList(forums []moodle.TrackedForum, courseID int64, unread, isFull bool) (list []forumItem, untracked int) {
	list = []forumItem{}
	for _, f := range forums {
		if f.Course != courseID {
			continue
		}
		fi := forumItem{ID: f.ID, CMID: f.CMID, CourseID: f.Course, Type: f.Type, Name: f.Name, Discussions: f.NumDiscussions,
			Tracked: bool(f.IsTracked)}
		if fi.Tracked {
			var n int64
			if f.UnreadPosts != nil {
				n = *f.UnreadPosts
			}
			fi.Unread = &n
		}
		if isFull {
			fi.Intro = text(f.Intro, 2000)
		}
		if unread && !fi.Tracked {
			untracked++
		}
		if unread && (fi.Unread == nil || *fi.Unread == 0) {
			continue
		}
		list = append(list, fi)
	}
	return list, untracked
}

// discussions reads a page of a forum's discussions into out, within the
// text budget.
func (c *call) discussions(out discussionsOut, forumID int64, page, perPage int, isFull bool, filter discussionFilter) (any, error) {
	res, err := c.one(moodle.DiscussionsReq(forumID, page, perPage))
	if err != nil {
		return nil, err
	}
	ds, err := moodle.TrackedDiscussions(res)
	if err != nil {
		return nil, err
	}
	out.ForumID, out.Page, out.PerPage = forumID, ptr(page), ptr(perPage)
	ds = ds[:min(len(ds), perPage)]
	// Moodle lists the pinned, then the starred discussions first, then
	// the others by their last post, newest first: a full page may have
	// more on the next page, unless since is given and the page's last
	// discussion is older than since.
	if n := len(ds); n == perPage && n > 0 {
		last := ds[n-1]
		if last.Pinned || bool(last.Starred) || filter.since == nil || last.TimeModified >= filter.since.Unix() {
			out.NextPage = ptr(page + 1)
		}
	}
	budget := textBudget
	list := []discussionItem{}
	out.Discussions = &list
	for _, d := range ds {
		if filter.unread && d.NumUnread == 0 || filter.since != nil && d.TimeModified < filter.since.Unix() {
			continue
		}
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
			Modified: c.at(d.TimeModified), Replies: d.NumReplies, Unread: d.NumUnread, Pinned: d.Pinned}
		if isFull {
			di.FirstPostID, di.Created = d.ID, c.at(d.Created)
		}
		list = append(list, di)
		if len(list) >= perPage {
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
	// IncludeContacts: the user asks how to reach someone, so the
	// answer gives the e-mail addresses Moodle shows.
	IncludeContacts bool `json:"includeContacts,omitempty"`
}

type participantItem struct {
	FullName string   `json:"fullName"`
	Roles    []string `json:"roles"`
	Email    string   `json:"email,omitempty"`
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
func (c *call) participantPages(courseID int64, filtered, emails bool) ([]moodle.Participant, bool, error) {
	ask := func(r moodle.Req) moodle.Req {
		if emails {
			return moodle.WithEmails(r)
		}
		return r
	}
	// One more than the cap: a course with more says truncated.
	res, err := c.one(ask(moodle.ParticipantsUpToReq(courseID, moodle.MaxParticipants+1)))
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
		reqs = append(reqs, ask(moodle.ParticipantsPageReq(courseID, from, limit)))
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
		"The participants of a course with full name and roles (student, tutor = non-editing teacher, teacher; other roles "+
			"by their name), e.g. who the tutors are. Concise lists everyone but the students and counts them; "+
			"full lists all; roles filters. E-mail only with includeContacts; never profiles.",
		obj(map[string]any{
			"courseId": courseIDProp,
			"course":   courseNameProp,
			"roles": map[string]any{"type": "array", "maxItems": 10, "description": "only these roles, e.g. [\"tutor\",\"teacher\"]",
				"items": map[string]any{"type": "string", "minLength": 1, "maxLength": 60}},
			"detail":          detailProp(),
			"includeContacts": boolProp("user asks how to reach someone"),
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
			c.contacts.keep = in.IncludeContacts
			ps, truncated, err := c.participantPages(in.CourseID, len(want) > 0, in.IncludeContacts)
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
				item := participantItem{FullName: moodle.Clip(p.FullName, 200), Roles: roles}
				if in.IncludeContacts {
					item.Email = moodle.Clip(p.Email, 200)
				}
				out.Participants = append(out.Participants, item)
			}
			out.Count = len(out.Participants)
			return out, nil
		})
	t.OutputSchema = outSchema[participantsOut]()
	return t
}
