// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/isg0/moodlemcp/graph"
)

// moodle_graph_query

// Questions of moodle_graph_query.
const (
	askTopics   = "topics"
	askMaterial = "material"
	askOverlap  = "overlap"
	askPractice = "practice"
	askNode     = "node"
	askSearch   = "search"
	askStats    = "stats"
	askTypes    = "task_types"
)

const (
	defaultGraphLimit = 30
	maxGraphLimit     = 100
	// nodeGroupLimit caps the links of each group a node answers
	// (limit sets it).
	nodeGroupLimit = 10
)

type graphQueryIn struct {
	Ask       string  `json:"ask"`
	CourseID  int64   `json:"courseId,omitempty"`
	CourseIDs []int64 `json:"courseIds,omitempty"`
	Topic     string  `json:"topic,omitempty"`
	ID        string  `json:"id,omitempty"`
	Text      string  `json:"text,omitempty"`
	Limit     int     `json:"limit,omitempty"`
	Detail    string  `json:"detail,omitempty"`
}

type graphQueryOut struct {
	zoned
	answerMeta
	Ask    string       `json:"ask"`
	Topics []graph.Item `json:"topics,omitempty"`
	// Material answers material; OtherMatches are the other topics the
	// name matched.
	Material     *graph.Material `json:"material,omitempty"`
	OtherMatches []graph.Item    `json:"otherMatches,omitempty"`
	Overlap      []graph.Overlap `json:"overlap,omitempty"`
	Practice     *graph.Practice `json:"practice,omitempty"`
	Node         *graph.Item     `json:"node,omitempty"`
	// Figure is a figure node's page, kind, full text and stale mark.
	Figure *graph.Figure `json:"figure,omitempty"`
	// Links are the node's links by direction, edge and node kind.
	Links []graph.LinkGroup `json:"links,omitempty"`
	Hits  []graph.Item      `json:"hits,omitempty"`
	Stats *graph.Stats      `json:"stats,omitempty"`
	// TaskTypes answers task_types: per course, and combined.
	TaskTypes *graph.TaskTypes `json:"taskTypes,omitempty"`
	Note      string           `json:"note,omitempty"`
}

func (k *kit) graphQueryTool() *Tool {
	schema := obj(map[string]any{
		"ask": map[string]any{"type": "string", "enum": []string{askTopics, askMaterial, askOverlap, askPractice, askNode, askSearch, askStats, askTypes},
			"description": "topics, practice: of courseId; material: of topic; overlap: shared topics; node: id, links; search: text, in courseId(s); task_types: per course"},
		"courseId": courseIDProp,
		"courseIds": map[string]any{"type": "array", "description": "overlap, search: only these; task_types: also these",
			"items": map[string]any{"type": "integer", "minimum": 1}},
		"topic":  strProp("topic id or name", 2, 200),
		"id":     strProp("node id", 3, 400),
		"text":   strProp("words (any)", 2, 200),
		"limit":  intProp("most items (default 30; node: 10 a group)", 1, maxGraphLimit),
		"detail": detailProp(),
	}, "ask")
	return graphTool(k, ToolGraphQuery, "Query the course graph",
		"Ask the local course graph (after moodle_graph_sync).",
		schema, Annotations{ReadOnly: true, Idempotent: true}, outSchema[graphQueryOut](), func(c *call, st *graph.Store, in graphQueryIn) (any, error) {
			v, err := c.graphQuery(st, in, k.now().Unix())
			if err != nil {
				return nil, err
			}
			v.dueAt(c.graphZone(st))
			return c.withZone(*v), nil
		})
}

// errGraphNeeds names the argument a question needs.
func errGraphNeeds(ask, arg string) error { return inputError("ask " + ask + " needs " + arg) }

var errNoTopic = inputError("no topic of that name in the graph; ask topics or search, add it with moodle_graph_write, or sync first")

// Notes of an empty answer.
const (
	noteNoTopics  = "No topics for this course in the graph: run moodle_graph_sync first, or its section names and headings name none."
	noteNoOverlap = "No topic appears in two courses; add same_topic_as links or aliases with moodle_graph_write, or sync more courses."
	noteNoHits    = "Nothing in the graph matches; try fewer or other words, or run moodle_graph_sync first."
	noteNoTypes   = "No task types for these courses yet: add tasks and task types with moodle_graph_write."
	noteNoPoints  = "No task here has recorded points, so every share is 0: shares come from points only. Record points " +
		"(with pointsSource) with moodle_graph_write."
)

// dueAt writes the deadlines' times in loc.
func (o *graphQueryOut) dueAt(loc *time.Location) {
	set := func(l []graph.Item) {
		for i := range l {
			if l[i].Due > 0 {
				l[i].DueAt = graph.FormatTime(l[i].Due, loc)
			}
		}
	}
	set(o.Topics)
	set(o.OtherMatches)
	set(o.Hits)
	if o.Node != nil {
		if o.Node.Due > 0 {
			o.Node.DueAt = graph.FormatTime(o.Node.Due, loc)
		}
	}
	for _, g := range o.Links {
		for i := range g.Links {
			if d := g.Links[i].Node.Due; d > 0 {
				g.Links[i].Node.DueAt = graph.FormatTime(d, loc)
			}
		}
	}
	if m := o.Material; m != nil {
		set(m.Group)
		set(m.Material)
		set(m.Prerequisites)
	}
	if p := o.Practice; p != nil {
		set(p.Rules)
		set(p.Deadlines)
	}
	if o.TaskTypes != nil {
		for _, ct := range o.TaskTypes.Courses {
			for _, tt := range ct.Types {
				set(tt.Examples)
			}
		}
	}
}

func (c *call) graphQuery(st *graph.Store, in graphQueryIn, now int64) (*graphQueryOut, error) {
	limit := cmp.Or(in.Limit, defaultGraphLimit)
	out := graphQueryOut{Ask: in.Ask}
	var err error
	switch in.Ask {
	case askTopics, askPractice:
		if in.CourseID <= 0 {
			return nil, errGraphNeeds(in.Ask, "courseId")
		}
		if err := c.allowed(in.CourseID); err != nil {
			return nil, err
		}
		if in.Ask == askTopics {
			out.Topics, err = st.Topics(c.ctx, in.CourseID, limit)
			out.Topics = nonNil(out.Topics)
			if len(out.Topics) == 0 {
				out.Note = noteNoTopics
			}
			break
		}
		var p graph.Practice
		p, err = st.Practice(c.ctx, in.CourseID, now, limit)
		out.Practice = &p
		if len(p.Topics) == 0 {
			out.Note = noteNoTopics
		}
	case askMaterial:
		err = c.graphMaterial(st, in.Topic, limit, &out)
	case askOverlap:
		out.Overlap, err = c.graphOverlap(st, in.CourseIDs, limit)
		out.Overlap = nonNil(out.Overlap)
		if len(out.Overlap) == 0 {
			out.Note = noteNoOverlap
		}
	case askTypes:
		err = c.graphTaskTypes(st, in, limit, &out)
	case askNode:
		if in.ID == "" {
			return nil, errGraphNeeds(in.Ask, "id")
		}
		var n graph.Item
		n, out.Links, err = st.Neighbors(c.ctx, in.ID, cmp.Or(in.Limit, nodeGroupLimit), func(course int64) bool {
			return c.graphAllowed(graph.Item{CourseID: course})
		})
		if err == nil && !c.graphAllowed(n) {
			err, out.Links = graph.ErrNoNode, nil
		}
		out.Node = &n
		if err == nil && n.Kind == graph.KindFigure {
			var f graph.Figure
			if f, err = st.GetFigure(c.ctx, n.ID); err == nil {
				out.Figure = &f
			}
		}
	case askSearch:
		if in.Text == "" {
			return nil, errGraphNeeds(in.Ask, "text")
		}
		var courses []int64
		courses, err = c.graphCourses(in)
		if err != nil {
			return nil, err
		}
		out.Hits, err = st.Search(c.ctx, in.Text, limit, courses...)
		out.Hits = c.graphKeep(out.Hits)
		if len(out.Hits) == 0 {
			out.Note = noteNoHits
		}
	default:
		var s graph.Stats
		s, err = st.Stats(c.ctx)
		out.Stats = &s
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// graphCourses are courseId and courseIds, each allowed by the policy.
func (c *call) graphCourses(in graphQueryIn) ([]int64, error) {
	ids := slices.Clone(in.CourseIDs)
	if in.CourseID > 0 {
		ids = append(ids, in.CourseID)
	}
	for _, id := range ids {
		if err := c.allowed(id); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// graphTaskTypes answers the task types of courseId and courseIds (the
// same course of earlier semesters), each course allowed by the policy.
func (c *call) graphTaskTypes(st *graph.Store, in graphQueryIn, limit int, out *graphQueryOut) error {
	if in.CourseID <= 0 && len(in.CourseIDs) == 0 {
		return errGraphNeeds(askTypes, "courseId")
	}
	ids, err := c.graphCourses(in)
	if err != nil {
		return err
	}
	tt, err := st.TaskTypes(c.ctx, ids, limit, wantsFull(in.Detail))
	if err != nil {
		return err
	}
	out.TaskTypes = &tt
	typed, scored := false, false
	for _, ct := range tt.Courses {
		typed = typed || len(ct.Types) > 0
		scored = scored || ct.Sheets+ct.Exams > 0
	}
	switch {
	case !typed:
		out.Note = noteNoTypes
	case !scored:
		out.Note = noteNoPoints
	}
	return nil
}

// nonNil is an empty list for nil.
func nonNil[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

// graphAllowed tells whether the policy allows a node's course (topics
// belong to no course).
func (c *call) graphAllowed(it graph.Item) bool {
	return it.CourseID == 0 || c.p.CourseAllowed(c.ctx, it.CourseID)
}

// graphKeep drops the items of courses the policy does not allow.
func (c *call) graphKeep(items []graph.Item) []graph.Item {
	return nonNil(slices.DeleteFunc(items, func(it graph.Item) bool { return !c.graphAllowed(it) }))
}

func (c *call) graphMaterial(st *graph.Store, topic string, limit int, out *graphQueryOut) error {
	if topic == "" {
		return errGraphNeeds(askMaterial, "topic")
	}
	id := topic
	if !strings.HasPrefix(topic, graph.KindTopic+":") {
		found, err := st.Resolve(c.ctx, topic)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return errNoTopic
		}
		id, out.OtherMatches = found[0].ID, found[1:]
	}
	m, err := st.Material(c.ctx, id, limit)
	if errors.Is(err, graph.ErrNoNode) {
		return errNoTopic
	}
	if err != nil {
		return err
	}
	m.Material = c.graphKeep(m.Material)
	out.Material = &m
	return nil
}

// graphOverlap is the overlap among the courses the policy allows.
func (c *call) graphOverlap(st *graph.Store, courses []int64, limit int) ([]graph.Overlap, error) {
	all, err := st.Overlap(c.ctx, courses, maxGraphLimit*4)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for _, o := range all {
		ids = append(ids, o.Courses...)
	}
	ok, err := c.allowedSet(ids)
	if err != nil {
		return nil, err
	}
	var out []graph.Overlap
	for _, o := range all {
		o.Courses = slices.DeleteFunc(o.Courses, func(id int64) bool { return !ok[id] })
		if len(o.Courses) >= 2 && len(out) < limit {
			out = append(out, o)
		}
	}
	return out, nil
}

// moodle_graph_write

// Operations of moodle_graph_write.
const (
	opTopic  = "topic"
	opLink   = "link"
	opUnlink = "unlink"
	opAlias  = "alias"
	opTask   = "task"
	opType   = "task_type"
	opRemove = "remove"
	opFigure = "figure"
)

// maxGraphChanges caps the changes of one call.
const maxGraphChanges = 50

type graphChange struct {
	Op         string   `json:"op"`
	Label      string   `json:"label,omitempty"`
	From       string   `json:"from,omitempty"`
	To         string   `json:"to,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Confidence *float64 `json:"confidence,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Term       string   `json:"term,omitempty"`
	Topic      string   `json:"topic,omitempty"`
	Lang       string   `json:"lang,omitempty"`
	Points     float64  `json:"points,omitempty"`
	// Doc, Graded and PointsSource of a task (graph.TaskInfo).
	Doc          string `json:"doc,omitempty"`
	Graded       *bool  `json:"graded,omitempty"`
	PointsSource string `json:"pointsSource,omitempty"`
	// Type and Topics of a task: its task type and the type's topics,
	// each an id or a name (a name creates the node).
	Type   string   `json:"type,omitempty"`
	Topics []string `json:"topics,omitempty"`
	// Page and Text of a figure (its kind in Kind).
	Page int    `json:"page,omitempty"`
	Text string `json:"text,omitempty"`
}

type graphWriteIn struct {
	Changes []graphChange `json:"changes"`
}

type graphResult struct {
	Op      string `json:"op"`
	OK      bool   `json:"ok"`
	ID      string `json:"id,omitempty"`
	Created bool   `json:"created,omitempty"`
	// Removed: unlink or remove removed the link or node (false: there
	// was none); Links counts the links remove took with the node.
	Removed bool `json:"removed,omitempty"`
	Links   int  `json:"links,omitempty"`
	// Type and Topics: the ids a task was linked to. Replaced: the types
	// a task had before (a list; a task has one type), or true for a
	// figure whose text was replaced.
	Type     string   `json:"type,omitempty"`
	Topics   []string `json:"topics,omitempty"`
	Replaced any      `json:"replaced,omitempty"`
	// Sidecar: whether the Markdown sidecar of the figure's file was
	// written again (every figure write, a figure's remove).
	Sidecar *bool `json:"sidecar,omitempty"`
	// Note: a figure saved without a check of its page.
	Note string `json:"note,omitempty"`
	// Moved: the task was on another anchor of its file before; Merged
	// counts the copies of it (the same name in the same file) merged
	// into it.
	Moved  bool   `json:"moved,omitempty"`
	Merged int    `json:"merged,omitempty"`
	Error  string `json:"error,omitempty"`
}

type graphWriteOut struct {
	answerMeta
	File    string        `json:"file"`
	Applied int           `json:"applied"`
	Results []graphResult `json:"results"`
}

func (k *kit) graphWriteTool() *Tool {
	change := obj(map[string]any{
		"op":    map[string]any{"type": "string", "enum": []string{opTopic, opLink, opUnlink, opAlias, opType, opTask, opRemove, opFigure}},
		"label": strProp("name", 2, 200),
		"from":  strProp("node id; task: its sheet; figure: file", 3, 400),
		"to":    strProp("node id", 3, 400),
		"kind": map[string]any{"type": "string", "enum": append([]string{graph.EdgeCovers, graph.EdgePrereq, graph.EdgeSame, graph.EdgeOfType},
			graph.FigureKinds...), "description": "covers: to topic; of_type: task to type; else topic to topic"},
		"page":         map[string]any{"type": "integer", "minimum": 1},
		"text":         map[string]any{"type": "string", "maxLength": graph.MaxFigureBytes, "description": "figure: plain text"},
		"type":         strProp("task: type id or name", 2, 400),
		"topics":       map[string]any{"type": "array", "maxItems": 10, "description": "task: its type's topics", "items": map[string]any{"type": "string"}},
		"points":       map[string]any{"type": "number", "minimum": 0},
		"pointsSource": map[string]any{"type": "string", "enum": []string{graph.PointsDocument, graph.PointsAssignment}},
		"doc":          map[string]any{"type": "string", "enum": graph.Docs, "description": "task: its document"},
		"graded":       boolProp("task earns a grade"),
		"confidence":   map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		"reason":       strProp("why (source)", 1, graph.MaxReasonRunes),
		"term":         strProp("alias: other name", 2, 200),
		"topic":        strProp("alias: topic id", 3, 400),
		"lang": map[string]any{"type": "string", "enum": []string{"de", "en"},
			"description": "required for alias"},
	}, "op")
	schema := obj(map[string]any{"changes": map[string]any{"type": "array", "minItems": 1, "maxItems": maxGraphChanges, "items": change}}, "changes")
	return graphTool(k, ToolGraphWrite, "Add topics and links to the course graph",
		"Add to the local course graph (not Moodle): topics, task types, tasks, links, aliases, figures; unlink/remove undo only these.",
		schema, Annotations{Idempotent: true}, outSchema[graphWriteOut](), func(c *call, st *graph.Store, in graphWriteIn) (any, error) {
			return c.graphWrite(k, st, in, k.now().Unix())
		})
}

func (c *call) graphWrite(k *kit, st *graph.Store, in graphWriteIn, now int64) (any, error) {
	out := graphWriteOut{File: graphPath, Results: []graphResult{}}
	for _, ch := range in.Changes {
		r := graphResult{Op: ch.Op}
		var err error
		switch ch.Op {
		case opTopic:
			r.ID, r.Created, err = st.AddTopic(c.ctx, ch.Label, now)
		case opType:
			r.ID, r.Created, err = st.AddTaskType(c.ctx, ch.Label, now)
		case opTask:
			err = c.graphTask(st, ch, now, &r)
		case opRemove:
			var source string
			if source, err = c.graphRemove(st, ch, &r); err == nil && r.Removed && source != "" {
				r.Sidecar = new(c.figureSidecars(k, st, source))
			}
		case opFigure:
			var source string
			if source, err = c.graphFigure(k, st, ch, now, &r); err == nil {
				r.Sidecar = new(c.figureSidecars(k, st, source))
			}
		case opLink, opUnlink:
			err = c.graphNodesAllowed(st, ch.From, ch.To)
			switch {
			case err != nil:
			case ch.Op == opLink:
				r.Created, err = st.Link(c.ctx, ch.From, ch.To, ch.Kind, *cmp.Or(ch.Confidence, new(1.0)), ch.Reason, now)
			default:
				r.Removed, err = st.Unlink(c.ctx, ch.From, ch.To, ch.Kind)
			}
		default:
			err = st.AddAlias(c.ctx, ch.Term, ch.Topic, ch.Lang)
		}
		if err != nil {
			r.Error = PublicError(graphError(err))
		} else {
			r.OK = true
			out.Applied++
		}
		out.Results = append(out.Results, r)
	}
	return out, nil
}

// errTopicsNeedType refuses topics on a task without its type: they are
// the type's topics.
var errTopicsNeedType = inputError("topics need type: they are linked to the task type")

// graphTask adds a task and, with type and topics, links it to its task
// type and that type to the topics. Every part is checked before
// anything is written.
func (c *call) graphTask(st *graph.Store, ch graphChange, now int64, r *graphResult) error {
	if err := c.graphNodesAllowed(st, ch.From); err != nil {
		return err
	}
	if ch.Type == "" && len(ch.Topics) > 0 {
		return errTopicsNeedType
	}
	var typeID string
	var err error
	if ch.Type != "" {
		if typeID, err = c.graphRef(st, ch.Type, graph.KindTaskType, graph.ErrTaskType); err != nil {
			return err
		}
	}
	topics := make([]string, len(ch.Topics))
	for i, t := range ch.Topics {
		if topics[i], err = c.graphRef(st, t, graph.KindTopic, graph.ErrTopic); err != nil {
			return err
		}
	}
	info := graph.TaskInfo{Points: ch.Points, Doc: ch.Doc, Graded: ch.Graded, PointsSource: ch.PointsSource}
	w, err := st.AddTask(c.ctx, ch.From, ch.Label, info, now)
	r.ID, r.Created, r.Moved, r.Merged = w.ID, w.Created, w.Moved, w.Merged
	if err != nil || ch.Type == "" {
		return err
	}
	if typeID == "" {
		typeID, _, err = st.AddTaskType(c.ctx, ch.Type, now)
	}
	if err == nil {
		var was []string
		if was, err = st.SetType(c.ctx, r.ID, typeID, ch.Reason, now); len(was) > 0 {
			r.Replaced = was
		}
	}
	r.Type = typeID
	for i, t := range ch.Topics {
		if err == nil && topics[i] == "" {
			topics[i], _, err = st.AddTopic(c.ctx, t, now)
		}
		if err == nil {
			_, err = st.Link(c.ctx, typeID, topics[i], graph.EdgeCovers, *cmp.Or(ch.Confidence, new(1.0)), ch.Reason, now)
		}
	}
	r.Topics = topics
	return err
}

// errRemoveNeeds: remove names its node.
var errRemoveNeeds = inputError("remove needs from (a node id) or label (a task type's or topic's name)")

// graphRemove removes a node the agent or the user wrote: from names it
// by id, else label by the name of a task type, else of a topic. For a
// figure it answers its file's path on Moodle (source).
func (c *call) graphRemove(st *graph.Store, ch graphChange, r *graphResult) (source string, err error) {
	id := ch.From
	if id == "" {
		key, _, ok := st.TopicKey(c.ctx, ch.Label)
		if !ok {
			return "", errRemoveNeeds
		}
		id = graph.TaskTypeID(key)
		if _, err := st.Get(c.ctx, id); err != nil {
			id = graph.TopicID(key)
		}
	}
	if it, err := st.Get(c.ctx, id); err == nil && !c.graphAllowed(it) {
		return "", graph.ErrNoNode
	}
	if f, err := st.GetFigure(c.ctx, id); err == nil {
		source = f.Source
	}
	r.ID = id
	r.Removed, r.Links, err = st.Remove(c.ctx, id)
	return source, err
}

// graphRef is the node ref names: an existing node's id, which must be
// of kind; an id of kind that does not exist is refused; else "" when
// ref is a name the filter takes (bad: the error when it does not).
func (c *call) graphRef(st *graph.Store, ref, kind string, bad error) (string, error) {
	if it, err := st.Get(c.ctx, ref); err == nil {
		// Topics and task types belong to no course: no policy check.
		if it.Kind != kind {
			return "", graph.ErrKind
		}
		return it.ID, nil
	}
	if strings.HasPrefix(ref, kind+":") {
		return "", graph.ErrNoNode
	}
	if _, _, ok := st.TopicKey(c.ctx, ref); !ok {
		return "", bad
	}
	return "", nil
}

// graphNodesAllowed refuses a link to a node of a course the policy does
// not allow (as a missing node).
func (c *call) graphNodesAllowed(st *graph.Store, ids ...string) error {
	for _, id := range ids {
		it, err := st.Get(c.ctx, id)
		if err != nil {
			return err
		}
		if !c.graphAllowed(it) {
			return graph.ErrNoNode
		}
	}
	return nil
}
