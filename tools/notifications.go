// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/moodle"
)

// moodle_notifications reads the user's own Moodle notifications (the
// bell): new grades, forum posts, deadlines, messages from activities.
// Moodle's message_popup_get_popup_notifications only selects (4.5.17
// and 5.3.2: message/output/popup/classes/api.php), so reading marks
// nothing read; the user's own unread state stays as it was.

// ToolNotifications is the notifications tool.
const ToolNotifications = "moodle_notifications"

// Limits of the notifications tool: the page asked of Moodle when a
// filter may drop some (the newest), the default and largest answer.
const (
	notificationsRead    = 50
	defaultNotifications = 20
)

type notificationsIn struct {
	Unread bool   `json:"unread,omitempty"`
	Since  string `json:"since,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type notificationItem struct {
	Subject string `json:"subject"`
	Text    string `json:"text,omitempty"`
	// Link and LinkName: what the notification is about (an activity,
	// a post), without any token.
	Link     string `json:"link,omitempty"`
	LinkName string `json:"linkName,omitempty"`
	At       *stamp `json:"at,omitempty"`
	Read     bool   `json:"read"`
	// Detail full.
	ID        int64  `json:"id,omitempty"`
	Component string `json:"component,omitempty"`
	EventType string `json:"eventType,omitempty"`
}

type notificationsOut struct {
	zoned
	// UnreadCount is Moodle's count of the user's unread notifications.
	UnreadCount   int64              `json:"unreadCount"`
	Notifications []notificationItem `json:"notifications"`
	// Truncated: more notifications passed the filters than the limit.
	Truncated bool   `json:"truncated,omitempty"`
	Note      string `json:"note,omitempty"`
	Stored    bool   `json:"stored"`
}

// errNotificationsScoped refuses the notifications under a course limit:
// they are about every course of the user.
var errNotificationsScoped = inputError("the notifications are about every course of the user: not available with a course limit")

func (k *kit) notificationsTool() *Tool {
	t := readTool(k, ToolNotifications, "My notifications",
		"The user's own Moodle notifications, newest first: subject, text, link, time and read state, with the unread count. "+
			"Reading marks nothing read.",
		obj(map[string]any{
			"unread": boolProp("only unread ones"),
			"since":  map[string]any{"type": "string", "pattern": sincePattern, "description": "as in moodle_whats_new"},
			"limit":  intProp("at most (default 20)", 1, notificationsRead),
			"detail": detailProp(),
		}),
		[]string{moodle.FnNotifications},
		func(c *call, in notificationsIn) (any, error) {
			if u, ok := policyExtension[UnscopedPolicy](c.p); !ok || !u.AllowsUnscopedReads() {
				return nil, errNotificationsScoped
			}
			if in.Limit < 0 || in.Limit > notificationsRead {
				return nil, inputError("limit: 1 to 50")
			}
			limit := in.Limit
			if limit == 0 {
				limit = defaultNotifications
			}
			isFull := wantsFull(in.Detail)
			var since int64
			if in.Since != "" {
				t, date, err := sinceOf(in.Since, 0, k.now().UTC())
				if err != nil {
					return nil, err
				}
				if date {
					t = dayStart(t.Year(), t.Month(), t.Day(), c.location())
				}
				since = t.Unix()
			}
			// One page of the newest: the limit and one more (to tell
			// truncated), or the largest page when a filter may drop some.
			page := limit + 1
			if in.Unread || since > 0 {
				page = notificationsRead
			}
			res, err := c.one(moodle.NotificationsReq(c.ws.Info.UserID, page, 0))
			if err != nil {
				return nil, err
			}
			ns, err := moodle.DecodeNotifications(res, c.ws.Info.UserID)
			if err != nil {
				return nil, err
			}
			out := notificationsOut{UnreadCount: ns.UnreadCount, Notifications: []notificationItem{}}
			budget := textBudget
			for _, n := range ns.Notifications {
				if in.Unread && n.TimeRead != nil || n.TimeCreated < since {
					continue
				}
				if len(out.Notifications) == limit || budget <= 0 {
					out.Truncated = true
					break
				}
				it := notificationItem{Subject: moodle.Clip(n.Subject, 255), Link: moodle.RedactURL(n.ContextURL),
					LinkName: moodle.Clip(n.ContextURLName, 255), At: c.at(n.TimeCreated), Read: n.TimeRead != nil}
				body, most := notificationText(n.Text, n.FullHTML, n.Subject), 500
				if isFull {
					most = 2000
					it.ID, it.Component, it.EventType = n.ID, n.Component, n.EventType
				}
				it.Text = moodle.Clip(body, most)
				budget -= len([]rune(it.Text))
				out.Notifications = append(out.Notifications, it)
			}
			if (in.Unread || since > 0) && len(ns.Notifications) == page && !out.Truncated && !readAll(ns, in.Unread, since) {
				out.Note = "Only the " + strconv.Itoa(notificationsRead) + " newest notifications were read; older ones are not in this answer."
			}
			if len(ns.Notifications) == 0 && ns.UnreadCount > 0 {
				out.Note = "Moodle counts " + strconv.FormatInt(ns.UnreadCount, 10) + " unread notifications but lists none: " +
					"the user may have turned notifications off in the Moodle preferences."
			}
			return out, nil
		})
	t.OutputSchema = outSchema[notificationsOut]()
	return t
}

// readAll tells whether a full page of the newest notifications holds
// every one the filters keep: with since, when the page reaches back
// before since; with unread, when it holds as many unread ones as Moodle
// counts. With both, either is enough (a kept one is unread and new).
func readAll(ns moodle.Notifications, unread bool, since int64) bool {
	oldest, unreadSeen := int64(-1), int64(0)
	for _, n := range ns.Notifications {
		if oldest < 0 || n.TimeCreated < oldest {
			oldest = n.TimeCreated
		}
		if n.TimeRead == nil {
			unreadSeen++
		}
	}
	return since > 0 && oldest >= 0 && oldest < since || unread && unreadSeen >= ns.UnreadCount
}

// rePrefsLink is the link to the notification preferences Moodle puts
// into the footer of a notification's mail text; reDashLine is the line
// of dashes before a plain mail footer; rePrefsSentence is that link's
// text (English and German) at the end of the stripped text Moodle
// sends as the short message, where the link itself is gone.
var (
	rePrefsLink     = regexp.MustCompile(`(?i)<a\b[^>]*notificationpreferences\.php`)
	reDashLine      = regexp.MustCompile(`(?m)^\s*-{10,}\s*$`)
	rePrefsSentence = regexp.MustCompile(`(?i)\s*(?:change your notification preferences|ändern sie ihre benachrichtigungseinstellungen)\s*$`)
)

// notificationText is a notification's text for the answer: without the
// mail footer (from the preferences link, or from a line of dashes, to
// the end; in stripped text, the footer's link text as fullHTML shows it
// or as Moodle words it), and "" when it only repeats the subject.
func notificationText(html, fullHTML, subject string) string {
	footer := ""
	if loc := rePrefsLink.FindStringIndex(fullHTML); loc != nil {
		footer = moodle.HTMLText(fullHTML[loc[0]:])
	}
	if loc := rePrefsLink.FindStringIndex(html); loc != nil {
		html = html[:loc[0]]
	}
	t := moodle.HTMLText(html)
	if loc := reDashLine.FindStringIndex(t); loc != nil {
		t = strings.TrimSpace(t[:loc[0]])
	}
	if footer != "" && strings.HasSuffix(t, footer) {
		t = strings.TrimSpace(strings.TrimSuffix(t, footer))
	}
	t = rePrefsSentence.ReplaceAllString(t, "")
	if strings.EqualFold(t, strings.TrimSpace(moodle.HTMLText(subject))) {
		return ""
	}
	return t
}
