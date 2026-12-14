// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"testing"

	"github.com/isg0/moodlemcp/moodle"
)

// The fields the write previews and the closed-sheet check read are part
// of the shared types: whether submissions are enabled, a post's author id
// (null when the forum hides it) and who started a discussion.
func TestDecodesSubmissionsEnabledAndAuthorIDs(t *testing.T) {
	t.Parallel()
	var st moodle.StatusWithSummary
	if err := moodle.Decode(moodle.Res{Raw: json.RawMessage(`{"lastattempt":{"submissionsenabled":false}}`)}, &st); err != nil {
		t.Fatal(err)
	}
	if st.LastAttempt == nil || st.LastAttempt.SubmissionsEnabled == nil || bool(*st.LastAttempt.SubmissionsEnabled) {
		t.Errorf("submissionsenabled false not read: %+v", st.LastAttempt)
	}
	ds, err := moodle.Discussions(moodle.Res{Raw: json.RawMessage(`{"discussions":[{"id":1,"userid":42}]}`)})
	if err != nil || len(ds) != 1 || ds[0].UserID != 42 {
		t.Errorf("discussion userid: %+v, %v", ds, err)
	}
	var dp moodle.DiscussionPosts
	raw := `{"posts":[{"id":1,"author":{"id":42,"fullname":"A"}},{"id":2,"author":{"id":null,"fullname":"B"}}]}`
	if err := json.Unmarshal([]byte(raw), &dp); err != nil {
		t.Fatal(err)
	}
	if len(dp.Posts) != 2 || dp.Posts[0].Author.ID == nil || *dp.Posts[0].Author.ID != 42 || dp.Posts[1].Author.ID != nil {
		t.Errorf("post author ids: %+v", dp.Posts)
	}
}
