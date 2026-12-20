// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"encoding/json"
	"net/url"
	"testing"
)

// A course profile request that names no user (moodle_call_readonly can
// send one) has nothing to compare: its answer is not a mismatch, so it
// is not refused as another user's. A request that names the user still
// refuses a profile of somebody else.
func TestCourseProfileWithoutAUserIsNoMismatch(t *testing.T) {
	t.Parallel()
	raw := json.RawMessage(`[{"id":5,"roles":[{"shortname":"student"}]}]`)
	noUser := Req{Function: FnCourseProfiles, Params: url.Values{"userlist[0][courseid]": {"12"}}}
	if got := checkAnswer(noUser, raw, 42); got == mismatched {
		t.Error("a profile request without a user was judged mismatched")
	}
	if got := checkAnswer(CourseRoleReq(42, 12), raw, 42); got != mismatched {
		t.Errorf("another user's profile: verdict %v, want mismatched", got)
	}
}
