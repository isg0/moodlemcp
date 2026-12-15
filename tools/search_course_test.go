// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The course summary, the course's text blocks and its custom fields are
// searched (kind course); a block that lists people is not.
func TestSearchCourseTexts(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Blocks = map[int64][]map[string]any{testmoodle.CourseAlgo: {
			{"instanceid": 7, "name": "html", "region": "side-pre", "positionid": 0, "collapsible": true, "dockable": false,
				"contents": map[string]any{"title": "Klausurinfos", "content": "<p>Die Klausur ist im Raum Audimax.</p>",
					"contentformat": 1, "footer": "", "files": []any{}}},
			{"instanceid": 8, "name": "online_users", "region": "side-pre", "positionid": 0, "collapsible": true, "dockable": false,
				"contents": map[string]any{"title": "Online users", "content": "<p>Audimax Kim Student</p>",
					"contentformat": 1, "footer": "", "files": []any{}}},
		}}
		e.f.Filter.CustomFields = map[int64][]map[string]any{testmoodle.CourseAlgo: {
			{"name": "Prüfungsform", "shortname": "examform", "type": "text", "valueraw": "Klausur 90 min", "value": "Klausur 90 min"}}}
	})
	v := e.ok(tools.ToolSearch, `{"query":"Audimax","courseId":12}`)
	hits := items(v, "hits")
	if len(hits) != 1 || hits[0]["kind"] != "course" || hits[0]["name"] != "Klausurinfos" ||
		!strings.Contains(hits[0]["snippet"].(string), "Audimax") {
		t.Errorf("block: %v", hits)
	}
	v = e.ok(tools.ToolSearch, `{"query":"90 min","courseId":12,"kinds":["course"]}`)
	if hits := items(v, "hits"); len(hits) != 1 || hits[0]["name"] != "Prüfungsform" {
		t.Errorf("custom field: %v", hits)
	}
	v = e.ok(tools.ToolSearch, `{"query":"Monday","courseId":12,"kinds":["course"]}`)
	if hits := items(v, "hits"); len(hits) != 1 || hits[0]["name"] != "Course summary" {
		t.Errorf("summary: %v", hits)
	}
}
