// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"strings"
	"testing"
)

// A forum discussion as mod_forum_get_forum_discussions declares it (4.5;
// 5.3 adds userinitials and usermodifiedinitials), written by user 77 and
// last changed by user 78; the caller is user 42. canfavourite is
// Moodle's field name (British on purpose).
const discussionShape = `{"discussions":[{"id":9,"name":"Exam dates","groupid":-1,"timemodified":1,"usermodified":78,
"timestart":0,"timeend":0,"discussion":9,"parent":0,"userid":77,"created":1,"modified":1,"mailed":0,"subject":"Exam dates",
"message":"See <a href=\"https://m.example.org/user/view.php?id=77&amp;course=12\">my profile</a>","messageformat":1,
"messagetrust":0,"attachment":"","totalscore":0,"mailnow":0,"userfullname":"Pat Peer","usermodifiedfullname":"Kim Other",
"userpictureurl":"https://m.example.org/pluginfile.php/5/user/icon/f1","usermodifiedpictureurl":"https://m.example.org/pluginfile.php/6/user/icon/f1",
"userinitials":"PP","usermodifiedinitials":"KO","numreplies":2,"numunread":0,"pinned":false,"locked":false,"starred":false,
"canreply":true,"canlock":false,"canfavourite":true},
{"id":10,"name":"Mine","usermodified":42,"userid":42,"userfullname":"Sam Student","subject":"Mine",
"message":"<a href=\"https://m.example.org/user/profile.php?id=42\">me</a>","numreplies":0}]}`

// A post as mod_forum_get_discussion_posts declares it (post exporter,
// 4.5 and 5.3 alike).
const postShape = `{"posts":[{"id":31,"subject":"Re: Exam dates","replysubject":"Re: Exam dates","message":"hello",
"messageformat":1,"author":{"id":77,"fullname":"Pat Peer","isdeleted":false,
"groups":[{"id":3,"name":"Group A","urls":{"image":"https://m.example.org/pluginfile.php/1/group/icon/3/f1"}}],
"urls":{"profile":"https://m.example.org/user/view.php?id=77&course=12","profileimage":"https://m.example.org/pluginfile.php/5/user/icon/f1"}},
"discussionid":9,"hasparent":true,"parentid":30,"timecreated":1,"timemodified":1,"unread":false,"isdeleted":false,
"isprivatereply":false,"haswordcount":false,"wordcount":1,"charcount":5,
"urls":{"view":"https://m.example.org/mod/forum/discuss.php?d=9#p31","reply":"https://m.example.org/mod/forum/post.php?reply=31"},
"html":{"rating":null,"taglist":null,"authorsubheading":"by <a href=\"https://m.example.org/user/view.php?id=77&amp;course=12\">Pat Peer</a>"}}],
"forumid":4,"courseid":12,"ratinginfo":null,"warnings":[]}`

func TestStripPeopleForumShapes(t *testing.T) {
	t.Parallel()
	for name, shape := range map[string]string{"discussions": discussionShape, "posts": postShape} {
		out, err := stripPeople(json.RawMessage(shape), 42)
		if err != nil {
			t.Fatal(name, err)
		}
		raw := string(out)
		for _, leak := range []string{"pictureurl", "profileimage", "user/view.php?id=77", "id=77", `"usermodified":78`,
			`"userid":77`, `"id":77`, "user/icon"} {
			if strings.Contains(raw, leak) {
				t.Errorf("%s keeps %s: %s", name, leak, raw)
			}
		}
		for _, keep := range []string{"Pat Peer", "Exam dates"} {
			if !strings.Contains(raw, keep) {
				t.Errorf("%s lost %s: %s", name, keep, raw)
			}
		}
	}
	out, _ := stripPeople(json.RawMessage(discussionShape), 42)
	var v struct {
		Discussions []map[string]any `json:"discussions"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	mine := v.Discussions[1]
	if mine["usermodified"] != float64(42) || !strings.Contains(mine["message"].(string), "profile.php?id=42") {
		t.Errorf("the caller's own fields went: %v", mine)
	}
	if _, ok := v.Discussions[0]["message"]; ok {
		t.Error("a message linking another user's profile stays")
	}
	out, _ = stripPeople(json.RawMessage(postShape), 42)
	if !strings.Contains(string(out), "discuss.php?d=9") || !strings.Contains(string(out), "Group A") {
		t.Errorf("post links that are not about a person went: %s", out)
	}
}
