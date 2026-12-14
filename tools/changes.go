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

// moodle_whats_new

type whatsNewIn struct {
	termIn
	CourseID int64  `json:"courseId,omitempty"`
	Course   string `json:"course,omitempty"`
	Since    string `json:"since,omitempty"`
	Hours    int    `json:"hours,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type newDiscussion struct {
	Subject  string `json:"subject"`
	Author   string `json:"author,omitempty"`
	Replies  int64  `json:"replies"`
	Modified *stamp `json:"modified,omitempty"`
}

type changedActivity struct {
	CourseID    int64           `json:"courseId"`
	Course      string          `json:"course"`
	CMID        int64           `json:"cmid"`
	Name        string          `json:"name"`
	Type        string          `json:"type"`
	Changes     []string        `json:"changes"`
	At          *stamp          `json:"at,omitempty"`
	Discussions []newDiscussion `json:"discussions,omitempty"`
}

type whatsNewOut struct {
	zoned
	answerMeta
	Since      stamp             `json:"since"`
	Term       termView          `json:"term"`
	Counts     map[string]int    `json:"counts"`
	Activities []changedActivity `json:"activities"`
	// DiscussionsOmitted counts the changed forums whose discussions were
	// not read (more than maxForumReads; truncated is set).
	DiscussionsOmitted int      `json:"discussionsOmitted,omitempty"`
	Errors             []string `json:"errors,omitempty"`
	Incomplete         bool     `json:"incomplete,omitempty"`
	Stored             bool     `json:"stored"`
}

// maxForumReads caps the forums whose new discussions one call reads:
// those changed last.
const maxForumReads = 20

// areaLabels name Moodle's update areas for people.
var areaLabels = map[string]string{
	"configuration": "settings or description", "fileareas": "files", "contentfiles": "files", "introfiles": "files",
	"completion": "your completion", "ratings": "ratings", "comments": "comments", "gradeitems": "your grade",
	"outcomes": "outcomes", "discussions": "forum discussions", "submissions": "your submission", "grades": "your grade",
	"entries": "entries", "attempts": "attempts", "answers": "answers", "pages": "pages", "chapters": "chapters",
}

// countKey is the counts key of an area.
func countKey(area string) string {
	switch area {
	case "gradeitems", "grades":
		return "grades"
	case "discussions":
		return "forumDiscussions"
	case "fileareas", "contentfiles", "introfiles":
		return "files"
	case "configuration":
		return "settings"
	}
	return "other"
}

func (k *kit) whatsNewTool() *Tool {
	t := readTool(k, ToolWhatsNew, "What changed",
		"What changed in the user's courses since a time (default the last 24 hours): per activity, new or changed files, "+
			"settings, the user's new grades, forum discussions, comments and ratings, with counts. With detail full, the new forum "+
			"discussions' subjects and authors (read live, never stored; of the 20 forums changed last). Answers \"what changed since yesterday\" and \"what did I "+
			"miss in the forum this week\".",
		obj(termProps(termCurrent, map[string]any{
			"courseId": optionalCourseProp,
			"course":   courseNameProp,
			"since":    map[string]any{"type": "string", "pattern": sincePattern, "description": "YYYY-MM-DD (from the start of that day in the user's zone) or a time with a zone (2026-12-10T08:00+01:00); overrides hours"},
			"hours":    intProp("hours back (default 24, at most 336)", 1, maxNewHours),
			"detail":   detailProp(),
		})),
		[]string{moodle.FnUsersCourses, moodle.FnUpdatesSince, moodle.FnContents, moodle.FnDiscussions},
		func(c *call, in whatsNewIn) (any, error) {
			id, err := c.courseByName(in.CourseID, in.Course)
			if err != nil {
				return nil, err
			}
			in.CourseID = id
			isFull := wantsFull(in.Detail)
			now := k.now().UTC()
			since, date, err := sinceOf(in.Since, in.Hours, now)
			if err != nil {
				return nil, err
			}
			cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, isFull)
			if err != nil {
				return nil, err
			}
			if date {
				// A date: from the start of that day in the user's zone.
				since = dayStart(since.Year(), since.Month(), since.Day(), c.location())
			}
			out := whatsNewOut{Since: c.in(since), Term: view, Counts: map[string]int{}, Activities: []changedActivity{}}
			reqs := make([]moodle.Req, 0, len(cs))
			for _, co := range cs {
				reqs = append(reqs, moodle.UpdatesSinceReq(co.ID, since))
			}
			res, err := c.batch(reqs)
			if err != nil {
				return nil, err
			}
			var probs problems
			changed := map[int64][]moodle.UpdatedInstance{}
			var withChanges []moodle.Course
			for i, co := range cs {
				inst, err := moodle.UpdatesSince(res[i])
				if err != nil {
					probs.add(co.ShortName+" changes", err)
					continue
				}
				for _, u := range inst {
					if u.ContextLevel == "module" && len(u.Updates) > 0 {
						changed[co.ID] = append(changed[co.ID], u)
					}
				}
				if len(changed[co.ID]) > 0 {
					withChanges = append(withChanges, co)
				}
			}
			// The names of the changed activities: one light contents read per
			// course with changes, in one batch.
			reqs = reqs[:0]
			for _, co := range withChanges {
				reqs = append(reqs, moodle.ContentsLightReq(co.ID))
			}
			res, err = c.batch(reqs)
			if err != nil {
				return nil, err
			}
			type forumAt struct{ act, forum int64 }
			var forums []forumAt
			for i, co := range withChanges {
				mods := map[int64]moodle.Module{}
				secs, err := moodle.DecodeSections(res[i])
				if err != nil {
					// The changes stay, without the activities' names.
					probs.add(co.ShortName+" activity names", err)
				}
				for _, s := range secs {
					for _, m := range s.Modules {
						mods[m.ID] = m
					}
				}
				for _, u := range changed[co.ID] {
					m, ok := mods[u.ID]
					switch {
					case !ok && err != nil:
						m = moodle.Module{ID: u.ID, Name: "activity " + strconv.FormatInt(u.ID, 10) + " changed"}
					case !ok:
						continue // not visible to the user (anymore)
					}
					a := changedActivity{CourseID: co.ID, Course: co.ShortName, CMID: u.ID, Name: m.Name, Type: m.ModName, Changes: []string{}}
					var latest int64
					for _, up := range u.Updates {
						label := areaLabels[up.Name]
						if label == "" {
							label = strings.ReplaceAll(up.Name, "_", " ")
						}
						if n := len(up.ItemIDs); n > 1 && up.Name == "discussions" {
							label += " (" + strconv.Itoa(n) + ")"
						}
						if !slices.Contains(a.Changes, label) {
							a.Changes = append(a.Changes, label)
						}
						key := countKey(up.Name)
						if up.Name == "discussions" {
							out.Counts[key] += max(1, len(up.ItemIDs))
						} else {
							out.Counts[key]++
						}
						latest = max(latest, up.TimeUpdated)
						if up.Name == "discussions" && m.ModName == "forum" && isFull {
							forums = append(forums, forumAt{act: int64(len(out.Activities)), forum: m.Instance})
						}
					}
					a.At = c.at(latest)
					out.Activities = append(out.Activities, a)
				}
			}
			out.Counts["activities"] = len(out.Activities)
			if len(forums) > maxForumReads {
				slices.SortStableFunc(forums, func(a, b forumAt) int {
					return cmp.Compare(timeSec(out.Activities[b.act].At), timeSec(out.Activities[a.act].At))
				})
				out.DiscussionsOmitted, out.Truncated = len(forums)-maxForumReads, true
				forums = forums[:maxForumReads]
			}
			if len(forums) > 0 {
				reqs = reqs[:0]
				for _, f := range forums {
					reqs = append(reqs, moodle.DiscussionsReq(f.forum, 0, maxNewDiscussions))
				}
				res, err = c.batch(reqs)
				if err != nil {
					return nil, err
				}
				for i, f := range forums {
					ds, err := moodle.Discussions(res[i])
					if err != nil {
						probs.add(out.Activities[f.act].Name+" discussions", err)
						continue
					}
					list := []newDiscussion{}
					for _, d := range ds {
						if d.TimeModified < since.Unix() && d.Created < since.Unix() {
							continue
						}
						subject := cmp.Or(strings.TrimSpace(d.Subject), strings.TrimSpace(d.Name))
						list = append(list, newDiscussion{Subject: moodle.Clip(subject, 200), Author: moodle.Clip(d.UserFullName, 200),
							Replies: d.NumReplies, Modified: c.at(max(d.TimeModified, d.Created))})
					}
					out.Activities[f.act].Discussions = list
				}
			}
			slices.SortStableFunc(out.Activities, func(a, b changedActivity) int {
				return cmp.Or(cmp.Compare(timeSec(b.At), timeSec(a.At)), cmp.Compare(a.Course, b.Course))
			})
			out.Errors, out.Incomplete = probs, probs.any()
			return out, nil
		})
	t.OutputSchema = outSchema[whatsNewOut]()
	return t
}

// sinceOf reads the start of a "what changed" window; date tells that
// since was a date (YYYY-MM-DD, returned as UTC midnight), which means
// the start of that day in the user's zone, known only after the first
// request. The range check takes the day in any zone.
func sinceOf(since string, hours int, now time.Time) (t time.Time, date bool, err error) {
	if hours < 0 || hours > maxNewHours {
		return time.Time{}, false, inputError("hours: 1 to 336")
	}
	if since == "" {
		return now.Add(-time.Duration(cmp.Or(hours, defaultNewHours)) * time.Hour), false, nil
	}
	t, err = time.Parse(time.RFC3339, since)
	if err != nil {
		// A minute stamp of an answer ("2026-12-14T09:30+01:00").
		t, err = time.Parse("2006-01-02T15:04Z07:00", since)
	}
	early := t
	if err != nil {
		t, err = time.Parse(time.DateOnly, since)
		early, date = dayFrom(t), true
	}
	if err != nil {
		return time.Time{}, false, inputError("since: YYYY-MM-DD or a date and time with a zone (2026-12-14T09:30+01:00)")
	}
	if early.After(now) || now.Sub(t) > 90*24*time.Hour {
		return time.Time{}, false, inputError("since: within the last 90 days")
	}
	return t, date, nil
}

func timeSec(t *stamp) int64 {
	if t == nil {
		return 0
	}
	return t.Unix()
}
