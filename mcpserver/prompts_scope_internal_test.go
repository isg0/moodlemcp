// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Completion is for prompt arguments only: a resource reference, or none,
// gets an empty list (not nil, which a client may take for an error), so
// no course or file name is ever offered there.
func TestCompletionOutsidePrompts(t *testing.T) {
	t.Parallel()
	for _, ref := range []*mcp.CompleteReference{nil, {Type: "ref/resource", URI: "moodle://course/1"}} {
		res, err := complete(t.Context(), &mcp.CompleteRequest{Params: &mcp.CompleteParams{Ref: ref,
			Argument: mcp.CompleteParamsArgument{Name: "mode", Value: ""}}})
		if err != nil || res.Completion.Values == nil || len(res.Completion.Values) != 0 {
			t.Errorf("%+v: %+v %v", ref, res, err)
		}
	}
}

// lecture_review names the lecture the user asked for in the heading and
// in the step that finds its material, not "the latest lecture".
func TestLectureReviewNamesTheLecture(t *testing.T) {
	t.Parallel()
	text := lectureReview(map[string]string{"course": "Logic", "lecture": "Week 3"})
	if !strings.Contains(text, `Review the lecture "Week 3" of the course "Logic".`) || strings.Contains(text, "the latest lecture") {
		t.Errorf("lecture_review with a lecture: %s", text)
	}
}

// exercise_create keeps to the scope it was given: the topic alone, the
// sections alone, or the topic within the sections.
func TestExerciseCreateScope(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args map[string]string
		want string
	}{
		{map[string]string{"topic": "induction"}, `the topic "induction"`},
		{map[string]string{"sections": "3-4"}, `the sections "3-4"`},
		{map[string]string{"topic": "induction", "sections": "3-4"}, `the topic "induction" in the sections "3-4"`},
	} {
		c.args["course"] = "Logic"
		if text := exerciseCreate(c.args); !strings.Contains(text, c.want) || strings.Contains(text, "the topics of the latest lectures") {
			t.Errorf("%v: %s", c.args, text)
		}
	}
}
