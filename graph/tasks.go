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
	"fmt"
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

// AddTask adds a task of a sheet or an exam (sheetID: a file, activity
// or heading) with what the agent knows of it (TaskInfo). The id follows
// from the sheet and the folded name, so the same task written again is
// the same node (its properties are replaced, created is false).
func (s *Store) AddTask(ctx context.Context, sheetID, name string, info TaskInfo, now int64) (id string, created bool, err error) {
	var kind string
	var course sql.NullInt64
	err = s.db.QueryRowContext(ctx, `SELECT kind, course_id FROM node WHERE id = ?`, sheetID).Scan(&kind, &course)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, ErrNoNode
	case err != nil:
		return "", false, err
	case !slices.Contains(sheetKinds, kind):
		return "", false, ErrSheet
	}
	label := clipRunes(strings.Join(strings.Fields(name), " "), MaxLabelRunes)
	key := s.norm(label)
	if key == "" {
		return "", false, ErrTask
	}
	h := sha256.Sum256([]byte(sheetID + "\x00" + key))
	id = KindTask + ":" + hex.EncodeToString(h[:8])
	props := info.props()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()
	var had int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM node WHERE id = ?`, id).Scan(&had); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO node(id, kind, label, norm, course_id, props, source, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, 'agent', ?, ?)
		ON CONFLICT(id) DO UPDATE SET props = excluded.props, last_seen = excluded.last_seen, stale = 0`,
		id, KindTask, label, key, course, propsJSON(props), now, now); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'contains', 'agent', ?, ?)
		ON CONFLICT(src, dst, kind) DO UPDATE SET last_seen = excluded.last_seen, stale = 0`, sheetID, id, now, now); err != nil {
		return "", false, err
	}
	return id, had == 0, tx.Commit()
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
// derived is refused (ErrNotOwn). A topic a sync derives as well stays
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
		return false, 0, ErrNotOwn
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

// TaskType is one task type with what the tasks of the asked courses
// say about it.
type TaskType struct {
	Type Item `json:"type"`
	// Tasks counts its tasks; Sheet and Exam split them by the document
	// they are on (an exam and a mock exam count as exams, practice
	// material as a sheet).
	Tasks int     `json:"tasks"`
	Sheet Figures `json:"sheet"`
	Exam  Figures `json:"exam"`
	// Ungraded counts its tasks that earn no grade; UnknownPoints those
	// whose points nobody recorded (0 points with a source is a known 0).
	Ungraded      int `json:"ungraded,omitempty"`
	UnknownPoints int `json:"unknownPoints,omitempty"`
	// Courses are the courses (semesters) its tasks are in.
	Courses []int64 `json:"courses"`
	// Topics are the topics it covers.
	Topics []Item `json:"topics"`
	// Examples are some of its tasks, each with its sheet (In).
	Examples []Item `json:"examples"`
}

// Figures are a task type's tasks on one kind of document.
type Figures struct {
	// Tasks counts them, Docs the documents they are on, Points adds up
	// their points.
	Tasks  int     `json:"tasks"`
	Docs   int     `json:"docs"`
	Points float64 `json:"points"`
	// Share is the type's mean share of a document of this kind (0 to
	// 1, over every such document of the asked courses): of its points,
	// or of its tasks when the document has no points. It compares
	// courses and documents of different scales.
	Share float64 `json:"share"`
}

// Gap is a task type exams weigh at least twice as much as the sheets.
type Gap struct {
	Type       string  `json:"type"`
	Label      string  `json:"label"`
	ExamShare  float64 `json:"examShare"`
	SheetShare float64 `json:"sheetShare"`
}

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

// typeTally adds up one task type.
type typeTally struct {
	tt      TaskType
	label   string
	courses map[int64]bool
	docs    [2]map[string]bool
	// in are its points (or tasks) per document.
	in map[string]float64
}

// TaskTypes answers the task types of the tasks in courses, the most
// frequent first, then by points, and the gaps: types whose share of the
// exams is at least twice their share of the sheets.
func (s *Store) TaskTypes(ctx context.Context, courses []int64, limit int) ([]TaskType, []Gap, error) {
	if len(courses) == 0 {
		return nil, nil, nil
	}
	rows, err := s.taskRows(ctx, courses)
	if err != nil {
		return nil, nil, err
	}
	// A document's total: its points, else its tasks (each task once).
	type docTotal struct {
		points, tasks float64
		exam          bool
	}
	docs := map[string]*docTotal{}
	seen := map[string]bool{}
	for _, r := range rows {
		d := docs[r.sheet]
		if d == nil {
			d = &docTotal{}
			docs[r.sheet] = d
		}
		d.exam = d.exam || r.info.exam()
		if !seen[r.id] {
			seen[r.id] = true
			d.tasks++
			if r.info.Points != nil {
				d.points += *r.info.Points
			}
		}
	}
	weight := func(r taskRow) float64 {
		if d := docs[r.sheet]; d.points > 0 {
			if r.info.Points == nil {
				return 0
			}
			return *r.info.Points / d.points
		}
		return 1 / docs[r.sheet].tasks
	}
	var groupDocs [2]int
	for _, d := range docs {
		groupDocs[b2i(d.exam)]++
	}
	tallies := map[string]*typeTally{}
	for _, r := range rows {
		if r.typ == "" {
			continue
		}
		t := tallies[r.typ]
		if t == nil {
			t = &typeTally{courses: map[int64]bool{}, docs: [2]map[string]bool{{}, {}}, in: map[string]float64{}}
			t.tt.Type.ID = r.typ
			tallies[r.typ] = t
		}
		g := b2i(docs[r.sheet].exam)
		f := &t.tt.Sheet
		if g == 1 {
			f = &t.tt.Exam
		}
		t.tt.Tasks++
		f.Tasks++
		t.docs[g][r.sheet] = true
		if r.info.Points != nil {
			f.Points += *r.info.Points
		}
		if r.info.Points == nil {
			t.tt.UnknownPoints++
		}
		if r.info.Graded != nil && !*r.info.Graded {
			t.tt.Ungraded++
		}
		t.in[r.sheet] += weight(r)
		t.courses[r.course] = true
	}
	all := make([]*typeTally, 0, len(tallies))
	for _, t := range tallies {
		for sheet, w := range t.in {
			f := &t.tt.Sheet
			if docs[sheet].exam {
				f = &t.tt.Exam
			}
			f.Share += w
		}
		for g, f := range []*Figures{&t.tt.Sheet, &t.tt.Exam} {
			f.Docs = len(t.docs[g])
			if groupDocs[g] > 0 {
				f.Share = math.Round(f.Share/float64(groupDocs[g])*100) / 100
			}
		}
		for c := range t.courses {
			t.tt.Courses = append(t.tt.Courses, c)
		}
		slices.Sort(t.tt.Courses)
		it, err := s.Get(ctx, t.tt.Type.ID)
		if err != nil {
			return nil, nil, err
		}
		t.tt.Type, t.label = it, it.Label
		all = append(all, t)
	}
	slices.SortFunc(all, func(a, b *typeTally) int {
		return cmp.Or(cmp.Compare(b.tt.Tasks, a.tt.Tasks), cmp.Compare(b.tt.Sheet.Points+b.tt.Exam.Points, a.tt.Sheet.Points+a.tt.Exam.Points),
			cmp.Compare(a.label, b.label))
	})
	var gaps []Gap
	for _, t := range all {
		if e, sh := t.tt.Exam.Share, t.tt.Sheet.Share; e > 0 && sh*2 <= e {
			gaps = append(gaps, Gap{Type: t.tt.Type.ID, Label: t.label, ExamShare: e, SheetShare: sh})
		}
	}
	slices.SortStableFunc(gaps, func(a, b Gap) int { return cmp.Compare(b.ExamShare, a.ExamShare) })
	in, args := courseList(courses)
	out := make([]TaskType, 0, min(limit, len(all)))
	for _, t := range all[:min(limit, len(all))] {
		tt := t.tt
		tt.Topics, err = s.list(ctx, `SELECT `+itemCols+` FROM edge e JOIN node n ON n.id = e.dst
			WHERE e.src = ? AND e.kind = 'covers' AND e.stale = 0 AND n.kind = 'topic' AND n.stale = 0 ORDER BY n.label`, tt.Type.ID)
		if err == nil {
			tt.Examples, err = s.list(ctx, `SELECT `+itemCols+` FROM edge o JOIN node n ON n.id = o.src
				WHERE o.dst = ? AND o.kind = 'of_type' AND o.stale = 0 AND n.kind = 'task' AND n.stale = 0 AND n.course_id IN (`+in+`)
				ORDER BY n.course_id DESC, n.label LIMIT ?`, append(append([]any{tt.Type.ID}, args...), maxExamples)...)
		}
		if err != nil {
			return nil, nil, err
		}
		tt.Topics, tt.Examples = nonNilItems(tt.Topics), nonNilItems(tt.Examples)
		out = append(out, tt)
	}
	return out, gaps, nil
}

// taskRows reads the live tasks of courses with their sheet and their
// live type. The sheet of a task is the file or activity it is in, also
// when it is anchored on a heading (two headings of one file: one
// sheet).
func (s *Store) taskRows(ctx context.Context, courses []int64) ([]taskRow, error) {
	in, args := courseList(courses)
	//nolint:gosec // in holds only "?" placeholders, the ids go in args
	q := `SELECT n.id, n.course_id, n.props,
			COALESCE(` + fmt.Sprintf(sheetOf, "id") + `,
				(SELECT c.src FROM edge c WHERE c.dst = n.id AND c.kind = 'contains' AND c.stale = 0 LIMIT 1), ''),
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
