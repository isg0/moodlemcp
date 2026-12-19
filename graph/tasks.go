// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

// Task types: the agent reads the sheets and exams of a course, splits
// them into tasks and groups the tasks by the method they ask for (the
// task type), not by their wording. The graph keeps them as
// sheet → task (contains) → task type (of_type) → topic (covers), so a
// query counts each type across sheets, exams and semesters and the
// exports show them. A sync never marks them stale (source agent).

// TaskTypeID is the id of the task type of a key.
func TaskTypeID(key string) string { return KindTaskType + ":" + key }

// sheetKinds are the nodes a task belongs to: a sheet's or an exam's
// file, its activity (an assignment, a quiz), or a heading of the file.
var sheetKinds = []string{KindFile, KindActivity, KindHeading}

// AddTaskType adds a task type by its name (the agent's): the existing
// type of that key (also through an alias) when there is one. The name
// goes through the topics' noise filter (TopicKey): numbering, generic
// words ("Aufgabe 2", "Beweis") and sentences name no method.
func (s *Store) AddTaskType(ctx context.Context, name string, now int64) (id string, created bool, err error) {
	key, label, ok := s.TopicKey(ctx, name)
	if !ok {
		return "", false, ErrTaskType
	}
	id = TaskTypeID(key)
	r, err := s.db.ExecContext(ctx, `INSERT INTO node(id, kind, label, norm, source, first_seen, last_seen) VALUES (?, ?, ?, ?, 'agent', ?, ?)
		ON CONFLICT(id) DO NOTHING`, id, KindTaskType, label, key, now, now)
	if err != nil {
		return "", false, err
	}
	n, _ := r.RowsAffected()
	return id, n == 1, nil
}

// Documents a task can be on (TaskInfo.Doc).
const (
	DocSheet    = "sheet"
	DocExam     = "exam"
	DocMock     = "mock"
	DocPractice = "practice"
)

// Docs lists the documents a task can be on.
var Docs = []string{DocSheet, DocExam, DocMock, DocPractice}

// Where a task's points come from (TaskInfo.PointsSource).
const (
	PointsDocument   = "document"
	PointsAssignment = "assignment"
)

// TaskInfo is what the agent knows of a task besides its name.
type TaskInfo struct {
	// Points are its points; 0 is "none given" unless PointsSource says
	// where they were read.
	Points float64
	// Doc is the document it is on (Docs; "" is a sheet). An exam and a
	// mock exam count as exams, a sheet and practice material as sheets.
	Doc string
	// Graded is false for a task that earns no grade (in class,
	// optional), nil when unknown.
	Graded *bool
	// PointsSource is where the points were read: the document itself or
	// the Moodle assignment of the task; "" when unknown.
	PointsSource string
}

// exam is whether the task's document counts as an exam.
func (t TaskInfo) exam() bool { return t.Doc == DocExam || t.Doc == DocMock }

// props are the node properties of the task.
func (t TaskInfo) props() map[string]any {
	props := map[string]any{"doc": cmp.Or(t.Doc, DocSheet)}
	if t.Points > 0 || t.PointsSource != "" {
		props["points"] = t.Points
	}
	if t.PointsSource != "" {
		props["pointsSource"] = t.PointsSource
	}
	if t.exam() {
		props["exam"] = true
	}
	if t.Graded != nil {
		props["graded"] = *t.Graded
	}
	return props
}

// TaskWrite is what AddTask did.
type TaskWrite struct {
	// ID is the task's id; Created is true for a new task.
	ID      string
	Created bool
	// Moved: the task was anchored elsewhere (another heading of its
	// file, or the file) and now is on the anchor written.
	Moved bool
	// Merged counts the copies of the task (the same name in the same
	// file under other anchors) merged into it.
	Merged int
}

// homeUp and homeEnd frame the subquery of the file or activity an
// anchor (an SQL expression of a node id, written between them and once
// more before the closing parentheses) is or is in, up through headings,
// stale links too: a heading's file stays its file after a re-read drops
// the heading. Without one, the anchor itself.
const (
	homeUp = `(WITH RECURSIVE up(id, kind, d) AS (
		SELECT a.id, a.kind, 0 FROM node a WHERE a.id = `
	homeEnd = `
		UNION SELECT p.id, p.kind, up.d + 1 FROM up JOIN edge c ON c.dst = up.id AND c.kind = 'contains'
			JOIN node p ON p.id = c.src WHERE up.kind = 'heading' AND up.d < ` + maxDepthSQL + `)
	SELECT COALESCE((SELECT id FROM up WHERE kind IN ('file', 'activity') ORDER BY d LIMIT 1), `
)

// taskAnchor is the SQL expression of the anchor of task n: the node
// its agent's or user's contains link comes from, the newest one.
const taskAnchor = `(SELECT c.src FROM edge c WHERE c.dst = n.id AND c.kind = 'contains' AND c.source IN ('agent', 'user')
	ORDER BY c.last_seen DESC, c.rowid DESC LIMIT 1)`

// taskHome is the SQL expression of the file or activity of task n;
// anchorHome that of the anchor ?1.
const (
	taskHome   = homeUp + taskAnchor + homeEnd + taskAnchor + `))`
	anchorHome = homeUp + `?1` + homeEnd + `?1))`
)

// TaskID is the id of the task named key (folded) in the file or
// activity home.
func TaskID(home, key string) string {
	h := sha256.Sum256([]byte(home + "\x00" + key))
	return KindTask + ":" + hex.EncodeToString(h[:8])
}

// AddTask adds a task of a sheet or an exam with what the agent knows of
// it (TaskInfo). anchor is the node it is on: a file, an activity or a
// heading of a file. The task is the file's (or activity's) task of
// that folded name: its id follows from the file and the name, not from
// the anchor, so the same task written again, anchored on the file once
// and on a heading of it once, is the same node. Written again, its
// label and properties are replaced and it moves to the anchor written
// (Moved); a stale heading hands the anchor to its file. Copies of it
// from before (the same file and name under other ids) are merged into
// the oldest one, whose id it keeps (Merged).
func (s *Store) AddTask(ctx context.Context, anchor, name string, info TaskInfo, now int64) (TaskWrite, error) {
	var kind string
	var course sql.NullInt64
	var stale bool
	err := s.db.QueryRowContext(ctx, `SELECT kind, course_id, stale FROM node WHERE id = ?`, anchor).Scan(&kind, &course, &stale)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return TaskWrite{}, ErrNoNode
	case err != nil:
		return TaskWrite{}, err
	case !slices.Contains(sheetKinds, kind):
		return TaskWrite{}, ErrSheet
	}
	label := clipRunes(strings.Join(strings.Fields(name), " "), MaxLabelRunes)
	key := s.norm(label)
	if key == "" {
		return TaskWrite{}, ErrTask
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return TaskWrite{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var home string
	if err := tx.QueryRowContext(ctx, `SELECT `+anchorHome, anchor).Scan(&home); err != nil {
		return TaskWrite{}, err
	}
	if stale && kind == KindHeading && home != anchor {
		anchor = home
	}
	w := TaskWrite{ID: TaskID(home, key)}
	rows, err := tx.QueryContext(ctx, `SELECT n.id FROM node n WHERE n.kind = 'task' AND n.norm = ? AND (n.id = ? OR `+taskHome+` = ?)
		ORDER BY n.first_seen, n.n`, key, w.ID, home)
	same, err := collect(rows, err, func(r *sql.Rows, id *string) error { return r.Scan(id) })
	if err != nil {
		return TaskWrite{}, err
	}
	w.Created = len(same) == 0
	if !w.Created {
		w.ID = same[0]
		for _, dup := range same[1:] {
			if err := mergeTask(ctx, tx, w.ID, dup); err != nil {
				return TaskWrite{}, err
			}
			w.Merged++
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO node(id, kind, label, norm, course_id, props, source, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, 'agent', ?, ?)
		ON CONFLICT(id) DO UPDATE SET label = excluded.label, props = excluded.props, last_seen = excluded.last_seen, stale = 0`,
		w.ID, KindTask, label, key, course, propsJSON(info.props()), now, now); err != nil {
		return TaskWrite{}, err
	}
	r, err := tx.ExecContext(ctx, `DELETE FROM edge WHERE dst = ? AND kind = 'contains' AND src != ? AND source IN ('agent', 'user')`, w.ID, anchor)
	if err != nil {
		return TaskWrite{}, err
	}
	if n, _ := r.RowsAffected(); n > 0 && !w.Created {
		w.Moved = true
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'contains', 'agent', ?, ?)
		ON CONFLICT(src, dst, kind) DO UPDATE SET last_seen = excluded.last_seen, stale = 0`, anchor, w.ID, now, now); err != nil {
		return TaskWrite{}, err
	}
	return w, tx.Commit()
}

// mergeTask merges task dup into task keep: dup's links move to keep,
// keep takes dup's label and properties when dup was written later, and
// dup goes. Then keep holds one anchor and one type: the newest.
func mergeTask(ctx context.Context, q querier, keep, dup string) error {
	for _, stmt := range []string{
		`INSERT INTO edge(src, dst, kind, source, confidence, reason, first_seen, last_seen)
			SELECT CASE WHEN src = ?2 THEN ?1 ELSE src END, CASE WHEN dst = ?2 THEN ?1 ELSE dst END, kind, source, confidence, reason,
				first_seen, last_seen
			FROM edge WHERE (src = ?2 OR dst = ?2) AND src != ?1 AND dst != ?1 ORDER BY rowid
			ON CONFLICT(src, dst, kind) DO UPDATE SET last_seen = MAX(edge.last_seen, excluded.last_seen),
				first_seen = MIN(edge.first_seen, excluded.first_seen)`,
		`DELETE FROM edge WHERE src = ?2 OR dst = ?2`,
		`UPDATE node SET label = d.label, props = d.props, last_seen = d.last_seen FROM (SELECT label, props, last_seen FROM node WHERE id = ?2) d
			WHERE node.id = ?1 AND d.last_seen > node.last_seen`,
		`DELETE FROM node WHERE id = ?2`,
		`DELETE FROM edge WHERE rowid IN (SELECT rowid FROM edge WHERE dst = ?1 AND kind = 'contains' AND source IN ('agent', 'user')
			ORDER BY last_seen DESC, rowid DESC LIMIT -1 OFFSET 1)`,
		`DELETE FROM edge WHERE rowid IN (SELECT rowid FROM edge WHERE src = ?1 AND kind = 'of_type' AND source IN ('agent', 'user')
			ORDER BY last_seen DESC, rowid DESC LIMIT -1 OFFSET 1)`,
	} {
		if _, err := q.ExecContext(ctx, stmt, keep, dup); err != nil {
			return err
		}
	}
	return nil
}

// metaTasks is the graph file's key of the task identity version: "2"
// once the tasks written before ids followed the file are merged.
const metaTasks = "tasks"

// mergeTasks merges the copies of each task (the same folded name in
// the same file or activity) into the oldest, once per graph file.
func (s *Store) mergeTasks(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var done string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT value FROM meta WHERE key = ?), '')`, metaTasks).Scan(&done); err != nil || done == "2" {
		return err
	}
	type task struct{ id, group string }
	keep := map[string]string{}
	// A task without an anchor is a group of its own.
	rows, err := tx.QueryContext(ctx, `SELECT n.id, COALESCE(`+taskHome+` || char(0) || n.norm, n.id) FROM node n WHERE n.kind = 'task'
		ORDER BY n.first_seen, n.n`)
	all, err := collect(rows, err, func(r *sql.Rows, t *task) error { return r.Scan(&t.id, &t.group) })
	if err != nil {
		return err
	}
	for _, t := range all {
		k, ok := keep[t.group]
		if !ok {
			keep[t.group] = t.id
			continue
		}
		if err := mergeTask(ctx, tx, k, t.id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?, '2') ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		metaTasks); err != nil {
		return err
	}
	return tx.Commit()
}

// SetType links a task to its task type as its one type: the agent's
// and the user's of_type links of the task to other types are removed (a
// task asks for one method; writing it again with another type moves
// it). replaced are the types it left.
func (s *Store) SetType(ctx context.Context, taskID, typeID, reason string, now int64) (replaced []string, err error) {
	if _, err := s.Link(ctx, taskID, typeID, EdgeOfType, 1, reason, now); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `DELETE FROM edge WHERE src = ? AND kind = 'of_type' AND dst != ? AND source IN ('agent', 'user')
		RETURNING dst`, taskID, typeID)
	replaced, err = collect(rows, err, func(r *sql.Rows, id *string) error { return r.Scan(id) })
	slices.Sort(replaced)
	return replaced, err
}

// Remove removes a node the agent or the user wrote (a topic, a task
// type, a task) with every link to and from it; a node a sync read or
// derived is refused (ErrNotOwn, ErrDerived). A topic a sync derives as well stays
// as the sync's: only the agent's and the user's links go. removed is
// false when there was no such node; links counts the links removed.
func (s *Store) Remove(ctx context.Context, id string) (removed bool, links int, err error) {
	var source, kind, norm string
	err = s.db.QueryRowContext(ctx, `SELECT source, kind, norm FROM node WHERE id = ?`, id).Scan(&source, &kind, &norm)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, 0, nil
	case err != nil:
		return false, 0, err
	case source != SourceAgent && source != SourceUser:
		return false, 0, notOwn(source)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var synced int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM edge WHERE (src = ? OR dst = ?) AND source IN ('moodle', 'derived')`, id, id).
		Scan(&synced); err != nil {
		return false, 0, err
	}
	r, err := tx.ExecContext(ctx, `DELETE FROM edge WHERE (src = ? OR dst = ?) AND (? = 0 OR source IN ('agent', 'user'))`, id, id, synced)
	if err != nil {
		return false, 0, err
	}
	n, _ := r.RowsAffected()
	if synced > 0 {
		_, err = tx.ExecContext(ctx, `UPDATE node SET source = 'derived' WHERE id = ?`, id)
	} else if _, err = tx.ExecContext(ctx, `DELETE FROM node WHERE id = ?`, id); err == nil && kind == KindTopic {
		_, err = tx.ExecContext(ctx, `DELETE FROM alias WHERE canon = ? AND source IN ('agent', 'user')`, norm)
	}
	if err != nil {
		return false, 0, err
	}
	return true, int(n), tx.Commit()
}

// TaskTypes is the task_types answer: each asked course on its own, and
// with two or more courses their shares combined.
type TaskTypes struct {
	Courses []CourseTypes `json:"courses"`
	// Combined averages the shares of the courses with sheets and exams
	// (two or more courses asked).
	Combined *Combined `json:"combined,omitempty"`
}

// CourseTypes are the task types of one course. Shares and gaps are the
// course's own: courses count points on different scales, so their
// points never add up.
type CourseTypes struct {
	CourseID int64 `json:"courseId"`
	// Sheets and Exams count the course's documents with recorded points,
	// which the shares are taken over; NoPoints those with tasks but no
	// points, which have no share.
	Sheets   int `json:"sheets"`
	Exams    int `json:"exams"`
	NoPoints int `json:"noPoints,omitempty"`
	// Types are the most frequent first, then by points.
	Types []TaskType `json:"types"`
	// Gaps are the types its exams weigh at least twice as much as its
	// sheets (only with sheets with points).
	Gaps []Gap `json:"gaps,omitempty"`
}

// TaskType is one task type with what the tasks of one course say about
// it.
type TaskType struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Tasks counts its tasks; Sheet and Exam split them by the document
	// they are on (an exam and a mock exam count as exams, practice
	// material as a sheet).
	Tasks int     `json:"tasks"`
	Sheet Figures `json:"sheet"`
	Exam  Figures `json:"exam"`
	// Ungraded counts its tasks that earn no grade; UnknownPoints its
	// graded (or maybe graded) tasks whose points nobody recorded (0
	// points with a source is a known 0). Both have no share.
	Ungraded      int `json:"ungraded,omitempty"`
	UnknownPoints int `json:"unknownPoints,omitempty"`
	// Topics are the topics it covers, Examples some of its tasks, each
	// with its sheet (In) and points (full detail only).
	Topics   []Item `json:"topics,omitempty"`
	Examples []Item `json:"examples,omitempty"`
}

// Figures are a task type's tasks on one kind of document.
type Figures struct {
	// Tasks counts them, Docs the documents they are on, Points adds up
	// the points of those with a share.
	Tasks  int     `json:"tasks"`
	Docs   int     `json:"docs"`
	Points float64 `json:"points"`
	// Share is the type's mean share of a document's points (0 to 1, over
	// the course's documents of this kind with points), from graded tasks
	// with recorded points only. It compares documents of different
	// scales.
	Share float64 `json:"share"`
}

// Gap is a task type exams weigh at least twice as much as the sheets.
type Gap struct {
	Type       string  `json:"type"`
	Label      string  `json:"label"`
	ExamShare  float64 `json:"examShare"`
	SheetShare float64 `json:"sheetShare"`
}

// Combined are the task types of several courses (the same course in
// several semesters). Its shares are the means of the courses' shares
// over the courses with both sheets and exams with points (AveragedOver),
// never shares of pooled points: averaging sheets over some courses and
// exams over others would compare different courses and make up gaps.
// Gaps are each course's own.
type Combined struct {
	AveragedOver []int64 `json:"averagedOver"`
	// Note says why there are no shares when no course has both.
	Note  string         `json:"note,omitempty"`
	Types []CombinedType `json:"types"`
}

// CombinedType is one task type across the asked courses: Tasks and
// Courses over all of them, the shares over Combined.AveragedOver. A type
// of no course in AveragedOver has no shares (absent, not 0): nothing
// was averaged for it, and its own courses' shares stand in Courses.
type CombinedType struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Tasks      int      `json:"tasks"`
	Courses    []int64  `json:"courses"`
	SheetShare *float64 `json:"sheetShare,omitempty"`
	ExamShare  *float64 `json:"examShare,omitempty"`
}

// noBothNote is Combined.Note when no asked course has both sheets and
// exams with points.
const noBothNote = "no asked course has both sheets and exams with points, so there are no combined shares; " +
	"compare each course's own shares"

// maxExamples caps the tasks a task type answers.
const maxExamples = 5

// courseList is the SQL list of placeholders for ids and its arguments.
func courseList(ids []int64) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return strings.TrimSuffix(strings.Repeat("?,", len(ids)), ","), args
}

// taskRow is one task of the asked courses with its sheet and type ("":
// none).
type taskRow struct {
	id, sheet, typ string
	course         int64
	info           taskProps
}

// taskProps are the stored properties of a task TaskTypes reads.
type taskProps struct {
	Points       *float64 `json:"points"`
	Doc          string   `json:"doc"`
	Exam         bool     `json:"exam"`
	Graded       *bool    `json:"graded"`
	PointsSource string   `json:"pointsSource"`
}

// exam is whether the task is on an exam (or a mock exam).
func (p taskProps) exam() bool { return p.Doc == DocExam || p.Doc == DocMock || p.Doc == "" && p.Exam }

// ungraded is whether the task earns no grade.
func (p taskProps) ungraded() bool { return p.Graded != nil && !*p.Graded }

// scored is whether the task's points count for shares: graded (or not
// known to be ungraded) with recorded points.
func (p taskProps) scored() bool { return p.Points != nil && !p.ungraded() }

// typeTally adds up one task type in one course.
type typeTally struct {
	tt   TaskType
	docs [2]map[string]bool
	// share are the unrounded sums of its share per document kind.
	share [2]float64
}

// TaskTypes answers the task types of the tasks in courses, each course
// apart (CourseTypes, at most limit types each), and with two or more
// courses their shares combined by averaging over the courses with both
// sheets and exams with points. full adds each type's topics and
// examples.
func (s *Store) TaskTypes(ctx context.Context, courses []int64, limit int, full bool) (TaskTypes, error) {
	var ids []int64
	for _, c := range courses {
		if !slices.Contains(ids, c) {
			ids = append(ids, c)
		}
	}
	out := TaskTypes{Courses: []CourseTypes{}}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.taskRows(ctx, ids)
	if err != nil {
		return out, err
	}
	labels := map[string]string{}
	comb := map[string]*CombinedType{}
	// both are the courses with sheets and exams with points, which the
	// combined shares average over.
	both := []int64{}
	sums := map[string]*[2]float64{}
	// averaged are the types of a course of both.
	averaged := map[string]bool{}
	for _, c := range ids {
		ct, tallies := courseTypes(c, rows)
		shares := ct.Sheets > 0 && ct.Exams > 0
		if shares {
			both = append(both, c)
		}
		for _, t := range tallies {
			if labels[t.tt.ID] == "" {
				it, err := s.Get(ctx, t.tt.ID)
				if err != nil {
					return out, err
				}
				labels[t.tt.ID] = it.Label
			}
			t.tt.Label = labels[t.tt.ID]
			for g, n := range []int{ct.Sheets, ct.Exams} {
				if n > 0 {
					t.share[g] /= float64(n)
				}
			}
			t.tt.Sheet.Share, t.tt.Exam.Share = round2(t.share[0]), round2(t.share[1])
			cb := comb[t.tt.ID]
			if cb == nil {
				cb = &CombinedType{ID: t.tt.ID, Label: t.tt.Label}
				comb[t.tt.ID], sums[t.tt.ID] = cb, &[2]float64{}
			}
			cb.Tasks += t.tt.Tasks
			cb.Courses = append(cb.Courses, c)
			if shares {
				sums[t.tt.ID][0] += t.share[0]
				sums[t.tt.ID][1] += t.share[1]
				averaged[t.tt.ID] = true
			}
		}
		slices.SortFunc(tallies, func(a, b *typeTally) int {
			return cmp.Or(cmp.Compare(b.tt.Tasks, a.tt.Tasks), cmp.Compare(b.tt.Sheet.Points+b.tt.Exam.Points, a.tt.Sheet.Points+a.tt.Exam.Points),
				cmp.Compare(a.tt.Label, b.tt.Label))
		})
		ct.Types = make([]TaskType, 0, min(limit, len(tallies)))
		for _, t := range tallies {
			if ct.Sheets > 0 {
				ct.Gaps = addGap(ct.Gaps, t.tt.ID, t.tt.Label, t.tt.Sheet.Share, t.tt.Exam.Share)
			}
			if len(ct.Types) == limit {
				continue
			}
			if full {
				if err := s.typeDetail(ctx, c, &t.tt); err != nil {
					return out, err
				}
			}
			ct.Types = append(ct.Types, t.tt)
		}
		sortGaps(ct.Gaps)
		out.Courses = append(out.Courses, ct)
	}
	if len(ids) < 2 {
		return out, nil
	}
	cs := &Combined{AveragedOver: both, Types: []CombinedType{}}
	if len(both) == 0 {
		cs.Note = noBothNote
	}
	all := make([]*CombinedType, 0, len(comb))
	for id, cb := range comb {
		if averaged[id] {
			sheet, exam := round2(sums[id][0]/float64(len(both))), round2(sums[id][1]/float64(len(both)))
			cb.SheetShare, cb.ExamShare = &sheet, &exam
		}
		all = append(all, cb)
	}
	weight := func(c *CombinedType) float64 {
		if c.SheetShare == nil {
			return 0
		}
		return *c.SheetShare + *c.ExamShare
	}
	slices.SortFunc(all, func(a, b *CombinedType) int {
		return cmp.Or(cmp.Compare(b.Tasks, a.Tasks), cmp.Compare(weight(b), weight(a)), cmp.Compare(a.Label, b.Label))
	})
	for _, cb := range all[:max(0, min(limit, len(all)))] {
		cs.Types = append(cs.Types, *cb)
	}
	out.Combined = cs
	return out, nil
}

// courseTypes adds up the typed tasks of course c among rows (labels
// and shares per document still to finish: the shares are sums).
func courseTypes(c int64, rows []taskRow) (CourseTypes, []*typeTally) {
	ct := CourseTypes{CourseID: c, Types: []TaskType{}}
	// A document's points: of its scored tasks (each task once).
	type docTotal struct {
		points float64
		exam   bool
	}
	docs := map[string]*docTotal{}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.course != c {
			continue
		}
		d := docs[r.sheet]
		if d == nil {
			d = &docTotal{}
			docs[r.sheet] = d
		}
		d.exam = d.exam || r.info.exam()
		if !seen[r.id] && r.info.scored() {
			d.points += *r.info.Points
		}
		seen[r.id] = true
	}
	for _, d := range docs {
		switch {
		case d.points <= 0:
			ct.NoPoints++
		case d.exam:
			ct.Exams++
		default:
			ct.Sheets++
		}
	}
	tallies := map[string]*typeTally{}
	var list []*typeTally
	for _, r := range rows {
		if r.course != c || r.typ == "" {
			continue
		}
		t := tallies[r.typ]
		if t == nil {
			t = &typeTally{docs: [2]map[string]bool{{}, {}}}
			t.tt.ID = r.typ
			tallies[r.typ] = t
			list = append(list, t)
		}
		d := docs[r.sheet]
		g := b2i(d.exam)
		f := []*Figures{&t.tt.Sheet, &t.tt.Exam}[g]
		t.tt.Tasks++
		f.Tasks++
		t.docs[g][r.sheet] = true
		f.Docs = len(t.docs[g])
		switch {
		case r.info.ungraded():
			t.tt.Ungraded++
		case r.info.Points == nil:
			t.tt.UnknownPoints++
		default:
			f.Points += *r.info.Points
			if d.points > 0 {
				t.share[g] += *r.info.Points / d.points
			}
		}
	}
	return ct, list
}

// typeDetail adds a task type's topics and examples in course c.
func (s *Store) typeDetail(ctx context.Context, c int64, tt *TaskType) error {
	var err error
	tt.Topics, err = s.list(ctx, `SELECT `+itemCols+` FROM edge e JOIN node n ON n.id = e.dst
		WHERE e.src = ? AND e.kind = 'covers' AND e.stale = 0 AND n.kind = 'topic' AND n.stale = 0 ORDER BY n.label`, tt.ID)
	if err == nil {
		tt.Examples, err = s.list(ctx, `SELECT `+itemCols+` FROM edge o JOIN node n ON n.id = o.src
			WHERE o.dst = ? AND o.kind = 'of_type' AND o.stale = 0 AND n.kind = 'task' AND n.stale = 0 AND n.course_id = ?
			ORDER BY n.label LIMIT ?`, tt.ID, c, maxExamples)
	}
	tt.Topics, tt.Examples = nonNilItems(tt.Topics), nonNilItems(tt.Examples)
	return err
}

// addGap adds a type to gaps when the exams weigh it at least twice as
// much as the sheets.
func addGap(gaps []Gap, id, label string, sheet, exam float64) []Gap {
	if exam > 0 && sheet*2 <= exam {
		gaps = append(gaps, Gap{Type: id, Label: label, ExamShare: exam, SheetShare: sheet})
	}
	return gaps
}

// sortGaps puts the gaps the exams weigh most first.
func sortGaps(gaps []Gap) {
	slices.SortStableFunc(gaps, func(a, b Gap) int { return cmp.Compare(b.ExamShare, a.ExamShare) })
}

// round2 rounds to two decimals.
func round2(f float64) float64 { return math.Round(f*100) / 100 }

// taskRows reads the live tasks of courses with their sheet and their
// live type. The sheet of a task is the file or activity it is in, also
// when it is anchored on a heading (two headings of one file: one
// sheet; taskHome).
func (s *Store) taskRows(ctx context.Context, courses []int64) ([]taskRow, error) {
	in, args := courseList(courses)
	//nolint:gosec // in holds only "?" placeholders, the ids go in args
	q := `SELECT n.id, n.course_id, n.props,
			COALESCE(` + taskHome + `, ''),
			COALESCE(ty.id, '')
		FROM node n LEFT JOIN edge o ON o.src = n.id AND o.kind = 'of_type' AND o.stale = 0
			LEFT JOIN node ty ON ty.id = o.dst AND ty.kind = 'task_type' AND ty.stale = 0
		WHERE n.kind = 'task' AND n.stale = 0 AND n.course_id IN (` + in + `) ORDER BY n.id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	return collect(rows, err, func(r *sql.Rows, t *taskRow) error {
		var props string
		if err := r.Scan(&t.id, &t.course, &props, &t.sheet, &t.typ); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(props), &t.info) // the graph's own JSON
		return nil
	})
}

// b2i is 1 for true.
func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nonNilItems is an empty list for nil.
func nonNilItems(l []Item) []Item {
	if l == nil {
		return []Item{}
	}
	return l
}
