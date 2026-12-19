// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/isg0/moodlemcp/datadir"
	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/graph"
	"github.com/isg0/moodlemcp/moodle"
)

// The course knowledge graph: one SQLite file in the data folder
// (<data>/graph/moodle.db, 0600), filled from Moodle only when asked
// (moodle_graph_sync), extended by the agent (moodle_graph_write), read
// by moodle_graph_query and written out for the user's own tools by
// moodle_graph_export. Group graph; registered only with a data folder,
// which the binary sets over stdio only.

// Graph tool names.
const (
	ToolGraphSync   = "moodle_graph_sync"
	ToolGraphQuery  = "moodle_graph_query"
	ToolGraphWrite  = "moodle_graph_write"
	ToolGraphExport = "moodle_graph_export"
)

// Where the graph lives in the data folder.
const (
	// GraphFolder is the graph's folder in the data folder.
	GraphFolder = "graph"
	// GraphFileName is the SQLite file in it.
	GraphFileName = "moodle.db"
	// graphPath is the file as answers name it (relative to the data
	// folder).
	graphPath = GraphFolder + "/" + GraphFileName
	// maxGraphOutlines caps the files a sync reads for their outline (the
	// rest keep their headings and follow on the next sync).
	maxGraphOutlines = 30
	// maxGraphHeadings caps the headings kept of one file (levels 1 and 2).
	maxGraphHeadings = 60
	// maxGraphRules caps the exam-rule sentences of one course.
	maxGraphRules = 20
)

// Errors of the graph tools (fixed texts).
var (
	errGraphLink = inputError("the graph folder or file is a symbolic link or not a plain file; moodlemcp never follows one in the data folder")
	errGraphOpen = inputError("the graph file could not be opened; it may belong to another program or be damaged (move it away to start a new one)")
)

// graphNorm folds a name the way moodle_search does (lower case, marks
// dropped, umlauts written out) into words joined by one space: the key
// topics are matched by.
func graphNorm(s string) string {
	return strings.Join(strings.FieldsFunc(foldSearch(s, true).s, func(r rune) bool { return !isWordRune(r) }), " ")
}

// openGraph opens the graph file, making the folder and an empty file
// (0600) when they are missing. A symlink anywhere on the way, or next to
// it under SQLite's own file names, is refused.
func (k *kit) openGraph(ctx context.Context) (*graph.Store, error) {
	root, err := datadir.Open(k.reg.opts.DataDir)
	if err != nil {
		return nil, errNoDataDir
	}
	defer func() { _ = root.Close() }()
	gd, err := root.Sub(GraphFolder)
	if err != nil {
		return nil, errGraphLink
	}
	defer func() { _ = gd.Close() }()
	for _, suffix := range []string{"", "-journal", "-wal", "-shm"} {
		if _, err := gd.Exists(GraphFileName + suffix); err != nil {
			return nil, errGraphLink
		}
	}
	if _, err := gd.Write(GraphFileName, strings.NewReader(""), 0, datadir.Create); err != nil && !errors.Is(err, datadir.ErrExist) {
		return nil, errGraphOpen
	}
	path := filepath.Join(k.reg.opts.DataDir, GraphFolder, GraphFileName)
	if runtime.GOOS != "windows" {
		// The file holds the user's courses: the owner's only, as the
		// token file.
		_ = os.Chmod(path, 0o600)
	}
	st, err := graph.Open(ctx, path, graphNorm)
	if errors.Is(err, graph.ErrPath) {
		return nil, inputError(err.Error())
	}
	if err != nil {
		k.reg.opts.Log.WarnContext(ctx, "the graph file could not be opened", "err", PublicError(err))
		return nil, errGraphOpen
	}
	return st, nil
}

// graphTool builds a graph tool that works on the file only: no Moodle
// session.
func graphTool[In any](k *kit, name, title, desc string, schema map[string]any, ann Annotations, out map[string]any,
	fn func(c *call, st *graph.Store, in In) (any, error),
) *Tool {
	t := &Tool{Name: name, Title: title, Description: desc, Group: GroupGraph, InputSchema: schema, Annotations: ann, OutputSchema: out}
	t.Handler = func(ctx context.Context, s Session, p Policy, r Request) (*Result, error) {
		var in In
		if err := decodeArgs(r.Args, &in); err != nil {
			return nil, err
		}
		st, err := k.openGraph(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = st.Close() }()
		v, err := fn(&call{ctx: ctx, p: p, s: s}, st, in)
		if err != nil {
			return nil, graphError(err)
		}
		return &Result{Value: v}, nil
	}
	return t
}

// metaZone is the graph file's key of the user's time zone, as the last
// sync read it.
const metaZone = "timezone"

// zoneNoSync: no sync has read the user's zone yet.
const zoneNoSync = "No moodle_graph_sync has read the user's Moodle time zone yet; times are in UTC."

// graphZone is the zone of a graph answer that does not reach Moodle:
// the host's, else the one the last sync read, else UTC with a note.
func (c *call) graphZone(st *graph.Store) *time.Location {
	c.hostZone()
	if c.zone.done {
		return c.zone.loc
	}
	name, err := st.Meta(c.ctx, metaZone)
	if loc, lerr := time.LoadLocation(name); err == nil && name != "" && lerr == nil {
		c.zone = zoneState{loc: loc, name: name, done: true}
		return loc
	}
	c.zone = zoneState{loc: time.UTC, name: "UTC", note: zoneNoSync, done: true}
	return time.UTC
}

// graphError is the public form of an error of the graph: its own fixed
// texts as they are.
func graphError(err error) error {
	for _, known := range []error{graph.ErrNoNode, graph.ErrKind, graph.ErrSelf, graph.ErrCycle, graph.ErrDerived, graph.ErrNotOwn, graph.ErrTopic, graph.ErrLang,
		graph.ErrAliasTaken, graph.ErrTaskType, graph.ErrTask, graph.ErrSheet, graph.ErrFigureFile, graph.ErrFigurePage, graph.ErrFigureKind,
		graph.ErrFigureText} {
		if errors.Is(err, known) {
			return inputError(known.Error())
		}
	}
	return err
}

func (k *kit) graphTools() []*Tool {
	return []*Tool{k.graphSyncTool(), k.graphQueryTool(), k.graphWriteTool(), k.graphExportTool()}
}

// moodle_graph_sync

type graphSyncIn struct {
	termIn
	CourseID int64 `json:"courseId,omitempty"`
	// Outlines reads the files' outlines (default true).
	Outlines *bool `json:"outlines,omitempty"`
}

type graphCounts struct {
	Added int `json:"added"`
	Seen  int `json:"seen"`
	Stale int `json:"stale"`
}

type graphOutlines struct {
	// Read files had their outline read; Unchanged ones kept theirs;
	// Later ones are read on a next sync (the cap of a call or the
	// budget for files); Failed ones could not be read. Reread counts
	// the read files Moodle did not change, read again because their
	// outline was read under other rules or another reader
	// (outlineVersion).
	Read      int `json:"read"`
	Unchanged int `json:"unchanged"`
	Later     int `json:"later"`
	Failed    int `json:"failed"`
	Reread    int `json:"reread,omitempty"`
}

type graphSyncCourse struct {
	CourseID int64  `json:"courseId"`
	Course   string `json:"course"`
	// Gone: Moodle no longer lists the course for the user; it is
	// marked stale.
	Gone bool `json:"gone,omitempty"`
}

type graphSyncOut struct {
	zoned
	answerMeta
	dataFolderMeta
	readErrors
	// File is the graph file, relative to the data folder.
	File     string            `json:"file"`
	Term     termView          `json:"term"`
	Courses  []graphSyncCourse `json:"courses"`
	Counts   graphCounts       `json:"counts"`
	Outlines graphOutlines     `json:"outlines"`
	// Recleaned counts the derived topics the current topic rules
	// dropped or renamed in a graph made under older ones.
	Recleaned int         `json:"recleaned,omitempty"`
	Stats     graph.Stats `json:"stats"`
	Note      string      `json:"note,omitempty"`
}

func (k *kit) graphSyncTool() *Tool {
	props := termProps(termCurrent, map[string]any{
		"courseId": optionalCourseProp,
		"outlines": boolProp("read files' headings"),
	})
	t := readTool(k, ToolGraphSync, "Sync the course graph",
		"Read courses into the local course graph: sections, activities, files, headings, deadlines, exam rules, topics. "+
			"Gone items turn stale; agent additions stay.",
		obj(filterProps(props)),
		[]string{moodle.FnUsersCourses, moodle.FnContents, moodle.FnAssignments, moodle.FnQuizzes, moodle.FnCoursesByField},
		func(c *call, in graphSyncIn) (any, error) { return c.graphSync(k, in) })
	t.Group = GroupGraph
	// It reads the user's zone and keeps it in the file, for the times
	// of moodle_graph_query and moodle_graph_export.
	t.zoned = true
	t.Functions = append(slices.Clone(t.Functions), moodle.ZoneFunctions()...)
	// It writes the local file (not Moodle): not read-only, never
	// destructive (stale, not deleted).
	t.Annotations = Annotations{Idempotent: true, OpenWorld: true}
	t.OutputSchema = outSchema[graphSyncOut]()
	return t
}

// wholeList tells whether a sync reads every course of the user: then a
// course the graph has and Moodle no longer lists is gone.
func (in graphSyncIn) wholeList() bool {
	return in.CourseID == 0 && in.Term == termAll && in.TermFrom == "" && in.TermTo == "" && in.Semester == "" && in.Teacher == ""
}

func (c *call) graphSync(k *kit, in graphSyncIn) (any, error) {
	now := k.now().UTC()
	cs, view, err := c.termCourses(in.CourseID, in.termIn, now, termCurrent, false)
	if err != nil {
		return nil, err
	}
	st, err := k.openGraph(c.ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	out := graphSyncOut{File: graphPath, Term: view, Courses: []graphSyncCourse{}, dataFolderMeta: dataFolderMeta{k.dataFolder()}}
	// Files that did not change keep their headings: under new topic
	// rules their topics are derived again once.
	if out.Recleaned, err = st.Reclean(c.ctx, now.Unix()); err != nil {
		return nil, err
	}
	var probs problems
	var reqs []moodle.Req
	for _, co := range cs {
		reqs = append(reqs, moodle.ContentsReq(co.ID, 0))
	}
	ids := courseIDs(cs)
	if len(cs) > 0 {
		reqs = append(reqs, moodle.AssignmentsReq(ids), moodle.ByCoursesReq(moodle.FnQuizzes, ids))
	}
	res, err := c.batch(reqs)
	if err != nil {
		return nil, err
	}
	dates := graphDates{assign: map[int64][]moodle.Assignment{}, quiz: map[int64][]moodle.Activity{}}
	if len(cs) > 0 {
		dates.read(res[len(cs)], res[len(cs)+1], &probs)
	}
	sy := graphSyncer{c: c, k: k, outlines: in.Outlines == nil || *in.Outlines, out: &out, probs: &probs}
	for i, co := range cs {
		if c.ctx.Err() != nil {
			probs.note(cmp.Or(co.ShortName, co.FullName) + ": time ran out; sync again for the rest")
			continue
		}
		secs, err := moodle.DecodeSections(res[i])
		if err != nil {
			probs.add(cmp.Or(co.ShortName, co.FullName)+" contents", err)
			continue
		}
		n, err := st.Write(c.ctx, now.Unix(), func(y *graph.Sync) {
			sy.course(y, co, secs, dates)
			y.EndCourse(co.ID)
		})
		if err != nil {
			return nil, err
		}
		out.add(n)
		out.Courses = append(out.Courses, graphSyncCourse{CourseID: co.ID, Course: cmp.Or(co.ShortName, co.FullName)})
	}
	if in.wholeList() && probs == nil {
		err = c.graphGone(st, cs, now.Unix(), &out)
	}
	if err == nil {
		out.Stats, err = st.Stats(c.ctx)
	}
	if err == nil && len(cs) > 0 {
		err = st.SetMeta(c.ctx, metaZone, c.location().String())
	}
	if err != nil {
		return nil, err
	}
	if out.Outlines.Later > 0 {
		out.Note = "Some files' outlines were left for the next sync (" + strconv.Itoa(maxGraphOutlines) + " files a call)."
	}
	out.failed(probs)
	return out, nil
}

func (o *graphSyncOut) add(n graph.Counts) {
	o.Counts.Added += n.Added
	o.Counts.Seen += n.Seen
	o.Counts.Stale += n.Stale
}

// graphGone marks the courses of the graph that Moodle no longer lists
// (and the policy allows) stale.
func (c *call) graphGone(st *graph.Store, cs []moodle.Course, now int64, out *graphSyncOut) error {
	have, err := st.Courses(c.ctx)
	var gone []int64
	for _, id := range have {
		if !slices.ContainsFunc(cs, func(co moodle.Course) bool { return co.ID == id }) {
			gone = append(gone, id)
		}
	}
	if err == nil {
		gone, err = c.allowedCourses(gone)
	}
	if err != nil || len(gone) == 0 {
		return err
	}
	n, err := st.Write(c.ctx, now, func(y *graph.Sync) {
		for _, id := range gone {
			y.Gone(id)
			out.Courses = append(out.Courses, graphSyncCourse{CourseID: id, Gone: true})
		}
	})
	out.add(n)
	return err
}

// graphDates are the assignments and quizzes of the synced courses.
type graphDates struct {
	assign map[int64][]moodle.Assignment
	quiz   map[int64][]moodle.Activity
	// failed: they could not be read; the deadlines stay as they were.
	failed bool
}

func (d *graphDates) read(assign, quiz moodle.Res, probs *problems) {
	m, err := moodle.AssignmentsByCourse(assign)
	if err != nil {
		probs.add("assignments", err)
		d.failed = true
	}
	if m != nil {
		d.assign = m
	}
	qs, err := moodle.Activities(quiz)
	if err != nil {
		probs.add("quizzes", err)
		d.failed = true
	}
	for _, q := range qs {
		d.quiz[q.Course] = append(d.quiz[q.Course], q)
	}
}

// graphSyncer writes one course after the other.
type graphSyncer struct {
	c        *call
	k        *kit
	outlines bool
	out      *graphSyncOut
	probs    *problems
	// tried counts the files whose outline this call read.
	tried int
}

// course writes one course: its sections, activities, files, headings,
// deadlines and exam rules, and the topics of section names and
// headings.
func (sy *graphSyncer) course(y *graph.Sync, co moodle.Course, secs []moodle.Section, dates graphDates) {
	cid := "course:" + strconv.FormatInt(co.ID, 10)
	base := strings.TrimRight(sy.c.ws.Base.String(), "/")
	y.Node(graph.Node{ID: cid, Kind: graph.KindCourse, Label: cmp.Or(co.FullName, co.ShortName), CourseID: co.ID,
		URL: base + "/course/view.php?id=" + strconv.FormatInt(co.ID, 10), Props: map[string]any{"shortName": co.ShortName}})
	rules := &graphRules{y: y, course: co.ID}
	cms := map[int64]bool{}
	for _, s := range secs {
		if s.UserVisible != nil && !bool(*s.UserVisible) {
			continue
		}
		sid := "section:" + strconv.FormatInt(s.ID, 10)
		name := cmp.Or(strings.TrimSpace(s.Name), "Section "+strconv.Itoa(s.Section))
		y.Node(graph.Node{ID: sid, Kind: graph.KindSection, Label: name, CourseID: co.ID, Props: map[string]any{"number": s.Section}})
		y.Edge(cid, sid, graph.EdgeContains)
		y.Edge(sid, y.Topic(name), graph.EdgeCovers)
		rules.scan(sid, name, s.Name+"\n"+moodle.HTMLText(s.Summary))
		for _, mod := range s.Modules {
			if !mod.Open() {
				continue
			}
			if mod.ModName == "label" {
				rules.scan(sid, name, moodle.HTMLText(mod.Description))
				continue
			}
			cms[mod.ID] = true
			sy.module(y, co.ID, sid, name, mod, rules)
		}
	}
	if dates.failed {
		y.KeepKind(co.ID, graph.KindDeadline)
	}
	for _, a := range dates.assign[co.ID] {
		if a.DueDate > 0 && cms[a.CMID] {
			graphDeadline(y, co.ID, "assign", a.CMID, a.Name, a.DueDate)
		}
	}
	for _, q := range dates.quiz[co.ID] {
		if d := cmp.Or(q.DueDate, q.TimeClose); d > 0 && cms[q.CourseModule] {
			graphDeadline(y, co.ID, "quiz", q.CourseModule, q.Name, d)
		}
	}
}

func graphDeadline(y *graph.Sync, course int64, kind string, cmid int64, name string, due int64) {
	id := "deadline:" + kind + ":" + strconv.FormatInt(cmid, 10)
	y.Node(graph.Node{ID: id, Kind: graph.KindDeadline, Label: "Due: " + name, CourseID: course, Props: map[string]any{"due": due}})
	y.Edge("cm:"+strconv.FormatInt(cmid, 10), id, graph.EdgeDeadline)
}

// practiceMods are the activities that are exercises.
var practiceMods = []string{"assign", "quiz", "workshop", "lesson", "h5pactivity"}

// module writes an activity and its files.
func (sy *graphSyncer) module(y *graph.Sync, course int64, sid, secName string, mod moodle.Module, rules *graphRules) {
	id := "cm:" + strconv.FormatInt(mod.ID, 10)
	kind := fileKind("", mod.Name, "")
	practice := slices.Contains(practiceMods, mod.ModName) || kind == kindSheet || kind == kindSolution
	y.Node(graph.Node{ID: id, Kind: graph.KindActivity, Label: mod.Name, CourseID: course, URL: moodle.RedactURL(mod.URL),
		Props: map[string]any{"modname": mod.ModName, "practice": practice}})
	y.Edge(sid, id, graph.EdgeContains)
	rules.scan(id, mod.Name, moodle.HTMLText(mod.Description))
	for _, f := range mod.Contents {
		if f.Type != "file" || f.FileURL == "" {
			continue
		}
		sy.file(y, course, id, mod, secName, f)
	}
}

// file writes a file and, when it changed, its outline's headings.
func (sy *graphSyncer) file(y *graph.Sync, course int64, cm string, mod moodle.Module, secName string, f moodle.File) {
	id := "file:" + strconv.FormatInt(mod.ID, 10) + cmp.Or(f.FilePath, "/") + f.FileName
	kind := fileKind(f.FileName, mod.Name, secName)
	practice := kind == kindSheet || kind == kindSolution || slices.Contains(practiceMods, mod.ModName)
	prev, rules, known := y.FileSeen(id)
	y.FileModified(id, f.TimeModified)
	doc := doctext.Detect(f.FileName, f.MimeType, nil)
	outline := sy.outlines && doc != "" && doc != "image" && doc != doctext.KindArchive
	props := map[string]any{"size": f.FileSize, "kind": kind, "practice": practice, "modified": prev}
	if rules != "" {
		props["outline"] = rules
	}
	if !outline {
		props["modified"] = f.TimeModified
	}
	write := func() {
		y.Node(graph.Node{ID: id, Kind: graph.KindFile, Label: f.FileName, CourseID: course, URL: moodle.RedactURL(f.FileURL), Props: props})
		y.Edge(cm, id, graph.EdgeContains)
	}
	switch {
	case !outline:
		write()
		y.Keep(id)
		return
	case known && prev == f.TimeModified && rules == outlineVersion():
		sy.out.Outlines.Unchanged++
		write()
		y.Keep(id)
		return
	}
	secs, ok := sy.outline(f)
	if !ok {
		write()
		y.Keep(id)
		return
	}
	props["modified"], props["outline"] = f.TimeModified, outlineVersion()
	write()
	sy.out.Outlines.Read++
	if known && prev == f.TimeModified {
		sy.out.Outlines.Reread++
	}
	var keep []doctext.Section
	var titles []string
	for _, s := range secs {
		if s.Level > 2 || strings.TrimSpace(s.Title) == "" || len(keep) == maxGraphHeadings {
			continue
		}
		keep, titles = append(keep, s), append(titles, s.Title)
	}
	names := graph.HeadingTopics(titles)
	for i, s := range keep {
		hid := "heading:" + id + "#" + strconv.Itoa(s.Index)
		y.Node(graph.Node{ID: hid, Kind: graph.KindHeading, Label: s.Title, CourseID: course,
			Props: map[string]any{"level": s.Level, "from": s.From, "practice": practice}})
		y.Edge(id, hid, graph.EdgeContains)
		y.Edge(hid, y.Topic(names[i]), graph.EdgeCovers)
	}
}

// outline reads a file's outline within the call's cap and the
// registry's budget for files (it does not wait for it). ok is false
// when it was not read (counted as later or failed).
func (sy *graphSyncer) outline(f moodle.File) ([]doctext.Section, bool) {
	c := sy.c
	path, err := moodle.FilePath(c.ws.Base, f.FileURL)
	switch {
	case err != nil:
		return nil, false // not a file of this site
	case f.FileSize > maxFileBytes:
		sy.out.Outlines.Failed++
		return nil, false
	case sy.tried == maxGraphOutlines || c.ctx.Err() != nil || !sy.k.reg.files.tryAcquire(maxFileBytes):
		sy.out.Outlines.Later++
		return nil, false
	}
	defer sy.k.reg.files.release(maxFileBytes)
	sy.tried++
	data, err := c.ws.File(c.ctx, path, maxFileBytes)
	if err != nil {
		sy.out.Outlines.Failed++
		sy.probs.add(moodle.Clip(f.FileName, 200), err)
		return nil, false
	}
	d, err := doctext.Extract(c.ctx, data.Data, f.FileName, data.MIME, doctext.DefaultLimits())
	if err != nil {
		sy.out.Outlines.Failed++
		sy.probs.add(moodle.Clip(f.FileName, 200), docError(err))
		return nil, false
	}
	secs, _ := d.Outline(maxGraphHeadings * 2)
	return secs, true
}

// examWords mark a sentence about the exam (folded, at a word's start).
var examWords = []string{"klausur", "pruefung", "exam", "zulassung", "admission", "bonus", "hilfsmittel", "testat", "midterm",
	"retake", "open book", "allowed aids", "permitted aids"}

// graphRules collects the exam-rule sentences of one course.
type graphRules struct {
	y      *graph.Sync
	course int64
	n      int
}

// scan writes the sentences of text that name the exam as rules of the
// node where (the course's own teaching text, never a forum post).
func (r *graphRules) scan(where, whereLabel, text string) {
	for _, s := range sentences(text) {
		f := " " + graphNorm(s)
		kw := ""
		for _, w := range examWords {
			if strings.Contains(f, " "+w) {
				kw = w
				break
			}
		}
		if kw == "" || r.n == maxGraphRules {
			continue
		}
		r.n++
		id := "exam_rule:" + strconv.FormatInt(r.course, 10) + ":" + shortHash(where+"|"+s)
		r.y.Node(graph.Node{ID: id, Kind: graph.KindExamRule, Label: moodle.Clip(s, graph.MaxRuleRunes), CourseID: r.course,
			Props: map[string]any{"keyword": kw, "where": whereLabel}})
		r.y.Edge(where, id, graph.EdgeContains)
	}
}

// sentences splits plain text into sentences (at . ! ? and line ends).
func sentences(text string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if s := strings.TrimSpace(b.String()); s != "" {
			out = append(out, s)
		}
		b.Reset()
	}
	rs := []rune(text)
	for i, r := range rs {
		if r == '\n' {
			flush()
			continue
		}
		b.WriteRune(r)
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])) && !digitBefore(rs, i) {
			flush()
		}
	}
	flush()
	return out
}

// digitBefore: a dot after a number (an ordinal, "3. Woche") ends no
// sentence.
func digitBefore(rs []rune, i int) bool { return rs[i] == '.' && i > 0 && unicode.IsDigit(rs[i-1]) }

// outlineVersion stamps a file's outline with what it was read under:
// the heading rules (graph.RulesVersion) and the text reader
// (markdownVersion, bumped whenever extracted text changes). A sync
// reads a file Moodle did not change again when either differs, so a
// reader fix reaches the graph's headings, not only new reads.
func outlineVersion() string {
	return graph.RulesVersion + "/md" + strconv.Itoa(markdownVersion)
}
