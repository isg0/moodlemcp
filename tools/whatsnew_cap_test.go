// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strconv"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// What changed reads the new discussions of at most 20 forums (those
// changed last) and says when it left some out.
func TestWhatsNewCapsForumReads(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	const forums = 25
	e.f.Lock(func() {
		var mods []map[string]any
		for i := range forums {
			cmid, inst := int64(700+i), int64(900+i)
			mods = append(mods, map[string]any{"id": cmid, "name": "Forum " + strconv.Itoa(i), "instance": inst, "modname": "forum"})
			e.f.Updates[testmoodle.CourseAlgo] = append(e.f.Updates[testmoodle.CourseAlgo], map[string]any{"contextlevel": "module",
				"id": cmid, "updates": []map[string]any{{"name": "discussions", "timeupdated": testmoodle.Now - 600 - int64(i), "itemids": []int64{1}}}})
			e.f.Discussions[inst] = []map[string]any{{"id": 5000 + i, "discussion": 6000 + i, "name": "Topic", "subject": "Topic",
				"userfullname": "Pat Peer", "created": testmoodle.Now - 600, "timemodified": testmoodle.Now - 600, "numreplies": 0}}
		}
		e.f.Contents[testmoodle.CourseAlgo] = append(e.f.Contents[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "name": "Forums", "section": 9, "modules": mods})
	})
	v := e.ok(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
	read := map[string]bool{}
	for _, a := range items(v, "activities") {
		if a["discussions"] != nil {
			read[a["name"].(string)] = true
		}
	}
	if len(read) != 20 || v["truncated"] != true || v["discussionsOmitted"] != float64(forums+1-20) {
		t.Errorf("forums read %d, truncated %v, omitted %v", len(read), v["truncated"], v["discussionsOmitted"])
	}
	// Those changed last are read.
	if !read["Forum 0"] || read["Forum 24"] {
		t.Errorf("read: %v", read)
	}
	e.conforms(tools.ToolWhatsNew, `{"courseId":12,"detail":"full"}`)
}
