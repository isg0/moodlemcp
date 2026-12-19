// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Item is a node as the queries answer it.
type Item struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	CourseID int64  `json:"courseId,omitempty"`
	URL      string `json:"url,omitempty"`
	// In is the label of the node that contains it (a heading's file, a
	// task's sheet).
	In     string `json:"in,omitempty"`
	Source string `json:"source,omitempty"`
	// Score counts what links to it (topics: the material covering it).
	Score int  `json:"score,omitempty"`
	Stale bool `json:"stale,omitempty"`
	// Due is a deadline's time (Unix seconds); answers show it as DueAt.
	Due int64 `json:"-"`
	// DueAt is Due in the user's time zone (FormatTime), set by the
	// caller that knows the zone.
	DueAt string `json:"due,omitempty"`
	// Points are a task's points; PointsSource where they were read
	// (TaskInfo.PointsSource).
	Points       float64 `json:"points,omitempty"`
	PointsSource string  `json:"pointsSource,omitempty"`
}

// sheetOf is the subquery of the file or activity node n is in: its
// nearest container up through headings ("%s" is the column to read).
const sheetOf = `(WITH RECURSIVE up(id, kind, label, d) AS (
		SELECT p.id, p.kind, p.label, 0 FROM edge c JOIN node p ON p.id = c.src WHERE c.dst = n.id AND c.kind = 'contains' AND c.stale = 0
		UNION SELECT p.id, p.kind, p.label, up.d + 1 FROM up JOIN edge c ON c.dst = up.id AND c.kind = 'contains' AND c.stale = 0
			JOIN node p ON p.id = c.src WHERE up.kind = 'heading' AND up.d < ` + maxDepthSQL + `)
	SELECT %s FROM up WHERE kind IN ('file', 'activity') ORDER BY d LIMIT 1)`

// maxDepthSQL bounds the walk up through nested headings.
const maxDepthSQL = "16"

// itemCols are the columns scanItems reads, from node n. In is the file
// or activity the node is in (through headings: a task anchored on a
// heading names its sheet), else its heading.
var itemCols = `n.id, n.kind, n.label, COALESCE(n.course_id, 0), n.url, n.source, n.stale,
	COALESCE(` + fmt.Sprintf(sheetOf, "label") + `, (SELECT p.label FROM edge c JOIN node p ON p.id = c.src WHERE c.dst = n.id
		AND c.kind = 'contains' AND p.kind = 'heading' LIMIT 1), ''),
	COALESCE(json_extract(n.props, '$.due'), 0), COALESCE(json_extract(n.props, '$.points'), 0),
	COALESCE(json_extract(n.props, '$.pointsSource'), '')`

// collect reads every row of a query with scan.
func collect[T any](rows *sql.Rows, err error, scan func(*sql.Rows, *T) error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// scanItems reads rows of itemCols and, with score, a last score column.
func scanItems(rows *sql.Rows, err error, score bool) ([]Item, error) {
	return collect(rows, err, func(r *sql.Rows, it *Item) error {
		dest := []any{&it.ID, &it.Kind, &it.Label, &it.CourseID, &it.URL, &it.Source, &it.Stale, &it.In, &it.Due, &it.Points, &it.PointsSource}
		if score {
			dest = append(dest, &it.Score)
		}
		return r.Scan(dest...)
	})
}

// list runs a query of itemCols.
func (s *Store) list(ctx context.Context, q string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	return scanItems(rows, err, false)
}

// scored runs a query of itemCols and a score.
func (s *Store) scored(ctx context.Context, q string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	return scanItems(rows, err, true)
}

// underCourse is the recursive walk of what a course contains.
const underCourse = `under(id) AS (SELECT ? UNION SELECT e.dst FROM edge e JOIN under u ON e.src = u.id
	WHERE e.kind = 'contains' AND e.stale = 0)`

// Topics are the topics a course covers (through anything it contains),
// those with the most material first.
func (s *Store) Topics(ctx context.Context, courseID int64, limit int) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE `+underCourse+`
		SELECT `+itemCols+`, COUNT(DISTINCT e.src) AS score
		FROM edge e JOIN under u ON e.src = u.id JOIN node n ON n.id = e.dst
		WHERE e.kind = 'covers' AND e.stale = 0 AND n.kind = 'topic' AND n.stale = 0
		GROUP BY n.id ORDER BY score DESC, n.label LIMIT ?`, "course:"+strconv.FormatInt(courseID, 10), limit)
	return scanItems(rows, err, true)
}

// ftsQuery makes an FTS5 query of words: each a quoted prefix, all of
// them needed. Empty when there is no word.
func ftsQuery(norm string) string {
	var parts []string
	for w := range strings.FieldsSeq(norm) {
		parts = append(parts, `"`+strings.ReplaceAll(w, `"`, "")+`"*`)
	}
	return strings.Join(parts, " ")
}

// Resolve finds the topics a text names: through the alias list and the
// folded key first, then the words of topic labels.
func (s *Store) Resolve(ctx context.Context, text string) ([]Item, error) {
	k := s.norm(text)
	if k == "" {
		return nil, nil
	}
	exact, err := s.list(ctx, `SELECT `+itemCols+` FROM node n WHERE n.kind = 'topic' AND n.norm = ?`,
		s.canon(ctx, s.db, k))
	if err != nil || len(exact) > 0 {
		return exact, err
	}
	return s.list(ctx, `SELECT `+itemCols+` FROM node_fts f JOIN node n ON n.n = f.rowid
		WHERE node_fts MATCH ? AND n.kind = 'topic' ORDER BY n.stale, f.rank LIMIT 10`, ftsQuery(k))
}

// sameGroup is the recursive walk of a topic's same_topic_as group.
const sameGroup = `grp(id) AS (SELECT ? UNION SELECT CASE WHEN e.src = g.id THEN e.dst ELSE e.src END
	FROM edge e JOIN grp g ON e.src = g.id OR e.dst = g.id WHERE e.kind = 'same_topic_as' AND e.stale = 0)`

// Material is what covers a topic.
type Material struct {
	Topic Item `json:"topic"`
	// Group is the topic and those marked the same topic.
	Group []Item `json:"group"`
	// Material covers any topic of the group, by course.
	Material []Item `json:"material"`
	// Prerequisites are the topics before it (prerequisite_of, walked
	// back), nearest first.
	Prerequisites []Item `json:"prerequisites,omitempty"`
}

// Material answers the material of a topic (by id).
func (s *Store) Material(ctx context.Context, topicID string, limit int) (Material, error) {
	var m Material
	top, err := s.list(ctx, `SELECT `+itemCols+` FROM node n WHERE n.id = ? AND n.kind = 'topic'`, topicID)
	if err == nil && len(top) == 0 {
		err = ErrNoNode
	}
	if err != nil {
		return m, err
	}
	m.Topic = top[0]
	m.Group, err = s.list(ctx, `WITH RECURSIVE `+sameGroup+`
		SELECT `+itemCols+` FROM grp JOIN node n ON n.id = grp.id ORDER BY n.id = ? DESC, n.label`, topicID, topicID)
	if err == nil {
		m.Material, err = s.list(ctx, `WITH RECURSIVE `+sameGroup+`
			SELECT DISTINCT `+itemCols+` FROM grp JOIN edge e ON e.dst = grp.id AND e.kind = 'covers' AND e.stale = 0
			JOIN node n ON n.id = e.src WHERE n.stale = 0
			ORDER BY n.course_id, n.kind, n.label LIMIT ?`, topicID, limit)
	}
	if err == nil {
		m.Prerequisites, err = s.prerequisites(ctx, topicID, limit)
	}
	return m, err
}

// prerequisites walks prerequisite_of back from a topic.
func (s *Store) prerequisites(ctx context.Context, topicID string, limit int) ([]Item, error) {
	return s.scored(ctx, `WITH RECURSIVE pre(id, d) AS (
			SELECT ?, 0 UNION SELECT e.src, p.d + 1 FROM edge e JOIN pre p ON e.dst = p.id
			WHERE e.kind = 'prerequisite_of' AND e.stale = 0 AND p.d < ?)
		SELECT `+itemCols+`, MIN(pre.d) AS score FROM pre JOIN node n ON n.id = pre.id WHERE pre.d > 0
		GROUP BY n.id ORDER BY score, n.label LIMIT ?`, topicID, maxDepth, limit)
}

// Overlap is a topic that several courses cover.
type Overlap struct {
	Topic   Item    `json:"topic"`
	Courses []int64 `json:"courses"`
	// Same are the other topics of its same_topic_as group.
	Same []string `json:"same,omitempty"`
}

// Overlap answers the topics covered in two or more courses (of courses;
// none: of all), a same_topic_as group counted as one topic.
func (s *Store) Overlap(ctx context.Context, courses []int64, limit int) ([]Overlap, error) {
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE
		cov(topic, course) AS (SELECT e.dst, m.course_id FROM edge e JOIN node m ON m.id = e.src
			WHERE e.kind = 'covers' AND e.stale = 0 AND m.stale = 0 AND m.course_id IS NOT NULL),
		closure(a, b) AS (SELECT id, id FROM node WHERE kind = 'topic' AND stale = 0
			UNION SELECT c.a, CASE WHEN e.src = c.b THEN e.dst ELSE e.src END FROM edge e JOIN closure c ON e.src = c.b OR e.dst = c.b
			WHERE e.kind = 'same_topic_as' AND e.stale = 0)
		SELECT c.a, cov.course, c.b FROM closure c JOIN cov ON cov.topic = c.b
		ORDER BY c.a`)
	type row struct {
		a, b   string
		course int64
	}
	found, err := collect(rows, err, func(r *sql.Rows, v *row) error { return r.Scan(&v.a, &v.course, &v.b) })
	if err != nil {
		return nil, err
	}
	type acc struct {
		courses []int64
		same    []string
	}
	byTopic := map[string]*acc{}
	var order []string
	for _, r := range found {
		a, b, course := r.a, r.b, r.course
		g := byTopic[a]
		if g == nil {
			g = &acc{}
			byTopic[a] = g
			order = append(order, a)
		}
		if len(courses) == 0 || slices.Contains(courses, course) {
			if !slices.Contains(g.courses, course) {
				g.courses = append(g.courses, course)
			}
		}
		if b != a && !slices.Contains(g.same, b) {
			g.same = append(g.same, b)
		}
	}
	var out []Overlap
	for _, a := range order {
		g := byTopic[a]
		// A group answers once: through its smallest id.
		if len(g.courses) < 2 || slices.ContainsFunc(g.same, func(b string) bool { return b < a }) {
			continue
		}
		it, err := s.Get(ctx, a)
		if err != nil {
			return nil, err
		}
		slices.Sort(g.courses)
		slices.Sort(g.same)
		out = append(out, Overlap{Topic: it, Courses: g.courses, Same: g.same})
	}
	slices.SortStableFunc(out, func(x, y Overlap) int { return len(y.Courses) - len(x.Courses) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Practice is what to practice for a course's exam.
type Practice struct {
	// Rules are the exam rules found in the course.
	Rules []Item `json:"rules"`
	// Deadlines are the course's deadlines from now on, soonest first.
	Deadlines []Item `json:"deadlines"`
	// Topics, most practiced material first.
	Topics []PracticeTopic `json:"topics"`
}

// PracticeTopic is one topic to practice.
type PracticeTopic struct {
	Topic Item `json:"topic"`
	// Material is the sheets, tasks and quizzes on it first.
	Material      []Item `json:"material"`
	Prerequisites []Item `json:"prerequisites,omitempty"`
}

// Practice answers what to practice for a course's exam: its exam rules,
// its open deadlines, and its topics ranked by the exercises on them
// (material marked practice counts three times).
func (s *Store) Practice(ctx context.Context, courseID, now int64, limit int) (Practice, error) {
	var p Practice
	var err error
	cid := "course:" + strconv.FormatInt(courseID, 10)
	p.Rules, err = s.list(ctx, `SELECT `+itemCols+` FROM node n
		WHERE n.course_id = ? AND n.kind = 'exam_rule' AND n.stale = 0 ORDER BY n.label LIMIT ?`, courseID, limit)
	if err == nil {
		p.Deadlines, err = s.list(ctx, `SELECT `+itemCols+` FROM node n
			WHERE n.course_id = ? AND n.kind = 'deadline' AND n.stale = 0 AND json_extract(n.props, '$.due') >= ?
			ORDER BY json_extract(n.props, '$.due') LIMIT ?`, courseID, now, limit)
	}
	if err != nil {
		return p, err
	}
	topics, err := s.scored(ctx, `WITH RECURSIVE `+underCourse+`
		SELECT `+itemCols+`, SUM(CASE WHEN json_extract(m.props, '$.practice') THEN 3 ELSE 1 END) AS score
		FROM edge e JOIN under u ON e.src = u.id JOIN node m ON m.id = e.src JOIN node n ON n.id = e.dst
		WHERE e.kind = 'covers' AND e.stale = 0 AND n.kind = 'topic' AND n.stale = 0
		GROUP BY n.id ORDER BY score DESC, n.label LIMIT ?`, cid, limit)
	if err != nil {
		return p, err
	}
	for _, t := range topics {
		pt := PracticeTopic{Topic: t}
		if err == nil {
			pt.Material, err = s.list(ctx, `WITH RECURSIVE `+underCourse+`
				SELECT `+itemCols+` FROM edge e JOIN under u ON e.src = u.id JOIN node n ON n.id = e.src
				WHERE e.kind = 'covers' AND e.dst = ? AND e.stale = 0 AND n.stale = 0
				ORDER BY COALESCE(json_extract(n.props, '$.practice'), 0) DESC, n.label LIMIT 5`, cid, t.ID)
		}
		if err == nil {
			pt.Prerequisites, err = s.prerequisites(ctx, t.ID, 5)
		}
		p.Topics = append(p.Topics, pt)
	}
	return p, err
}

// Link is a neighbor of a node. Dir and Kind are its group's (LinkGroup).
type Link struct {
	// Dir is out (the node links to it) or in.
	Dir    string  `json:"-"`
	Kind   string  `json:"-"`
	Source string  `json:"source"`
	Reason string  `json:"reason,omitempty"`
	Conf   float64 `json:"confidence"`
	Node   Item    `json:"node"`
}

// LinkGroup are the links of a node of one direction (Dir: out or in),
// edge kind and kind of linked node, so that a file's tasks show beside
// its many headings. Total counts them, Links holds the first of them
// (live ones first) and More the rest.
type LinkGroup struct {
	Dir      string `json:"dir"`
	Kind     string `json:"kind"`
	NodeKind string `json:"nodeKind"`
	Total    int    `json:"total"`
	More     int    `json:"more,omitempty"`
	Links    []Link `json:"links"`
}

// edgeRow is a link of a node as Neighbors reads it: the linked node's
// kind, course, stale mark, label and position (a figure's page, a
// heading's first page; 0 for none).
type edgeRow struct {
	link     Link
	nodeKind string
	courseID int64
	stale    bool
	label    string
	pos      int
}

// compareLinks orders links by group (direction, edge kind, node kind),
// live ones first, then in document order: by position where both have
// one, then by id (a heading's id ends in its outline index); else by
// label, numbers by their value ("Task 2" before "Task 10").
func compareLinks(a, b edgeRow) int {
	if c := cmp.Or(-cmp.Compare(a.link.Dir, b.link.Dir), cmp.Compare(a.link.Kind, b.link.Kind), cmp.Compare(a.nodeKind, b.nodeKind),
		cmp.Compare(b2i(a.stale), b2i(b.stale))); c != 0 {
		return c
	}
	if a.pos > 0 && b.pos > 0 {
		return cmp.Or(cmp.Compare(a.pos, b.pos), naturalCompare(a.link.Node.ID, b.link.Node.ID))
	}
	return cmp.Or(naturalCompare(a.label, b.label), naturalCompare(a.link.Node.ID, b.link.Node.ID))
}

// naturalCompare compares strings with their runs of digits by value:
// "#2" before "#10".
func naturalCompare(a, b string) int {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if c := cmp.Or(cmp.Compare(len(na), len(nb)), cmp.Compare(na, nb)); c != 0 {
				return c
			}
			a, b = a[da:], b[db:]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return cmp.Compare(ra, rb)
		}
		a, b = a[sa:], b[sb:]
	}
	return cmp.Compare(len(a), len(b))
}

// digitRun is the length of the ASCII digits s starts with.
func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// Neighbors answers a node and its links (stale ones too) in groups
// (LinkGroup), at most perGroup links a group. keep, when set, tells
// which courses' nodes count (a node of no course always does); the
// others are left out of the links and the totals.
func (s *Store) Neighbors(ctx context.Context, id string, perGroup int, keep func(courseID int64) bool) (Item, []LinkGroup, error) {
	self, err := s.Get(ctx, id)
	if err != nil {
		return Item{}, nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT x.dir, x.kind, x.source, x.reason, x.confidence, x.other, COALESCE(n.kind, ''),
		COALESCE(n.course_id, 0), COALESCE(n.stale, 0), COALESCE(n.label, ''),
		COALESCE(json_extract(n.props, '$.page'), json_extract(n.props, '$.from'), 0) FROM (
			SELECT 'out' AS dir, e.kind, e.source, e.reason, e.confidence, e.dst AS other FROM edge e WHERE e.src = ?
			UNION ALL SELECT 'in', e.kind, e.source, e.reason, e.confidence, e.src FROM edge e WHERE e.dst = ?) x
		LEFT JOIN node n ON n.id = x.other`, id, id)
	all, err := collect(rows, err, func(r *sql.Rows, e *edgeRow) error {
		l := &e.link
		return r.Scan(&l.Dir, &l.Kind, &l.Source, &l.Reason, &l.Conf, &l.Node.ID, &e.nodeKind, &e.courseID, &e.stale, &e.label, &e.pos)
	})
	if err != nil {
		return self, nil, err
	}
	slices.SortFunc(all, compareLinks)
	var groups []LinkGroup
	for _, e := range all {
		if keep != nil && e.courseID != 0 && !keep(e.courseID) {
			continue
		}
		n := len(groups)
		if n == 0 || groups[n-1].Dir != e.link.Dir || groups[n-1].Kind != e.link.Kind || groups[n-1].NodeKind != e.nodeKind {
			groups = append(groups, LinkGroup{Dir: e.link.Dir, Kind: e.link.Kind, NodeKind: e.nodeKind, Links: []Link{}})
			n++
		}
		g := &groups[n-1]
		g.Total++
		if len(g.Links) >= perGroup {
			g.More++
			continue
		}
		l := e.link
		if l.Node, err = s.Get(ctx, l.Node.ID); err != nil {
			return self, nil, err
		}
		g.Links = append(g.Links, l)
	}
	return self, groups, nil
}

// Search finds nodes by any of the words of their labels (FTS5, word
// prefixes): those with all the words first, then live ones first. With
// courses, only the nodes of those courses, and the nodes of no course
// (topics, task types) a node of those courses links to or from.
func (s *Store) Search(ctx context.Context, text string, limit int, courses ...int64) ([]Item, error) {
	all := ftsQuery(s.norm(text))
	if all == "" {
		return nil, nil
	}
	// Any word, but not a lone letter or digit ("ha_1_l" folds to "ha 1
	// l"), which would match nearly every node.
	var words []string
	for w := range strings.FieldsSeq(s.norm(text)) {
		if utf8.RuneCountInString(w) > 1 {
			words = append(words, ftsQuery(w))
		}
	}
	anyWord := cmp.Or(strings.Join(words, " OR "), all)
	args := []any{anyWord}
	scope := ""
	if len(courses) > 0 {
		// in holds only "?" placeholders; the ids go in args.
		in, ids := courseList(courses)
		scope = ` AND (n.course_id IN (` + in + `) OR n.course_id IS NULL AND EXISTS (SELECT 1 FROM edge e JOIN node m
			ON m.id = CASE WHEN e.src = n.id THEN e.dst ELSE e.src END
			WHERE (e.src = n.id OR e.dst = n.id) AND e.stale = 0 AND m.course_id IN (` + in + `)))`
		args = append(append(args, ids...), ids...)
	}
	args = append(args, all, limit)
	return s.list(ctx, `SELECT `+itemCols+` FROM node_fts f JOIN node n ON n.n = f.rowid
		WHERE node_fts MATCH ?`+scope+` ORDER BY n.n NOT IN (SELECT rowid FROM node_fts WHERE node_fts MATCH ?), n.stale, f.rank LIMIT ?`,
		args...)
}

// Stats counts the live nodes by kind and the live edges by kind.
type Stats struct {
	Nodes map[string]int `json:"nodes"`
	Edges map[string]int `json:"edges"`
	// Stale counts the stale nodes.
	Stale int `json:"stale"`
}

// Stats answers the counts.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	st := Stats{Nodes: map[string]int{}, Edges: map[string]int{}}
	for _, q := range []struct {
		sql string
		m   map[string]int
	}{
		{`SELECT kind, COUNT(*) FROM node WHERE stale = 0 GROUP BY kind`, st.Nodes},
		{`SELECT kind, COUNT(*) FROM edge WHERE stale = 0 GROUP BY kind`, st.Edges},
		{`SELECT 'stale', COUNT(*) FROM node WHERE stale = 1`, map[string]int{}},
	} {
		rows, err := s.db.QueryContext(ctx, q.sql)
		type count struct {
			k string
			n int
		}
		got, err := collect(rows, err, func(r *sql.Rows, c *count) error { return r.Scan(&c.k, &c.n) })
		if err != nil {
			return st, err
		}
		for _, c := range got {
			q.m[c.k] = c.n
			if c.k == "stale" {
				st.Stale = c.n
			}
		}
	}
	return st, nil
}

// Snapshot reads the graph (stale nodes and edges only with stale; a
// stale figure always, its file changed since it was described): all
// of it, or with courseID what the course contains and the topics it
// covers.
func (s *Store) Snapshot(ctx context.Context, courseID int64, stale bool) ([]Node, []Edge, error) {
	// A stale figure stays: its file changed, and its note says so.
	live := " AND (n.stale = 0 OR n.kind = 'figure')"
	if stale {
		live = ""
	}
	q := `SELECT n.id, n.kind, n.label, n.norm, COALESCE(n.course_id, 0), n.url, n.props, n.source, n.first_seen, n.last_seen, n.stale
		FROM node n WHERE 1 = 1` + live + ` ORDER BY n.kind, n.course_id, n.label, n.id`
	args := []any{}
	if courseID > 0 {
		q = `WITH RECURSIVE under(id) AS (SELECT ? UNION SELECT e.dst FROM edge e JOIN under u ON e.src = u.id WHERE e.kind = 'contains'),
			near(id) AS (SELECT id FROM under UNION SELECT e.dst FROM edge e JOIN under u ON e.src = u.id
				WHERE e.kind IN ('covers', 'has_deadline', 'of_type')),
			keep(id) AS (SELECT id FROM near UNION SELECT e.dst FROM edge e JOIN near t ON e.src = t.id JOIN node n ON n.id = t.id
				WHERE n.kind = 'task_type' AND e.kind = 'covers')
			SELECT n.id, n.kind, n.label, n.norm, COALESCE(n.course_id, 0), n.url, n.props, n.source, n.first_seen, n.last_seen, n.stale
			FROM node n JOIN keep k ON k.id = n.id WHERE 1 = 1` + live + ` ORDER BY n.kind, n.course_id, n.label, n.id`
		args = append(args, "course:"+strconv.FormatInt(courseID, 10))
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	nodes, err := collect(rows, err, func(r *sql.Rows, n *Node) error {
		var props string
		err := r.Scan(&n.ID, &n.Kind, &n.Label, &n.Norm, &n.CourseID, &n.URL, &props, &n.Source, &n.FirstSeen, &n.LastSeen, &n.Stale)
		_ = json.Unmarshal([]byte(props), &n.Props)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	in := map[string]bool{}
	for _, n := range nodes {
		in[n.ID] = true
	}
	rows, err = s.db.QueryContext(ctx, `SELECT src, dst, kind, source, confidence, reason, stale FROM edge
		WHERE stale = 0 OR ? ORDER BY src, kind, dst`, stale)
	edges, err := collect(rows, err, func(r *sql.Rows, e *Edge) error {
		return r.Scan(&e.Src, &e.Dst, &e.Kind, &e.Source, &e.Confidence, &e.Reason, &e.Stale)
	})
	edges = slices.DeleteFunc(edges, func(e Edge) bool { return !in[e.Src] || !in[e.Dst] })
	return nodes, edges, err
}
