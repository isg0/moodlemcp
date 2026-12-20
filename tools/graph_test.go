// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// graphEnv is a registry with a data folder on a fake of the given
// line, its course DB seeded for the graph.
func graphEnv(t *testing.T, line testmoodle.Line) (*env, string) {
	t.Helper()
	f := testmoodle.NewLine(t, line)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(root, 0o750); err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := tools.New(mc, tools.Options{DataDir: root, Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, f: f, reg: reg, sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, pol: &recPolicy{}}
	seedGraph(f, true)
	return e, root
}

// graphFile is a Markdown file of a resource in the graph course.
func graphFile(f *testmoodle.Fake, ctx int64, name, data string, modified int64) map[string]any {
	p := "/" + itoa(ctx) + "/mod_resource/content/1/" + name
	f.Files[p] = testmoodle.File{MIME: "text/markdown", Data: []byte(data)}
	return map[string]any{"type": "file", "filename": name, "filepath": "/", "filesize": len(data),
		"fileurl":  f.URL() + testmoodle.FileScript + (&url.URL{Path: p}).EscapedPath() + "?forcedownload=1",
		"mimetype": "text/markdown", "timemodified": modified}
}

// seedGraph fills course DB: a section on relational algebra with slides
// (headings), an exercise sheet, an assignment due soon and a sentence
// about the exam; with sheet false the sheet is gone from Moodle.
func seedGraph(f *testmoodle.Fake, sheet bool) {
	f.Lock(func() {
		if f.Files == nil {
			f.Files = map[string]testmoodle.File{}
		}
		mods := []map[string]any{
			{"id": 901, "name": "Folien Relationale Algebra", "instance": 901, "modname": "resource", "contextid": 911,
				"url":      f.URL() + "/mod/resource/view.php?id=901",
				"contents": []map[string]any{graphFile(f, 911, "folien.md", "# Relationale Algebra\n\ntext\n\n## Selektion\n\nmore\n\n## Verbund\n\nend\n", testmoodle.LastWeek)}},
			{"id": 601, "name": "DB sheet", "instance": 63, "modname": "assign", "contextid": 807},
			{"id": 903, "name": "Hinweis", "instance": 903, "modname": "label", "description": "<p>Hilfsmittel in der Klausur: ein handbeschriebenes Blatt.</p>"},
		}
		if sheet {
			mods = append(mods, map[string]any{"id": 902, "name": "Übungsblatt 1", "instance": 902, "modname": "resource", "contextid": 912,
				"contents": []map[string]any{graphFile(f, 912, "blatt1.md", "# Aufgabe 1: Selektion\n\nx\n\n# Aufgabe 2: Normalformen\n\ny\n", testmoodle.LastWeek)}})
		}
		f.Contents[testmoodle.CourseDB] = []map[string]any{
			{"id": 40, "name": "General", "section": 0, "summary": "<p>Die Klausur dauert 90 Minuten. Zulassung: 50 % der Übungspunkte.</p>",
				"modules": []map[string]any{}},
			{"id": 41, "name": "Woche 1: Relationale Algebra", "section": 1, "modules": mods},
			{"id": 42, "name": "Woche 2: Datenbanken", "section": 2, "modules": []map[string]any{}},
		}
		f.Assignments[testmoodle.CourseDB][0]["duedate"] = testmoodle.DueSoon
	})
}

// graphCall runs a graph tool and decodes its answer.
func graphCall(t *testing.T, e *env, name, args string) map[string]any {
	t.Helper()
	a := e.call(name, args, tools.Confirm{})
	if a.Err != "" {
		t.Fatalf("%s %s: %s", name, args, a.Err)
	}
	var v map[string]any
	if err := json.Unmarshal(a.Value, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGraphToolsOnlyWithDataFolder(t *testing.T) {
	t.Parallel()
	for _, tl := range newEnv(t).reg.Tools() {
		if tl.Group == tools.GroupGraph {
			t.Errorf("%s without a data folder", tl.Name)
		}
	}
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	var names []string
	for _, tl := range e.reg.Tools() {
		if tl.Group != tools.GroupGraph {
			continue
		}
		names = append(names, tl.Name)
		if tl.Annotations.Destructive {
			t.Errorf("%s is marked destructive", tl.Name)
		}
		if (tl.Name == tools.ToolGraphQuery) != tl.Annotations.ReadOnly {
			t.Errorf("%s read-only %v", tl.Name, tl.Annotations.ReadOnly)
		}
	}
	slices.Sort(names)
	want := []string{tools.ToolGraphExport, tools.ToolGraphQuery, tools.ToolGraphSync, tools.ToolGraphWrite}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("graph tools %v, want %v", names, want)
	}
}

// The graph tools' share of the tool list (they are not in the default
// list, which has no data folder). Measured 2026-12-15: 4 259 bytes;
// task types and tasks (moodle_graph_write ops task_type and task,
// moodle_graph_query ask task_types, 2026-12-18) brought them to 4 631;
// detail on moodle_graph_query (2026-12-18), paid for by shorter
// descriptions, leaves them at 4 701; op figure on moodle_graph_write
// (2026-12-19), paid for by shorter descriptions, at 4 680; search in
// courseId and courseIds (2026-12-19), paid for the same way, at 4 677;
// a figure's text called plain text (2026-12-19) at 4 679; the cap is
// 2% above 4 631.
func TestGraphToolListSize(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	n := 0
	for _, tl := range e.reg.Allowed(&tools.StaticPolicy{}) {
		if tl.Group == tools.GroupGraph {
			raw, _ := json.Marshal(map[string]any{"name": tl.Name, "description": tl.Description, "inputSchema": tl.InputSchema})
			n += len(raw)
		}
	}
	const graphCap = 4_631 * 102 / 100
	if n > graphCap {
		t.Errorf("graph tools: %d bytes, cap %d", n, graphCap)
	}
	t.Logf("graph tools %d bytes", n)
}

func TestGraphSyncQueryBothLines(t *testing.T) {
	t.Parallel()
	for _, line := range testmoodle.Lines() {
		t.Run(line.Name, func(t *testing.T) {
			t.Parallel()
			e, root := graphEnv(t, line)
			v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
			if v["file"] != "graph/moodle.db" || obj(v["counts"])["added"].(float64) == 0 {
				t.Fatalf("sync: %v", v)
			}
			if o := obj(v["outlines"]); o["read"].(float64) != 2 {
				t.Errorf("outlines: %v", o)
			}
			st, err := os.Stat(filepath.Join(root, "graph", "moodle.db"))
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
				t.Errorf("graph file mode %v", st.Mode().Perm())
			}
			// Topics of the course: from the section names and headings.
			q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"topics","courseId":13}`)
			var ids []string
			for _, it := range list(q["topics"]) {
				ids = append(ids, obj(it)["id"].(string))
			}
			for _, want := range []string{"topic:relationale algebra", "topic:selektion", "topic:datenbanken", "topic:normalformen"} {
				if !slices.Contains(ids, want) {
					t.Errorf("topics %v lack %s", ids, want)
				}
			}
			// Material per topic, by an English name (the alias list).
			q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"material","topic":"Normalization"}`)
			if obj(obj(q["material"])["topic"])["id"] != "topic:normalformen" || len(list(obj(q["material"])["material"])) == 0 {
				t.Errorf("material: %v", q)
			}
			// What to practice: the exam rules, the deadline, the sheet's topics.
			q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"practice","courseId":13}`)
			p := obj(q["practice"])
			if len(list(p["rules"])) < 2 || len(list(p["deadlines"])) != 1 || len(list(p["topics"])) == 0 {
				t.Errorf("practice: %v", p)
			}
			for _, r := range list(p["rules"]) {
				if l := obj(r)["label"].(string); len([]rune(l)) > 240 {
					t.Errorf("a rule of %d runes", len([]rune(l)))
				}
			}
			q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"verbund"}`)
			if len(list(q["hits"])) == 0 {
				t.Errorf("search: %v", q)
			}
			q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"stats"}`)
			if obj(obj(q["stats"])["nodes"])["course"].(float64) != 1 {
				t.Errorf("stats: %v", q)
			}
			// No file text in the graph file: only names and headings.
			raw, _ := os.ReadFile(filepath.Join(root, "graph", "moodle.db")) //nolint:gosec // the test's own temporary folder
			if strings.Contains(string(raw), "more\n") || strings.Contains(string(raw), "handbeschriebenes Blatt.</p>") {
				t.Error("the graph file holds a file's text or HTML")
			}
		})
	}
}

func TestGraphSyncMarksStaleAndKeepsAgentLinks(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[
		{"op":"topic","label":"Relationenmodell"},
		{"op":"link","from":"topic:relationenmodell","to":"topic:relationale algebra","kind":"prerequisite_of","confidence":0.9,"reason":"slides 3"},
		{"op":"link","from":"cm:902","to":"topic:relationenmodell","kind":"covers"},
		{"op":"link","from":"topic:selektion","to":"topic:selektion","kind":"same_topic_as"},
		{"op":"alias","term":"relational model","topic":"topic:relationenmodell","lang":"en"}]}`)
	res := list(w["results"])
	if len(res) != 5 || obj(res[0])["ok"] != true || obj(res[1])["ok"] != true || obj(res[3])["ok"] != false || obj(res[3])["error"] == "" {
		t.Fatalf("write: %v", w)
	}
	// The sheet is gone from Moodle.
	seedGraph(e.f, false)
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if obj(v["counts"])["stale"].(float64) == 0 {
		t.Fatalf("second sync marked nothing stale: %v", v)
	}
	n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"cm:902"}`)
	if obj(n["node"])["stale"] != true {
		t.Errorf("the gone sheet: %v", n)
	}
	m := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"material","topic":"relational model"}`)
	mat := obj(m["material"])
	if len(list(mat["prerequisites"])) != 0 || obj(mat["topic"])["source"] != "agent" {
		t.Errorf("the agent's topic: %v", m)
	}
	m = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"material","topic":"topic:relationale algebra"}`)
	if pre := list(obj(m["material"])["prerequisites"]); len(pre) != 1 {
		t.Errorf("the agent's prerequisite did not survive: %v", m)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"material","topic":"nichts dergleichen"}`, "no topic")
	e.fails(tools.ToolGraphQuery, `{"ask":"topics"}`, "courseId")
	e.fails(tools.ToolGraphQuery, `{"ask":"node"}`, "id")
	e.fails(tools.ToolGraphQuery, `{"ask":"search"}`, "text")
	e.fails(tools.ToolGraphQuery, `{"ask":"node","id":"nope"}`, "no node")
}

func TestGraphOverlapAcrossCourses(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	e.f.Lock(func() {
		e.f.Contents[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 50, "name": "Lecture 2: Relational Algebra", "section": 1, "modules": []map[string]any{}},
		}
	})
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all"}`)
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"overlap"}`)
	over := list(q["overlap"])
	if len(over) == 0 || obj(obj(over[0])["topic"])["id"] != "topic:relationale algebra" {
		t.Fatalf("overlap: %v", q)
	}
	// Search in one course, in both, and in all: only the asked courses'
	// nodes (and the topics they cover).
	courses := func(q map[string]any) map[float64]bool {
		m := map[float64]bool{}
		for _, h := range list(q["hits"]) {
			c, _ := obj(h)["courseId"].(float64) // a topic: none
			m[c] = true
		}
		return m
	}
	algo, db := float64(testmoodle.CourseAlgo), float64(testmoodle.CourseDB)
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"relational algebra"}`)
	if c := courses(q); !c[algo] || !c[db] {
		t.Fatalf("search in all courses: %v", q)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"relational algebra","courseId":`+itoa(testmoodle.CourseAlgo)+`}`)
	if c := courses(q); !c[algo] || c[db] {
		t.Errorf("search in one course: %v", q)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"relational algebra","courseIds":[`+itoa(testmoodle.CourseAlgo)+`,`+
		itoa(testmoodle.CourseDB)+`]}`)
	if c := courses(q); !c[algo] || !c[db] {
		t.Errorf("search in two courses: %v", q)
	}
	// A policy limited to one course sees no overlap with another.
	e.pol.Courses = []int64{testmoodle.CourseDB}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"overlap"}`)
	if len(list(q["overlap"])) != 0 {
		t.Errorf("overlap beyond the policy's courses: %v", q)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"topics","courseId":`+itoa(testmoodle.CourseAlgo)+`}`, "")
}

func TestGraphExport(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	v := graphCall(t, e, tools.ToolGraphExport, `{}`)
	if v["folder"] != "graph/export" {
		t.Fatalf("export: %v", v)
	}
	dir := filepath.Join(root, "graph", "export")
	for _, f := range []string{"moodle.graphml", "moodle.cytoscape.json", "moodle-mermaid.md", "obsidian/course/Databases.md"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// A note the user edited stays; the next export says so.
	note := filepath.Join(dir, "obsidian", "course", "Databases.md")
	if err := os.WriteFile(note, []byte("my own notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	v = graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	if kept := list(v["kept"]); len(kept) != 1 || !strings.HasSuffix(kept[0].(string), "course/Databases.md") {
		t.Errorf("kept: %v", v)
	}
	if b, _ := os.ReadFile(note); string(b) != "my own notes" { //nolint:gosec // the test's own temporary folder
		t.Error("the export overwrote the user's note")
	}
	// A node that went stale: its note goes on the next export (it was
	// moodlemcp's own and unchanged).
	seedGraph(e.f, false)
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	v = graphCall(t, e, tools.ToolGraphExport, `{"formats":["obsidian"]}`)
	if v["removed"].(float64) < 1 {
		t.Errorf("no note removed: %v", v)
	}
	if _, err := os.Stat(filepath.Join(dir, "obsidian", "activity", "Übungsblatt 1.md")); err == nil {
		t.Error("the stale sheet's note stayed")
	}
	v = graphCall(t, e, tools.ToolGraphExport, `{"formats":["graphml"],"courseId":13,"includeStale":true}`)
	if v["nodes"].(float64) == 0 {
		t.Errorf("course export: %v", v)
	}
}

func TestGraphRefusesSymlinkedFile(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need rights on Windows")
	}
	e, root := graphEnv(t, testmoodle.DefaultLine())
	if err := os.Mkdir(filepath.Join(root, "graph"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere.db"), filepath.Join(root, "graph", "moodle.db")); err != nil {
		t.Fatal(err)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"stats"}`, "symbolic link")
}

func TestGraphSyncGoneAndFailedReads(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	// The quizzes cannot be read: the deadlines stay as they were.
	e.f.Lock(func() { e.f.Missing[moodle.FnQuizzes] = true })
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if len(list(v["errors"])) == 0 {
		t.Errorf("a failed read is not named: %v", v)
	}
	n := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"deadline:assign:601"}`)
	if obj(n["node"])["stale"] == true {
		t.Errorf("a deadline went stale when the dates could not be read: %v", n)
	}
	e.f.Lock(func() { delete(e.f.Missing, moodle.FnQuizzes) })
	// Nor do they when the assignments cannot be read.
	e.f.Lock(func() { e.f.Missing[moodle.FnAssignments] = true })
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if !strings.Contains(fmt.Sprint(v["errors"]), "assignments") {
		t.Errorf("the failed assignments read is not named: %v", v["errors"])
	}
	n = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"deadline:assign:601"}`)
	if obj(n["node"])["stale"] == true {
		t.Errorf("a deadline went stale when the assignments could not be read: %v", n)
	}
	e.f.Lock(func() { delete(e.f.Missing, moodle.FnAssignments) })
	// The user left course DB: a sync of every course marks it gone.
	e.f.Lock(func() {
		e.f.Courses = slices.DeleteFunc(e.f.Courses, func(c map[string]any) bool { return c["id"] == testmoodle.CourseDB })
	})
	v = graphCall(t, e, tools.ToolGraphSync, `{"term":"all","outlines":false}`)
	gone := false
	for _, c := range list(v["courses"]) {
		gone = gone || obj(c)["gone"] == true && obj(c)["courseId"].(float64) == testmoodle.CourseDB
	}
	if !gone {
		t.Fatalf("the left course is not gone: %v", v)
	}
	n = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"course:13"}`)
	if obj(n["node"])["stale"] != true {
		t.Errorf("the left course: %v", n)
	}
}

func TestGraphNoDataFolderAndBadFile(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	if err := os.Mkdir(filepath.Join(root, "graph"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "graph", "moodle.db"), []byte("this is not a database, but long enough to look like one....."+
		strings.Repeat("x", 200)), 0o600); err != nil {
		t.Fatal(err)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"stats"}`, "could not be opened")
	e2, root2 := graphEnv(t, testmoodle.DefaultLine())
	if err := os.Rename(root2, root2+".gone"); err != nil {
		t.Fatal(err)
	}
	e2.fails(tools.ToolGraphQuery, `{"ask":"stats"}`, "data folder")
	e2.fails(tools.ToolGraphSync, `{"courseId":13}`, "data folder")
}

// seedGraphEdges fills course Algo with what a sync must take apart: a
// hidden section, a URL activity, and files it cannot read (of another
// site, too large, missing, broken) next to one with a deep heading.
func seedGraphEdges(f *testmoodle.Fake) {
	f.Lock(func() {
		ok := graphFile(f, 921, "notes.md", "# Graphen\n\n### Tiefe Ebene\n\nx\n", testmoodle.LastWeek)
		broken := graphFile(f, 922, "broken.docx", "not a docx at all", testmoodle.LastWeek)
		missing := graphFile(f, 923, "missing.md", "# Weg", testmoodle.LastWeek)
		delete(f.Files, "/923/mod_resource/content/1/missing.md")
		large := graphFile(f, 924, "large.md", "# Gross", testmoodle.LastWeek)
		large["filesize"] = 50 << 20
		other := graphFile(f, 925, "other.md", "# Anders", testmoodle.LastWeek)
		other["fileurl"] = "https://elsewhere.example/webservice/pluginfile.php/925/x/other.md"
		hidden := false
		f.Contents[testmoodle.CourseAlgo] = []map[string]any{
			{"id": 60, "name": "Kapitel 1: Graphen", "section": 1, "modules": []map[string]any{
				{"id": 931, "name": "Material", "instance": 931, "modname": "folder", "contextid": 921,
					"contents": []map[string]any{ok, broken, missing, large, other}},
				{"id": 932, "name": "Video", "instance": 932, "modname": "url", "contents": []map[string]any{{"type": "url",
					"filename": "Video", "filepath": "", "filesize": 0, "fileurl": "https://video.example/watch?v=1"}}},
			}},
			{"id": 61, "name": "Verborgen", "section": 2, "uservisible": hidden, "modules": []map[string]any{}},
		}
	})
}

func TestGraphSyncSkipsWhatItCannotRead(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	seedGraphEdges(e.f)
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":`+itoa(testmoodle.CourseAlgo)+`}`)
	o := obj(v["outlines"])
	if o["read"].(float64) != 1 || o["failed"].(float64) != 3 {
		t.Errorf("outlines: %v", o)
	}
	if len(list(v["errors"])) != 2 {
		t.Errorf("errors: %v", v["errors"])
	}
	q := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Verborgen"}`)
	if len(list(q["hits"])) != 0 {
		t.Errorf("a hidden section: %v", q)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"search","text":"Tiefe Ebene"}`)
	if len(list(q["hits"])) != 0 {
		t.Errorf("a level-3 heading: %v", q)
	}
	q = graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"cm:932"}`)
	if g := list(q["links"]); obj(q["node"])["kind"] != "activity" || len(g) != 1 || obj(g[0])["total"] != float64(1) ||
		len(list(obj(g[0])["links"])) != 1 {
		t.Errorf("a URL activity: %v", q)
	}
	// A course the user is not in; contents Moodle does not answer.
	e.fails(tools.ToolGraphSync, `{"courseId":999}`, "")
	e.f.Lock(func() { e.f.Missing[moodle.FnContents] = true })
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if len(list(v["errors"])) == 0 || len(list(v["courses"])) != 0 {
		t.Errorf("contents not read: %v", v)
	}
}

func TestGraphQueryAndWriteEdges(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	e.fails(tools.ToolGraphQuery, `{"ask":"material","topic":"topic:none"}`, "no topic")
	e.fails(tools.ToolGraphQuery, `{"ask":"material"}`, "needs topic")
	e.pol.Courses = []int64{testmoodle.CourseAlgo}
	w := graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Spektralsatz"},
		{"op":"link","from":"cm:902","to":"topic:spektralsatz","kind":"covers"},
		{"op":"unlink","from":"topic:spektralsatz","to":"nope","kind":"covers"}]}`)
	res := list(w["results"])
	if obj(res[1])["ok"] != false || !strings.Contains(obj(res[1])["error"].(string), "no node") || obj(res[2])["ok"] != false {
		t.Errorf("a link into a course out of scope: %v", w)
	}
	e.fails(tools.ToolGraphExport, `{"courseId":13}`, "")
	n := e.call(tools.ToolGraphQuery, `{"ask":"node","id":"cm:902"}`, tools.Confirm{})
	if !strings.Contains(n.Err, "no node") {
		t.Errorf("a node out of scope: %v", n.Err)
	}
}

func TestGraphExportKeepsWhatItCannotWrite(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	dir := filepath.Join(root, "graph", "export")
	if err := os.MkdirAll(filepath.Join(dir, "moodle.graphml"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".moodlemcp-export.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	v := graphCall(t, e, tools.ToolGraphExport, `{"formats":["graphml","cytoscape"]}`)
	if kept := list(v["kept"]); len(kept) != 1 || kept[0] != "moodle.graphml" || v["note"] == nil || v["written"].(float64) != 1 {
		t.Errorf("export: %v", v)
	}
}

func TestGraphFolderProblems(t *testing.T) {
	t.Parallel()
	e, root := graphEnv(t, testmoodle.DefaultLine())
	if err := os.WriteFile(filepath.Join(root, "graph"), []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.fails(tools.ToolGraphQuery, `{"ask":"stats"}`, "symbolic link or not a plain file")
	if runtime.GOOS == "windows" {
		return
	}
	f := testmoodle.New(t)
	odd := filepath.Join(t.TempDir(), "da?ta")
	if err := os.Mkdir(odd, 0o750); err != nil {
		t.Fatal(err)
	}
	site, _ := moodle.ParseSite(f.URL(), true)
	reg, err := tools.New(moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }})),
		tools.Options{DataDir: odd})
	if err != nil {
		t.Fatal(err)
	}
	e2 := &env{t: t, f: f, reg: reg, sess: &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, pol: &recPolicy{}}
	e2.fails(tools.ToolGraphQuery, `{"ask":"stats"}`, "SQLite")
}

// A quiz the user can open gets its closing time as a deadline linked to
// its activity, as an assignment's due date does, so "what is due" in
// the graph covers quizzes; a quiz the user cannot open gets none.
func TestGraphSyncQuizCloseIsADeadline(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":12,"outlines":false}`)
	if a := e.call(tools.ToolGraphQuery, `{"ask":"node","id":"deadline:quiz:505"}`, tools.Confirm{}); a.Err == "" {
		t.Errorf("a quiz the user cannot open has a deadline: %s", a.Value)
	}
	e.f.Lock(func() { e.f.Contents[testmoodle.CourseAlgo][1]["modules"].([]map[string]any)[1]["uservisible"] = true })
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":12,"outlines":false}`)
	n := obj(graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"deadline:quiz:505"}`)["node"])
	if n["kind"] != "deadline" || n["label"] != "Due: Quiz 1" || n["stale"] == true {
		t.Errorf("quiz deadline: %v", n)
	}
	if want := time.Unix(testmoodle.Now+12*86400, 0).UTC().Format("2006-01-02T15:04Z"); n["due"] != want {
		t.Errorf("quiz deadline at %v, want its closing time %s", n["due"], want)
	}
	// The quiz's own node links to the deadline, with the time too.
	m := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"node","id":"cm:505"}`)
	linked := false
	for _, g := range list(m["links"]) {
		for _, l := range list(obj(g)["links"]) {
			if ln := obj(obj(l)["node"]); ln["id"] == "deadline:quiz:505" {
				linked = ln["due"] == n["due"]
			}
		}
	}
	if !linked {
		t.Errorf("the quiz does not link to its deadline with the time: %v", m["links"])
	}
}

// A sync reads at most 30 files for their outline: the rest are counted
// as left for later and the answer says so, and the next sync reads
// them. One call never fetches an unbounded number of files.
func TestGraphSyncLeavesOutlinesOverTheCapForLater(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	for i := range 32 {
		name := fmt.Sprintf("notes-%02d.md", i)
		e.f.AddFile(testmoodle.CourseDB, int64(7000+i), name, "text/markdown", []byte("# Topic "+strconv.Itoa(i)+"\n\ntext\n"))
	}
	v := graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	ol := obj(v["outlines"])
	later, _ := ol["later"].(float64)
	if ol["read"] != float64(30) || later < 2 || !strings.Contains(fmt.Sprint(v["note"]), "left for the next sync (30 files a call)") {
		t.Fatalf("first sync: outlines %v, note %v", ol, v["note"])
	}
	v = graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	if ol := obj(v["outlines"]); ol["later"] != float64(0) || ol["read"] != later || v["note"] != nil {
		t.Errorf("second sync: outlines %v, note %v (left before: %v)", ol, v["note"], later)
	}
}

// An agent can take back a link it made: unlink removes it, the material
// no longer lists it, and a second unlink removes nothing, so a wrong
// guess never stays in the graph for good.
func TestGraphUnlinkTakesBackALink(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	link := `"from":"topic:relationenmodell","to":"topic:relationale algebra","kind":"prerequisite_of"`
	graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Relationenmodell"},{"op":"link",`+link+`}]}`)
	pre := func() int {
		m := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"material","topic":"topic:relationale algebra"}`)
		return len(list(obj(m["material"])["prerequisites"]))
	}
	if pre() != 1 {
		t.Fatal("the link was not made")
	}
	if r := writeFigure(t, e, map[string]any{"op": "unlink", "from": "topic:relationenmodell", "to": "topic:relationale algebra", "kind": "prerequisite_of"}); r["ok"] != true || r["removed"] != true {
		t.Errorf("unlink: %v", r)
	}
	if pre() != 0 {
		t.Error("the link is still listed after unlink")
	}
	if r := writeFigure(t, e, map[string]any{"op": "unlink", "from": "topic:relationenmodell", "to": "topic:relationale algebra", "kind": "prerequisite_of"}); r["removed"] == true {
		t.Errorf("a second unlink removed something: %v", r)
	}
}

// Topics and practice for a course the graph does not know yet answer
// empty with the note to sync first, not an error and not silence, so
// the agent knows what to do next.
func TestGraphTopicsOfAnUnsyncedCourseSayToSync(t *testing.T) {
	t.Parallel()
	e, _ := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	for _, ask := range []string{"topics", "practice"} {
		v := graphCall(t, e, tools.ToolGraphQuery, `{"ask":"`+ask+`","courseId":12}`)
		if !strings.Contains(fmt.Sprint(v["note"]), "run moodle_graph_sync first") {
			t.Errorf("%s: note %v", ask, v["note"])
		}
	}
}

// An export folder that cannot be written (read-only) fails the export
// with the disk's reason and leaves the earlier files as they were: the
// answer never claims an export that did not land.
func TestGraphExportIntoAReadOnlyFolderFails(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions do not hold on Windows or for root")
	}
	e, root := graphEnv(t, testmoodle.DefaultLine())
	graphCall(t, e, tools.ToolGraphSync, `{"courseId":13}`)
	graphCall(t, e, tools.ToolGraphExport, `{"formats":["graphml"]}`)
	// The graph changes, so the next export has a new graphml to write.
	graphCall(t, e, tools.ToolGraphWrite, `{"changes":[{"op":"topic","label":"Normalformen"}]}`)
	dir := filepath.Join(root, "graph", "export")
	before, err := os.ReadFile(filepath.Join(dir, "moodle.graphml")) //nolint:gosec // the test's own temporary folder
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // the test's own temporary folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // let the temporary folder be removed
	e.fails(tools.ToolGraphExport, `{"formats":["graphml"]}`, "the export manifest could not be written")
	if after, err := os.ReadFile(filepath.Join(dir, "moodle.graphml")); err != nil || !bytes.Equal(after, before) { //nolint:gosec // the test's own temporary folder
		t.Errorf("the earlier export changed: %v", err)
	}
}

// A graph folder that cannot be written (read-only, before the first
// sync) fails the graph tools with the fixed text on the graph file,
// before anything is read from Moodle.
func TestGraphInAReadOnlyFolderFails(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("folder permissions do not hold on Windows or for root")
	}
	e, root := graphEnv(t, testmoodle.DefaultLine())
	dir := filepath.Join(root, "graph")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // let the temporary folder be removed
	before := e.f.Count(moodle.FnContents)
	e.fails(tools.ToolGraphSync, `{"courseId":13}`, "the graph file could not be opened")
	if e.f.Count(moodle.FnContents) != before {
		t.Error("the sync read Moodle without a graph file to write")
	}
}
