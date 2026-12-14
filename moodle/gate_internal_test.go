// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import "testing"

// Every function the curated tools and the generic call read passes the
// gate of the read path.
func TestGatePassesEveryRead(t *testing.T) {
	t.Parallel()
	ws := &WS{}
	reads := append(ReadOnlyNames(), FnUsersCourses, FnContents, FnCourseModule, FnModuleByInstance, FnAssignments,
		FnSubmissionStatus, FnGradeItems, FnCourseGrades, FnCalendarEvents, FnActionEvents, FnForums, FnDiscussions,
		FnPosts, FnParticipants, FnQuizzes, FnQuizBestGrade, FnPages, FnResources, FnURLs, FnFolders, FnUserGroups,
		FnBBB, FnBBBRecordings, FnCompletionStatuses, FnUpdatesSince, FnQuizAttempts, FnQuizAttemptsOld,
		FnListParticipants, SiteInfoFunction)
	for _, fn := range reads {
		if err := ws.gate(fn); err != nil {
			t.Errorf("gate(%s) = %v", fn, err)
		}
	}
	for _, fn := range WriteNames() {
		if ws.gate(fn) == nil {
			t.Errorf("gate passes the write %s", fn)
		}
	}
}
