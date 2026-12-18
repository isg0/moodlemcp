// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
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

// AddTask adds a task of a sheet or an exam (sheetID: a file, activity
// or heading) with its points (0: none given) and whether it is from an
// exam. The id follows from the sheet and the folded name, so the same
// task written again is the same node (its points and exam mark are
// updated, created is false).
func (s *Store) AddTask(ctx context.Context, sheetID, name string, points float64, exam bool, now int64) (id string, created bool, err error) {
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
	props := map[string]any{}
	if points > 0 {
		props["points"] = points
	}
	if exam {
		props["exam"] = true
	}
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
	// Tasks counts its tasks, Sheets the sheets and exams they are on,
	// ExamTasks the tasks from an exam; Points adds up the tasks' points.
	Tasks     int     `json:"tasks"`
	Sheets    int     `json:"sheets"`
	ExamTasks int     `json:"examTasks"`
	Points    float64 `json:"points"`
	// Courses are the courses (semesters) its tasks are in.
	Courses []int64 `json:"courses"`
	// Topics are the topics it covers.
	Topics []Item `json:"topics"`
	// Examples are some of its tasks, each with its sheet (In).
	Examples []Item `json:"examples"`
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

// TaskTypes answers the task types of the tasks in courses, the most
// frequent first, then by points.
func (s *Store) TaskTypes(ctx context.Context, courses []int64, limit int) ([]TaskType, error) {
	if len(courses) == 0 {
		return nil, nil
	}
	in, args := courseList(courses)
	// The sheet of a task is the file or activity it is in, also when it
	// is anchored on a heading (two headings of one file: one sheet).
	tasks := `SELECT n.id, n.course_id, n.props,
			COALESCE(` + fmt.Sprintf(sheetOf, "id") + `,
				(SELECT c.src FROM edge c WHERE c.dst = n.id AND c.kind = 'contains' AND c.stale = 0 LIMIT 1)) AS sheet, o.dst AS type
		FROM edge o JOIN node n ON n.id = o.src AND n.kind = 'task' AND n.stale = 0
		WHERE o.kind = 'of_type' AND o.stale = 0 AND n.course_id IN (` + in + `)`
	rows, err := s.db.QueryContext(ctx, `WITH tk AS (`+tasks+`)
		SELECT tk.type, COUNT(*), COUNT(DISTINCT tk.sheet),
			SUM(CASE WHEN json_extract(tk.props, '$.exam') THEN 1 ELSE 0 END),
			TOTAL(COALESCE(json_extract(tk.props, '$.points'), 0)), group_concat(DISTINCT tk.course_id)
		FROM tk JOIN node ty ON ty.id = tk.type AND ty.kind = 'task_type' AND ty.stale = 0
		GROUP BY tk.type ORDER BY COUNT(*) DESC, 5 DESC, ty.label LIMIT ?`, append(args, limit)...)
	type row struct {
		tt      TaskType
		courses string
	}
	found, err := collect(rows, err, func(r *sql.Rows, v *row) error {
		return r.Scan(&v.tt.Type.ID, &v.tt.Tasks, &v.tt.Sheets, &v.tt.ExamTasks, &v.tt.Points, &v.courses)
	})
	if err != nil {
		return nil, err
	}
	out := make([]TaskType, 0, len(found))
	for _, f := range found {
		tt := f.tt
		for c := range strings.SplitSeq(f.courses, ",") {
			if id, err := strconv.ParseInt(c, 10, 64); err == nil {
				tt.Courses = append(tt.Courses, id)
			}
		}
		slices.Sort(tt.Courses)
		if err == nil {
			tt.Type, err = s.Get(ctx, tt.Type.ID)
		}
		if err == nil {
			tt.Topics, err = s.list(ctx, `SELECT `+itemCols+` FROM edge e JOIN node n ON n.id = e.dst
				WHERE e.src = ? AND e.kind = 'covers' AND e.stale = 0 AND n.kind = 'topic' AND n.stale = 0 ORDER BY n.label`, tt.Type.ID)
		}
		if err == nil {
			tt.Examples, err = s.list(ctx, `SELECT `+itemCols+` FROM edge o JOIN node n ON n.id = o.src
				WHERE o.dst = ? AND o.kind = 'of_type' AND o.stale = 0 AND n.kind = 'task' AND n.stale = 0 AND n.course_id IN (`+in+`)
				ORDER BY n.course_id DESC, n.label LIMIT ?`, append(append([]any{tt.Type.ID}, args...), maxExamples)...)
		}
		if err != nil {
			return nil, err
		}
		tt.Topics, tt.Examples = nonNilItems(tt.Topics), nonNilItems(tt.Examples)
		out = append(out, tt)
	}
	return out, nil
}

// nonNilItems is an empty list for nil.
func nonNilItems(l []Item) []Item {
	if l == nil {
		return []Item{}
	}
	return l
}
