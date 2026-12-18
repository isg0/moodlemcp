// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// The limits of a download that only plans name their fields in
// camelCase, as every other key of the answer.
func TestDownloadLimitsAreCamelCase(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{DownloadLimits: tools.DownloadLimits{Files: 1}})
	v := download(t, e, ``)
	lim, _ := v["limits"].(map[string]any)
	for _, k := range []string{"fileBytes", "files", "totalBytes"} {
		if _, ok := lim[k]; !ok {
			t.Errorf("limits lack %s: %v", k, lim)
		}
	}
}

// A dry run over many files stays short: a capped list of files and
// links, with the counts of what it left out.
func TestDownloadDryRunStaysCompact(t *testing.T) {
	t.Parallel()
	e, _ := dlEnv(t, tools.Options{})
	e.f.Lock(func() {
		var mods []map[string]any
		for i := range int64(60) {
			mods = append(mods, dlModule(e.f, 900+i, "Datei "+itoa(i), "resource", 1900+i,
				dlFile{ctx: 1900 + i, path: "/", name: "f" + itoa(i) + ".pdf", data: "x"}),
				map[string]any{"id": 2000 + i, "name": "Link " + itoa(i), "instance": 2000 + i, "modname": "url",
					"contents": []map[string]any{{"type": "url", "filename": "L", "filepath": "", "filesize": 0,
						"fileurl": "https://video.example/watch?v=" + itoa(i)}}})
		}
		e.f.Contents[dlCourse] = append(e.f.Contents[dlCourse], map[string]any{"id": 39, "name": "Many", "section": 9, "modules": mods})
	})
	v := download(t, e, `,"dryRun":true`)
	files, links := len(v["files"].([]any)), len(v["links"].([]any))
	if files > 30 || links > 20 {
		t.Errorf("a concise dry run lists %d files and %d links", files, links)
	}
	if v["filesOmitted"].(float64) < 30 || v["linksOmitted"].(float64) < 40 {
		t.Errorf("omitted counts: %v %v", v["filesOmitted"], v["linksOmitted"])
	}
	if n := obj(v["totals"])["new"].(float64); n < 60 {
		t.Errorf("totals: %v", v["totals"])
	}
	full := download(t, e, `,"dryRun":true,"detail":"full"`)
	if len(full["files"].([]any)) <= files || len(full["links"].([]any)) <= links {
		t.Error("detail full lists no more than concise")
	}
}

// A slash in a Moodle name stays visible; a file without an extension
// gets the one of its MIME type.
func TestDownloadNamesKeepSlashAndGetExtension(t *testing.T) {
	t.Parallel()
	e, root := dlEnv(t, tools.Options{})
	e.f.Lock(func() {
		e.f.Contents[dlCourse] = append(e.f.Contents[dlCourse], map[string]any{"id": 38, "name": "Tipps / Tools", "section": 8,
			"modules": []map[string]any{dlModule(e.f, 880, "Skript WiSe 2026/27", "folder", 1880,
				dlFile{ctx: 1880, path: "/", name: "Skript", data: "%PDF-1.4"})}})
	})
	download(t, e, ``)
	p := filepath.Join(root, "downloads", "DB", "08 Tipps - Tools", "Skript WiSe 2026-27", "Skript.pdf")
	if _, err := os.Stat(p); err != nil {
		t.Errorf("the file is not at %s: %v", p, err)
	}
}

// The generic call removes a participant's address inside free text
// too; another address stays (it may be an example).
func TestCallReadOnlyRemovesAddressesInText(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.Participants[testmoodle.CourseAlgo] = append(e.f.Participants[testmoodle.CourseAlgo],
			map[string]any{"id": 9, "fullname": "Tutor Name", "email": "tutor.name@uni.example"})
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{{"id": 70, "name": "Kontakt", "section": 0,
			"summary": `<p>Fragen an <a href="mailto:tutor.name@uni.example">tutor.name@uni.example</a> oder Name (other.person@mail.uni.example).</p>`,
			"modules": []map[string]any{}}}
	})
	v := e.ok(tools.ToolCallReadOnly, `{"function":"core_course_get_contents","arguments":{"courseid":12}}`)
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "tutor.name@uni.example") || !strings.Contains(string(raw), "other.person@mail.uni.example") {
		t.Errorf("want the participant's address gone, the other kept: %s", raw)
	}
	if !strings.Contains(string(raw), "Fragen an") {
		t.Errorf("the text went: %s", raw)
	}
}

// Meeting passcodes leave every answer, unless the user asks for them
// with includePasscode.
func TestMeetingPasscodes(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.f.Lock(func() {
		e.f.ByCourses["mod_url_get_urls_by_courses"] = []map[string]any{{"id": 52, "coursemodule": 520, "course": testmoodle.CourseDB,
			"name": "Sprechstunde", "intro": "<p>Kenncode: 482913</p>", "externalurl": "https://meet.example/j/123?pwd=abcDEF123&key=leaky"}}
		e.f.Recordings[91] = []map[string]any{{"playback": `<a href="https://bbb.example.org/playback/abc?meetingId=1&amp;pwd=zz9911">Play</a>`,
			"recording": "Lecture 1", "date": float64(testmoodle.LastWeek) * 1000}}
	})
	for _, tc := range []struct{ tool, args, code string }{
		{tools.ToolResources, `{"kinds":["url"]}`, "abcDEF123"},
		{tools.ToolResources, `{"kinds":["url"]}`, "482913"},
		{tools.ToolRecordings, `{}`, "zz9911"},
	} {
		v := e.ok(tc.tool, tc.args)
		raw, _ := json.Marshal(v)
		if strings.Contains(string(raw), tc.code) {
			t.Errorf("%s: the passcode %s by default: %s", tc.tool, tc.code, raw)
		}
		v = e.ok(tc.tool, strings.TrimSuffix(tc.args, "}")+sep(tc.args)+`"includePasscode":true}`)
		raw, _ = json.Marshal(v)
		if !strings.Contains(string(raw), tc.code) || strings.Contains(string(raw), "leaky") {
			t.Errorf("%s with includePasscode: %s", tc.tool, raw)
		}
	}
	// Other tools never keep it.
	v := e.ok(tools.ToolCallReadOnly, `{"function":"mod_url_get_urls_by_courses","arguments":{"courseids":[13]}}`)
	if raw, _ := json.Marshal(v); strings.Contains(string(raw), "abcDEF123") {
		t.Errorf("the generic call kept the passcode: %s", raw)
	}
}

func sep(args string) string {
	if args == "{}" {
		return ""
	}
	return ","
}

var minuteZoned = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d(Z|[+-]\d\d:\d\d)$`)

// Graph answers give deadlines as times in the user's zone, say what an
// empty answer means, and the schema says alias needs lang.
func TestGraphTimesNotesAndSchema(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	s := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if s["timezone"] == nil {
		t.Errorf("the sync names no zone: %v", s)
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"practice","courseId":13}`)
	if q["timezone"] != s["timezone"] {
		t.Errorf("query zone %v, sync zone %v", q["timezone"], s["timezone"])
	}
	for _, d := range list(obj(q["practice"])["deadlines"]) {
		if due, _ := obj(d)["due"].(string); !minuteZoned.MatchString(due) {
			t.Errorf("deadline due %v", obj(d)["due"])
		}
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"overlap"}`)
	if len(list(q["overlap"])) != 0 || q["note"] == nil {
		t.Errorf("an empty overlap without a note: %v", q)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"nichtsdergleichen"}`)
	if q["note"] == nil {
		t.Errorf("an empty search without a note: %v", q)
	}
	graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	notes, _ := filepath.Glob(filepath.Join(root, "graph", "export", "obsidian", "deadline", "*.md"))
	for _, n := range notes {
		b, _ := os.ReadFile(n) //nolint:gosec // the test's own temporary folder
		if !strings.Contains(string(b), "due: \"") {
			t.Errorf("deadline note without due:\n%s", b)
		}
	}
	tl, _ := e.reg.Lookup(tools.ToolGraphWrite)
	raw, _ := json.Marshal(tl.InputSchema)
	if !strings.Contains(string(raw), "required for alias") {
		t.Errorf("the schema does not say alias needs lang: %s", raw)
	}
	// An alias that would take another topic's name is refused.
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Relationenmodell"},
		{"op":"alias","term":"Normalformen","topic":"topic:relationenmodell","lang":"de"}]}`)
	res := list(w["results"])
	if obj(res[1])["ok"] != false || !strings.Contains(obj(res[1])["error"].(string), "same_topic_as") {
		t.Errorf("alias hijack: %v", w)
	}
}
