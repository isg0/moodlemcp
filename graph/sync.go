// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Counts are what a sync changed.
type Counts struct {
	// Added nodes; Seen nodes written again; Stale nodes marked stale
	// (not seen in Moodle any more).
	Added, Seen, Stale int
}

// Sync is one sync from Moodle: one transaction. The first error sticks
// and is returned by Commit.
type Sync struct {
	s   *Store
	ctx context.Context
	tx  *sql.Tx
	now int64
	err error
	c   Counts
	// counted are the nodes counted in c (a node written twice counts
	// once).
	counted map[string]bool
}

// Begin starts a sync at time now (Unix seconds; later than any sync
// before): every node and edge it writes is seen then.
func (s *Store) Begin(ctx context.Context, now int64) (*Sync, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	// A sync's time is after every earlier one, even when the clock
	// stands still or goes back: what it does not see is older.
	var last int64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(COALESCE((SELECT MAX(last_seen) FROM node), 0), COALESCE((SELECT MAX(last_seen) FROM edge), 0))`).
		Scan(&last); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return &Sync{s: s, ctx: ctx, tx: tx, now: max(now, last+1), counted: map[string]bool{}}, nil
}

func (y *Sync) exec(q string, args ...any) int {
	if y.err != nil {
		return 0
	}
	r, err := y.tx.ExecContext(y.ctx, q, args...)
	if err != nil {
		y.err = err
		return 0
	}
	n, _ := r.RowsAffected()
	return int(n)
}

// Node writes a node read from Moodle (source moodle unless set). A node
// the agent or the user made keeps its label and properties; a topic
// keeps the label it was first seen with.
func (y *Sync) Node(n Node) {
	if y.err != nil {
		return
	}
	src := n.Source
	if src == "" {
		src = SourceMoodle
	}
	label := clipRunes(strings.TrimSpace(n.Label), MaxLabelRunes)
	norm := n.Norm
	if norm == "" {
		norm = y.s.norm(label)
	}
	var course any
	if n.CourseID > 0 {
		course = n.CourseID
	}
	var first int64
	y.err = y.tx.QueryRowContext(y.ctx, `INSERT INTO node(id, kind, label, norm, course_id, url, props, source, first_seen, last_seen, stale)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
		ON CONFLICT(id) DO UPDATE SET
			label = CASE WHEN node.source IN ('agent', 'user') OR node.kind = 'topic' THEN node.label ELSE excluded.label END,
			norm = CASE WHEN node.source IN ('agent', 'user') OR node.kind = 'topic' THEN node.norm ELSE excluded.norm END,
			course_id = COALESCE(excluded.course_id, node.course_id),
			url = CASE WHEN excluded.url = '' THEN node.url ELSE excluded.url END,
			props = CASE WHEN node.source IN ('agent', 'user') THEN node.props ELSE excluded.props END,
			last_seen = excluded.last_seen, stale = 0
		RETURNING first_seen`,
		n.ID, n.Kind, label, norm, course, n.URL, propsJSON(n.Props), src, y.now, y.now).Scan(&first)
	switch {
	case y.err != nil || y.counted[n.ID]:
	case first == y.now:
		y.c.Added++
	default:
		y.c.Seen++
	}
	y.counted[n.ID] = true
}

// Edge writes an edge read from Moodle or derived from it.
func (y *Sync) Edge(src, dst, kind string) {
	if src == "" || dst == "" {
		return
	}
	source := SourceMoodle
	if kind == EdgeCovers {
		source = SourceDerived
	}
	y.exec(`INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(src, dst, kind) DO UPDATE SET last_seen = excluded.last_seen, stale = 0`, src, dst, kind, source, y.now, y.now)
}

// Topic writes the topic a section name or heading names (derived) and
// returns its id, or "" for a name that names no topic (TopicKey).
func (y *Sync) Topic(name string) string {
	key, label, ok := y.s.topicKey(y.ctx, y.tx, name)
	if !ok || y.err != nil {
		return ""
	}
	id := TopicID(key)
	y.Node(Node{ID: id, Kind: KindTopic, Label: label, Norm: key, Source: SourceDerived})
	return id
}

// FileSeen is the time Moodle last changed a file (props modified) as
// the graph has it, the stamp its outline was read under (props
// outline: the rules and reader versions tools write; "" before
// versions were kept) and whether its outline was read.
func (y *Sync) FileSeen(id string) (modified int64, rules string, ok bool) {
	var m sql.NullInt64
	var v sql.NullString
	err := y.tx.QueryRowContext(y.ctx, `SELECT json_extract(props, '$.modified'), json_extract(props, '$.outline') FROM node
		WHERE id = ? AND kind = 'file'`, id).Scan(&m, &v)
	return m.Int64, v.String, err == nil && m.Valid
}

// Keep keeps a file's headings and their links as they are: the file did
// not change, or its outline could not be read this time.
func (y *Sync) Keep(fileID string) {
	y.exec(`UPDATE node SET last_seen = ?, stale = 0 WHERE stale = 0 AND kind = 'heading'
		AND id IN (SELECT dst FROM edge WHERE src = ? AND kind = 'contains')`, y.now, fileID)
	y.exec(`UPDATE edge SET last_seen = ? WHERE stale = 0 AND source IN ('moodle', 'derived')
		AND (src = ? OR src IN (SELECT dst FROM edge WHERE src = ? AND kind = 'contains'))`, y.now, fileID, fileID)
}

// EndCourse marks what the sync did not see again of a course stale. A
// heading that turned stale while its file stayed (the file's outline
// was read again) hands the agent's and the user's links over to the
// file: a task anchored on it stays on its sheet.
func (y *Sync) EndCourse(courseID int64) {
	y.c.Stale += y.exec(`UPDATE node SET stale = 1 WHERE course_id = ? AND source IN ('moodle', 'derived') AND last_seen < ? AND stale = 0`,
		courseID, y.now)
	y.staleEdges(courseID)
	const moved = `FROM edge e JOIN node h ON h.id = e.src AND h.kind = 'heading' AND h.stale = 1 AND h.course_id = ?
		JOIN edge f ON f.dst = h.id AND f.kind = 'contains' JOIN node fn ON fn.id = f.src AND fn.kind = 'file' AND fn.stale = 0
		WHERE e.source IN ('agent', 'user')`
	y.exec(`INSERT INTO edge(src, dst, kind, source, confidence, reason, first_seen, last_seen)
		SELECT f.src, e.dst, e.kind, e.source, e.confidence, e.reason, e.first_seen, e.last_seen `+moved+`
		ON CONFLICT(src, dst, kind) DO NOTHING`, courseID)
	y.exec(`DELETE FROM edge WHERE rowid IN (SELECT e.rowid `+moved+`)`, courseID)
}

// staleEdges marks the edges of a course's nodes that the sync did not
// see again stale.
func (y *Sync) staleEdges(courseID int64) {
	y.exec(`UPDATE edge SET stale = 1 WHERE source IN ('moodle', 'derived') AND last_seen < ? AND stale = 0
		AND (src IN (SELECT id FROM node WHERE course_id = ?) OR dst IN (SELECT id FROM node WHERE course_id = ?))`, y.now, courseID, courseID)
}

// Gone marks a whole course stale: Moodle no longer lists it for the
// user.
func (y *Sync) Gone(courseID int64) {
	y.c.Stale += y.exec(`UPDATE node SET stale = 1 WHERE course_id = ? AND source IN ('moodle', 'derived') AND stale = 0`, courseID)
	y.exec(`UPDATE edge SET stale = 1 WHERE source IN ('moodle', 'derived') AND stale = 0
		AND (src IN (SELECT id FROM node WHERE course_id = ?) OR dst IN (SELECT id FROM node WHERE course_id = ?))`, courseID, courseID)
}

// Commit marks derived topics without a live link stale (and live ones
// fresh) and writes the sync.
func (y *Sync) Commit() (Counts, error) {
	y.c.Stale += y.exec(`UPDATE node SET stale = 1 WHERE kind = 'topic' AND source = 'derived' AND stale = 0
		AND NOT EXISTS (SELECT 1 FROM edge e WHERE (e.dst = node.id OR e.src = node.id) AND e.stale = 0)`)
	y.exec(`UPDATE node SET stale = 0 WHERE kind = 'topic' AND stale = 1
		AND EXISTS (SELECT 1 FROM edge e WHERE (e.dst = node.id OR e.src = node.id) AND e.stale = 0)`)
	if y.err != nil {
		_ = y.tx.Rollback()
		return y.c, y.err
	}
	return y.c, y.tx.Commit()
}

// Agent writes

// node reads one node's kind and source.
func (s *Store) nodeKind(ctx context.Context, q querier, id string) (kind string, err error) {
	err = q.QueryRowContext(ctx, `SELECT kind FROM node WHERE id = ?`, id).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoNode
	}
	return kind, err
}

// AddTopic adds a topic by its name (the agent's): the existing topic of
// that key (also through an alias) when there is one.
func (s *Store) AddTopic(ctx context.Context, name string, now int64) (id string, created bool, err error) {
	key, label, ok := s.TopicKey(ctx, name)
	if !ok {
		return "", false, ErrTopic
	}
	id = TopicID(key)
	r, err := s.db.ExecContext(ctx, `INSERT INTO node(id, kind, label, norm, source, first_seen, last_seen) VALUES (?, 'topic', ?, ?, 'agent', ?, ?)
		ON CONFLICT(id) DO NOTHING`, id, label, key, now, now)
	if err != nil {
		return "", false, err
	}
	n, _ := r.RowsAffected()
	return id, n == 1, nil
}

// Link adds the agent's link: covers (material, a course or a task type
// to a topic), of_type (a task to its task type), prerequisite_of or same_topic_as (two topics). created is false when
// the link was there.
func (s *Store) Link(ctx context.Context, src, dst, kind string, confidence float64, reason string, now int64) (created bool, err error) {
	if src == dst {
		return false, ErrSelf
	}
	sk, err := s.nodeKind(ctx, s.db, src)
	if err != nil {
		return false, err
	}
	dk, err := s.nodeKind(ctx, s.db, dst)
	if err != nil {
		return false, err
	}
	switch {
	case kind == EdgeCovers && sk != KindTopic && dk == KindTopic:
	case kind == EdgeOfType && sk == KindTask && dk == KindTaskType:
	case (kind == EdgePrereq || kind == EdgeSame) && sk == KindTopic && dk == KindTopic:
	default:
		return false, ErrKind
	}
	if kind == EdgePrereq {
		var loop int
		if err := s.db.QueryRowContext(ctx, `WITH RECURSIVE after(id, d) AS (
				SELECT ?, 0 UNION SELECT e.dst, a.d + 1 FROM edge e JOIN after a ON e.src = a.id
				WHERE e.kind = 'prerequisite_of' AND e.stale = 0 AND a.d < 64)
			SELECT COUNT(*) FROM after WHERE id = ?`, dst, src).Scan(&loop); err != nil {
			return false, err
		}
		if loop > 0 {
			return false, ErrCycle
		}
	}
	confidence = min(max(confidence, 0), 1)
	r, err := s.db.ExecContext(ctx, `INSERT INTO edge(src, dst, kind, source, confidence, reason, first_seen, last_seen)
		VALUES (?, ?, ?, 'agent', ?, ?, ?, ?) ON CONFLICT(src, dst, kind) DO NOTHING`,
		src, dst, kind, confidence, clipRunes(strings.TrimSpace(reason), MaxReasonRunes), now, now)
	if err != nil {
		return false, err
	}
	n, _ := r.RowsAffected()
	return n == 1, nil
}

// Unlink removes a link the agent or the user added; a sync's link is
// refused (ErrNotOwn, ErrDerived). ok is false when there was no such link.
func (s *Store) Unlink(ctx context.Context, src, dst, kind string) (ok bool, err error) {
	var source string
	err = s.db.QueryRowContext(ctx, `SELECT source FROM edge WHERE src = ? AND dst = ? AND kind = ?`, src, dst, kind).Scan(&source)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, err
	case source != SourceAgent && source != SourceUser:
		return false, notOwn(source)
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM edge WHERE src = ? AND dst = ? AND kind = ?`, src, dst, kind)
	return err == nil, err
}

// AddAlias adds the agent's name of a topic in German (de) or English
// (en). A name that is another topic's (its key, or an alias of the
// shipped list or the agent's for another topic) is refused
// (ErrAliasTaken): the agent links the two with same_topic_as instead.
func (s *Store) AddAlias(ctx context.Context, term, topicID, lang string) error {
	if lang != "de" && lang != "en" {
		return ErrLang
	}
	var key string
	err := s.db.QueryRowContext(ctx, `SELECT norm FROM node WHERE id = ? AND kind = 'topic'`, topicID).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoNode
	}
	if err != nil {
		return err
	}
	k := s.norm(term)
	if k == "" {
		return ErrTopic
	}
	if k == key {
		return nil
	}
	var other int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM node WHERE kind = 'topic' AND norm = ? AND id != ?)
		+ (SELECT COUNT(*) FROM alias WHERE norm = ? AND canon != ?)`, k, topicID, k, key).Scan(&other); err != nil {
		return err
	}
	if other > 0 {
		return ErrAliasTaken
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO alias(norm, canon, lang, source) VALUES (?, ?, ?, 'agent')
		ON CONFLICT(norm) DO UPDATE SET canon = excluded.canon, lang = excluded.lang, source = 'agent'`, k, key, lang)
	return err
}

// KeepKind keeps a course's nodes of a kind and their links as they are:
// what they come from could not be read this time.
func (y *Sync) KeepKind(courseID int64, kind string) {
	y.exec(`UPDATE node SET last_seen = ? WHERE course_id = ? AND kind = ? AND stale = 0`, y.now, courseID, kind)
	y.exec(`UPDATE edge SET last_seen = ? WHERE stale = 0 AND dst IN (SELECT id FROM node WHERE course_id = ? AND kind = ?)`,
		y.now, courseID, kind)
}

// Courses are the ids of the live courses in the graph.
func (s *Store) Courses(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT course_id FROM node WHERE kind = 'course' AND stale = 0 AND course_id IS NOT NULL ORDER BY course_id`)
	return collect(rows, err, func(r *sql.Rows, id *int64) error { return r.Scan(id) })
}

// Get answers one node (ErrNoNode when there is none).
func (s *Store) Get(ctx context.Context, id string) (Item, error) {
	it, err := s.list(ctx, `SELECT `+itemCols+` FROM node n WHERE n.id = ?`, id)
	if err == nil && len(it) == 0 {
		err = ErrNoNode
	}
	if err != nil {
		return Item{}, err
	}
	return it[0], nil
}

// Write runs fn as one sync at time now and commits it.
func (s *Store) Write(ctx context.Context, now int64, fn func(y *Sync)) (Counts, error) {
	y, err := s.Begin(ctx, now)
	if err != nil {
		return Counts{}, err
	}
	fn(y)
	return y.Commit()
}
