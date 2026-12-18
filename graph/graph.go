// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package graph keeps the course knowledge graph: one SQLite file in the
// data folder the user allows (modernc.org/sqlite, pure Go, so builds
// stay without cgo). Tables: node (courses, sections, activities, files,
// their headings, deadlines, exam rules, topics, and the tasks of sheets
// and exams with their task types, the agent's descriptions of figures),
// edge (contains, covers,
// prerequisite_of, same_topic_as, has_deadline, of_type) and alias
// (German and English names of a topic). Queries walk it with recursive
// common table expressions; node labels are in an FTS5 index.
//
// What comes from Moodle is written by a sync (Begin ... Commit): a node
// or edge the sync does not see again is marked stale, never deleted.
// Topics and links an agent or the user adds (source agent or user)
// survive every sync. The file holds structure, names, headings, links,
// dates, short exam-rule sentences and the agent's own descriptions of
// figures: never a file's text and never other people's posts.
package graph

import (
	"context"
	"database/sql"
	_ "embed" // the alias list ships in the binary
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite" // the database/sql driver "sqlite"
)

// Node kinds.
const (
	KindCourse   = "course"
	KindSection  = "section"
	KindActivity = "activity"
	KindFile     = "file"
	KindHeading  = "heading"
	KindDeadline = "deadline"
	KindExamRule = "exam_rule"
	KindTopic    = "topic"
	// KindTask is one task of a sheet or an exam (the agent's).
	KindTask = "task"
	// KindTaskType is the method a task asks for, not its wording
	// (the agent's).
	KindTaskType = "task_type"
	// KindFigure is the agent's description of a figure or formula on a
	// page of a file (figures.go).
	KindFigure = "figure"
)

// Kinds lists the node kinds.
var Kinds = []string{KindCourse, KindSection, KindActivity, KindFile, KindHeading, KindDeadline, KindExamRule, KindTopic, KindTask,
	KindTaskType, KindFigure}

// Edge kinds.
const (
	EdgeContains = "contains"
	EdgeCovers   = "covers"
	EdgePrereq   = "prerequisite_of"
	EdgeSame     = "same_topic_as"
	EdgeDeadline = "has_deadline"
	// EdgeOfType joins a task to its task type.
	EdgeOfType = "of_type"
)

// Sources of a node or edge.
const (
	// SourceMoodle: read from Moodle by a sync.
	SourceMoodle = "moodle"
	// SourceDerived: made by a sync from what it read (topics from
	// section names and headings).
	SourceDerived = "derived"
	// SourceAgent: added by the agent (moodle_graph_write).
	SourceAgent = "agent"
	// SourceUser: added by the user (another tool on the file).
	SourceUser = "user"
)

// Limits of what the file keeps.
const (
	// MaxLabelRunes caps a label.
	MaxLabelRunes = 200
	// MaxRuleRunes caps the sentence of an exam rule.
	MaxRuleRunes = 240
	// MaxReasonRunes caps the reason of an agent's link.
	MaxReasonRunes = 300
	// maxTopicRunes: a longer heading is a sentence, not a topic.
	maxTopicRunes = 80
	// maxTopicWords: a heading of more words is a sentence, not a topic.
	maxTopicWords = 7
	// maxDepth bounds the walks along prerequisite chains.
	maxDepth = 8
)

// Errors (fixed texts).
var (
	ErrPath   = errors.New("the graph file's path holds a character SQLite cannot take in a file name (?)")
	ErrNoNode = errors.New("no node of that id in the graph")
	ErrKind   = errors.New("that link does not fit these nodes: covers goes from material or a task type to a topic, of_type from a task " +
		"to a task type, prerequisite_of and same_topic_as join two topics")
	ErrSelf  = errors.New("a node cannot be linked to itself")
	ErrCycle = errors.New("that prerequisite would close a cycle")
	// ErrNotOwn: a node or link a sync read from Moodle; ErrDerived (also
	// ErrNotOwn) one a sync computed from what it read.
	ErrNotOwn        = errors.New("only nodes and links the agent or the user added can be removed; this one a sync read from Moodle")
	ErrDerived error = derivedError{}
	ErrTopic         = errors.New("the topic name is empty or only numbering and generic words")
	ErrLang          = errors.New("lang must be de or en")
	// ErrTaskType: a task type names a method, as a topic names a
	// subject; the same noise filter applies.
	ErrTaskType = errors.New("the task type name is empty, generic or a sentence: name the method, such as \"Induktionsbeweis\"")
	ErrTask     = errors.New("the task name is empty")
	ErrSheet    = errors.New("a task belongs to a sheet or an exam: from must be a file, activity or heading")
	// ErrAliasTaken: the name is another topic's (its own name or one
	// of the shipped list); an alias never takes it over.
	ErrAliasTaken = errors.New("that name belongs to another topic; to say the two are the same, link them with same_topic_as instead")
)

// derivedError is ErrDerived.
type derivedError struct{}

func (derivedError) Error() string {
	return "only nodes and links the agent or the user added can be removed; this one a sync derived from what it read " +
		"(a topic of a section name or heading)"
}

func (derivedError) Is(target error) bool { return target == ErrNotOwn }

// notOwn is the refusal of a node or link of a sync's source.
func notOwn(source string) error {
	if source == SourceDerived {
		return ErrDerived
	}
	return ErrNotOwn
}

// Node is one node of the graph.
type Node struct {
	ID    string
	Kind  string
	Label string
	// Norm is the folded label (the key topics are matched by).
	Norm     string
	CourseID int64
	URL      string
	Props    map[string]any
	Source   string
	// FirstSeen and LastSeen are Unix seconds.
	FirstSeen, LastSeen int64
	Stale               bool
}

// Edge is one edge of the graph.
type Edge struct {
	Src, Dst, Kind, Source string
	Confidence             float64
	Reason                 string
	Stale                  bool
}

// Store is an open graph file. It is safe for concurrent use (one
// connection, SQLite's own locking between processes).
type Store struct {
	db   *sql.DB
	norm func(string) string
	// fold is norm without the cap of a label (a figure's text).
	fold func(string) string
	// generic holds genericNames folded.
	generic map[string]bool
}

const schema = `
CREATE TABLE IF NOT EXISTS node(
	n INTEGER PRIMARY KEY,
	id TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL,
	label TEXT NOT NULL,
	norm TEXT NOT NULL,
	course_id INTEGER,
	url TEXT NOT NULL DEFAULT '',
	props TEXT NOT NULL DEFAULT '{}',
	source TEXT NOT NULL,
	first_seen INTEGER NOT NULL,
	last_seen INTEGER NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS node_norm ON node(norm);
CREATE INDEX IF NOT EXISTS node_course ON node(course_id, kind);
CREATE TABLE IF NOT EXISTS edge(
	src TEXT NOT NULL REFERENCES node(id),
	dst TEXT NOT NULL REFERENCES node(id),
	kind TEXT NOT NULL,
	source TEXT NOT NULL,
	confidence REAL NOT NULL DEFAULT 1,
	reason TEXT NOT NULL DEFAULT '',
	first_seen INTEGER NOT NULL,
	last_seen INTEGER NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(src, dst, kind)
);
CREATE INDEX IF NOT EXISTS edge_dst ON edge(dst, kind);
CREATE TABLE IF NOT EXISTS alias(
	norm TEXT PRIMARY KEY,
	canon TEXT NOT NULL,
	lang TEXT NOT NULL,
	source TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS meta(
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS node_fts USING fts5(label, norm, content='node', content_rowid='n',
	tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER IF NOT EXISTS node_ai AFTER INSERT ON node BEGIN
	INSERT INTO node_fts(rowid, label, norm) VALUES (new.n, new.label, new.norm);
END;
CREATE TRIGGER IF NOT EXISTS node_ad AFTER DELETE ON node BEGIN
	INSERT INTO node_fts(node_fts, rowid, label, norm) VALUES ('delete', old.n, old.label, old.norm);
END;
CREATE TRIGGER IF NOT EXISTS node_au AFTER UPDATE OF label, norm ON node BEGIN
	INSERT INTO node_fts(node_fts, rowid, label, norm) VALUES ('delete', old.n, old.label, old.norm);
	INSERT INTO node_fts(rowid, label, norm) VALUES (new.n, new.label, new.norm);
END;
PRAGMA user_version = 1;
`

//go:embed aliases.txt
var aliasList string

// Open opens (and makes) the graph file at path. norm folds a name into
// the key topics are matched by (moodlemcp passes moodle_search's
// folding). The caller has checked the path: a plain file in the data
// folder, no symbolic link.
func Open(ctx context.Context, path string, norm func(string) string) (*Store, error) {
	if strings.Contains(path, "?") {
		return nil, ErrPath
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, norm: func(t string) string { return clipRunes(norm(t), MaxLabelRunes) }, fold: norm, generic: map[string]bool{}}
	for _, g := range genericNames {
		s.generic[s.norm(g)] = true
	}
	if err := s.init(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// init makes the tables, loads the alias list that ships with the
// server (the agent's and the user's own aliases stay) and merges the
// copies of a task older versions wrote (mergeTasks).
func (s *Store) init(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, a := range parseAliases(aliasList, s.norm) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alias(norm, canon, lang, source) VALUES (?, ?, ?, 'builtin')
			ON CONFLICT(norm) DO UPDATE SET canon = excluded.canon, lang = excluded.lang WHERE alias.source = 'builtin'`,
			a.norm, a.canon, a.lang); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.mergeTasks(ctx)
}

// Close closes the file.
func (s *Store) Close() error { return s.db.Close() }

type alias struct{ norm, canon, lang string }

// parseAliases reads the alias list: "German; names = English; names".
func parseAliases(list string, norm func(string) string) []alias {
	var out []alias
	for line := range strings.SplitSeq(list, "\n") {
		line = strings.TrimSpace(line)
		de, en, ok := strings.Cut(line, "=")
		if line == "" || strings.HasPrefix(line, "#") || !ok {
			continue
		}
		first, _, _ := strings.Cut(de, ";")
		canon := norm(first)
		for _, side := range []struct{ lang, names string }{{"de", de}, {"en", en}} {
			for name := range strings.SplitSeq(side.names, ";") {
				if k := norm(name); k != "" {
					out = append(out, alias{norm: k, canon: canon, lang: side.lang})
				}
			}
		}
	}
	return out
}

// clipRunes cuts s to n runes.
func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

// Topic names

// topicPrefix strips numbering and course-structure words in front of a
// name: "Woche 3: ", "Kapitel 2 - ", "1.2 ", "Lecture 4. ".
var topicPrefix = regexp.MustCompile(`(?i)^\s*(?:(?:` + structureWords + `)\s*(?:[0-9]+[a-z]?|[ivx]+)(?:\s*[.)]\s*[0-9]+)*|` +
	`(?:` + structureWords + `)\s*[:\-–—|]|[0-9]+(?:\s*[.)]\s*[0-9]+)*)\s*[:.)\-–—|]*\s+`)

// structureWords name a part of a course or a sheet, not a topic.
const structureWords = `woche|week|kapitel|chapter|lecture|vorlesung|vl|teil|part|lektion|lesson|einheit|unit|thema|topic|abschnitt|` +
	`section|sitzung|session|termin|modul|module|übungsaufgabe|hausaufgabe|zusatzaufgabe|bonusaufgabe|teilaufgabe|aufgabe|exercise|` +
	`task|problem|übung|frage|question|example|beispiel|slide number|slide|foliennummer|folie|seite|page|fortsetzung|continued`

// topicCont strips a continuation mark at the end: "(continued)",
// " cont.", "(Fortsetzung)", " - Fortsetzung". A bare "Fortsetzung" stays:
// "Analytische Fortsetzung" is a topic.
var topicCont = regexp.MustCompile(`(?i)(?:\s*[(\[]\s*(?:continued|cont\.?|fortsetzung|forts\.?|fortgesetzt)\s*[)\]]|` +
	`\s*[,:\-–—]\s*(?:fortsetzung|fortgesetzt)|\s+(?:continued|cont\.|forts\.))\s*$`)

// topicDangling strips what dangles at the end of a cut title: a
// connector ("&", "und", "and", "oder", "or") or a separator (":", "-",
// ",", "/"; not "+", which ends "C++").
var topicDangling = regexp.MustCompile(`(?i)(?:\s*(?:[&,/:;\-–—|]|\b(?:und|and|oder|or|sowie|bzw\.?)))+\s*$`)

// topicPoints strips the points of a task: "(3 Punkte)", "(10 points)".
var topicPoints = regexp.MustCompile(`(?i)\s*\(\s*[0-9]+(?:[.,][0-9]+)?\s*(?:punkte?|pkt\.?|p\.?|points?|pts\.?|marks?)\s*\)`)

// topicCode marks a line of code or a formula: a call, a Prolog rule
// or predicate ("add/3"), an assignment or comparison, list syntax,
// braces, semicolons, arrows.
var topicCode = regexp.MustCompile(`[\p{L}\p{N}_]\(|:-|=|\[|\]|\||[{};]|->|=>|(?:^|[^\p{L}\p{N}_])\p{Ll}[\p{L}\p{N}_]*/[0-9]+\b`)

// topicUnit is a unit symbol of time, data or rate ("ms", "KiB",
// "Mbit/s", "GHz", "%") or the written-out "Byte" and "Bit", which most
// languages share.
var topicUnit = regexp.MustCompile(`(?i)^(?:[kmgtµun]?s|sec|(?:[kmgt]i?)?b|bytes?|bits?|[kmgt]?bit|[kmgt]?bps|[kmg]?hz|%)(?:/s)?$`)

// topicNumber is a number, a number range or a number with a unit glued
// to it ("50", "1.5", "876-885", "20ms").
var topicNumber = regexp.MustCompile(`^[0-9]+(?:[.,:][0-9]+)*(?:[-–/][0-9]+(?:[.,][0-9]+)*)?(?:[a-zA-Zµ%]{1,4})?$`)

// topicYear is a year of the last and this century.
var topicYear = regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)

// topicLeader is a dot leader with a page number at the end of a table
// of contents line ("Overview ......... 12").
var topicLeader = regexp.MustCompile(`\s*(?:\.\s*){3,}[0-9]{1,4}$|\s*…+\s*[0-9]{1,4}$`)

// topicTail marks a cut sentence: it ends with "so dass", "such that".
var topicTail = regexp.MustCompile(`(?i)\b(?:so\s+dass|sodass|so\s+daß|such\s+that|so\s+that|damit|wobei|where)\s*$`)

// topicPageNumber is a bare number at the end of a name ("Introduction
// 1", "Message Definitions 129"); topicSlideCode a slide code ("Terme
// 07-01").
var (
	topicPageNumber = regexp.MustCompile(`\s+([0-9]{1,4})$`)
	topicSlideCode  = regexp.MustCompile(`\s+[0-9]{2}-[0-9]{2}$`)
)

// functionWords start a sentence fragment, never a topic's name, when
// written in lower case: "ein Prädikat ...", "the list ...".
var functionWords = []string{"ein", "eine", "einen", "einem", "einer", "der", "die", "das", "den", "dem", "des", "im", "am", "zum",
	"zur", "mit", "für", "fuer", "und", "oder", "a", "an", "the", "of", "for", "with", "and", "or", "in", "on", "to"}

// topicSubtask marks a subtask line: "(a) ...", "a) ...".
var topicSubtask = regexp.MustCompile(`^\(?[a-z]\)\s`)

// sentenceWords are (folded) verbs and pronouns of a sentence, never of
// a topic's name: "Nehmen Sie an", "Was ist", "we show".
var sentenceWords = []string{"ist", "sind", "wird", "werden", "hat", "haben", "kann", "koennen", "soll", "sollen", "muss", "muessen",
	"sie", "wir", "ich", "du", "is", "are", "was", "were", "will", "can", "should", "must", "has", "have", "we", "you"}

// topicDate strips a date at the end: "(12.10.)", "- 12.10.2026".
var topicDate = regexp.MustCompile(`\s*[(\[\-–—,]?\s*[0-9]{1,2}\.[0-9]{1,2}\.(?:[0-9]{2,4})?\s*[)\]]?\s*$`)

// genericNames are section names and headings that name no topic.
var genericNames = []string{
	//nolint:misspell // German on purpose: section names of German courses
	"general", "allgemein", "allgemeines", "organisatorisches", "organisation", "organization", "organizational matters",
	"einleitung", "introduction", "intro", "einführung", "overview", "übersicht", "agenda", "inhalt", "inhaltsverzeichnis", "contents",
	"table of contents", "outline", "gliederung", "literatur", "literature", "references", "quellen", "bibliography", "zusammenfassung",
	"summary", "fazit", "conclusion", "conclusions", "fragen", "questions", "q a", "übung", "übungen", "exercise", "exercises",
	"tutorial", "tutorium", "aufgabe", "aufgaben", "task", "tasks", "lösung", "lösungen", "solution", "solutions", "anhang", "appendix",
	"motivation", "ausblick", "outlook", "recap", "wiederholung", "review", "danke", "thank you", "thanks", "vorlesung", "lecture",
	"folien", "slides", "skript", "script", "material", "materialien", "materials", "sonstiges", "misc", "miscellaneous", "news",
	"ankündigungen", "announcements", "forum", "klausur", "exam", "prüfung", "termine", "dates", "kontakt", "contact", "beispiel",
	"beispiele", "example", "examples", "definition", "satz", "theorem", "lemma", "beweis", "proof", "korollar", "corollary",
	"bemerkung", "remark", "notation", "abbildung", "figure", "tabelle", "table", "hinweise", "notes", "aktuelles", "topic", "thema",
	"woche", "week", "kapitel", "chapter", "abschnitt", "section", "teil", "part", "start", "willkommen", "welcome", "ende", "end",
	"heute", "today", "letztes mal", "last time", "naechstes mal", "next time", "rueckblick", "diese woche", "this week", "slide",
	"slides", "folie", "seite", "page", "table of content", "tables of contents", "toc", "inhaltsübersicht", "foliennummer",
	"slide number", "fortsetzung", "continued", "cont", "übungsaufgabe", "übungsaufgaben", "hausaufgabe", "hausaufgaben",
	"zusatzaufgabe", "zusatzaufgaben", "bonusaufgabe", "teilaufgabe", "illustration", "illustrations", "remarks", "bemerkungen",
	"und", "and", "oder", "or", "legende", "legend", "informationen", "information", "antworten", "answers", "einordnung",
	"intuition", "properties", "eigenschaften", "session", "sessions", "quiz", "online",
}

// sheetWords start the name of an exercise sheet, never a topic.
var sheetWords = []string{"blatt", "übungsblatt", "sheet", "exercise sheet", "aufgabenblatt", "problem set", "hausaufgabe", "homework"}

// minRun is how many headings of one file make a pattern: a table of
// contents or a counter.
const minRun = 3

// HeadingTopics are the names the headings of one file (titles, in the
// file's order) give their topics, "" for none; TopicKey then filters
// each. It reads what one heading alone does not show:
//   - a table of contents: a run of three or more titles ending in a
//     number, the numbers rising and the names before them different
//     ("Message Definitions 129", "Building Simulation Programs 213"):
//     the page numbers go;
//   - a counter: one word with three or more different numbers ("Folie
//     3", "Folie 4", "Diapositiva 5", "Step 2"): a slide or step
//     placeholder, no topic.
//
// A version keeps its number: "Java SE 17" alone, or beside "Java SE 21"
// (the same name twice is no table of contents).
func HeadingTopics(titles []string) []string {
	out := make([]string, len(titles))
	type tail struct {
		i         int
		base, key string
		num       int
	}
	var tails []tail
	counters := map[string]map[int]bool{}
	for i, t := range titles {
		t = strings.Join(strings.Fields(t), " ")
		out[i] = t
		m := topicPageNumber.FindStringSubmatchIndex(t)
		if m == nil || !strings.ContainsFunc(t[:m[0]], unicode.IsLetter) {
			continue
		}
		n, _ := strconv.Atoi(t[m[2]:m[3]])
		base := t[:m[0]]
		key := strings.ToLower(base)
		tails = append(tails, tail{i: i, base: base, key: key, num: n})
		if !strings.Contains(base, " ") {
			if counters[key] == nil {
				counters[key] = map[int]bool{}
			}
			counters[key][n] = true
		}
	}
	// A run: titles with a number at the end, the numbers rising, the
	// names different.
	var run []tail
	end := func() {
		if len(run) >= minRun {
			for _, tl := range run {
				out[tl.i] = tl.base
			}
		}
		run = run[:0]
	}
	for _, tl := range tails {
		if len(counters[tl.key]) >= minRun {
			out[tl.i] = ""
			continue
		}
		if len(run) > 0 && (tl.num < run[len(run)-1].num || slices.ContainsFunc(run, func(r tail) bool { return r.key == tl.key })) {
			end()
		}
		run = append(run, tl)
	}
	end()
	return out
}

// TopicKey is the topic a section name or heading names: its key (the
// folded name, through the alias list) and the name to show. Numbering
// and structure words in front, stacked too ("Woche 3:", "Folie 4: Task
// 1"), a date, a slide code or a table of contents page number at the
// end and a task's points ("(3 Punkte)") are stripped. ok is false for
// what names no topic: only numbering and generic words (genericNames,
// such as "Einführung" or "Heute"), a sheet's name, a subtask line ("(a)
// ..."), a line of code or a formula (topicCode), an animation step or
// a measurement ("Byte 50 ms"), a question, or a sentence (more than
// maxTopicWords words, more than maxTopicRunes runes, a verb or pronoun
// of sentenceWords, a month and year, a lower-case start or a cut end
// such as "so dass").
func (s *Store) TopicKey(ctx context.Context, name string) (key, label string, ok bool) {
	return s.topicKey(ctx, s.db, name)
}

// topicKey is TopicKey through q (a sync's transaction holds the one
// connection).
func (s *Store) topicKey(ctx context.Context, q querier, name string) (key, label string, ok bool) {
	// Any space (a PDF's no-break space too) counts as one plain space.
	name = strings.Join(strings.Fields(name), " ")
	if topicSubtask.MatchString(name) || strings.HasSuffix(name, "?") {
		return "", "", false
	}
	name = topicLeader.ReplaceAllString(topicPoints.ReplaceAllString(name, ""), "")
	if measurement(name) || topicTail.MatchString(name) || (topicYear.MatchString(name) && len(strings.Fields(name)) > 4) {
		return "", "", false
	}
	label = stripTopicPrefix(name)
	label = topicDangling.ReplaceAllString(topicCont.ReplaceAllString(topicDate.ReplaceAllString(label, ""), ""), "")
	label = strings.Trim(topicSlideCode.ReplaceAllString(label, ""), " :.-–—|")
	// "Task 3 (Central Limit Theorem)": the name in parentheses.
	if in, ok := strings.CutPrefix(label, "("); ok && strings.HasSuffix(in, ")") && !strings.ContainsAny(in[:len(in)-1], "()") {
		label = strings.TrimSpace(in[:len(in)-1])
	}
	k := s.norm(label)
	if utf8.RuneCountInString(label) > maxTopicRunes || utf8.RuneCountInString(k) < 3 || strings.Trim(k, "0123456789 ") == "" ||
		topicCode.MatchString(label) || measurement(label) || len(strings.Fields(k)) > maxTopicWords || s.fragment(label) {
		return "", "", false
	}
	for w := range strings.FieldsSeq(k) {
		for _, v := range sentenceWords {
			if w == s.norm(v) {
				return "", "", false
			}
		}
	}
	// "Introduction 1", "Summary 12": generic words and a number. A
	// number after a name stays ("Java SE 17", "Windows 10"); the page
	// numbers of a table of contents are told by the lines around them
	// (HeadingTopics).
	if m := topicPageNumber.FindStringIndex(label); m != nil && s.allGeneric(s.norm(label[:m[0]])) {
		return "", "", false
	}
	if s.generic[k] || s.allGeneric(k) {
		return "", "", false
	}
	for _, w := range sheetWords {
		if f := s.norm(w); k == f || strings.HasPrefix(k, f+" ") {
			return "", "", false
		}
	}
	return s.canon(ctx, q, k), label, true
}

// measurement is whether a name is only a measurement or a number
// range: numbers, units and short lower-case connectors such as "bis",
// "to" or "à" ("20 ms", "0 Byte", "Byte: Bytes 876 bis 885", "de 10 a
// 20 ms"). A name with a word of its own stays ("Timeout 200 ms", "MTU
// 1500 Byte").
func measurement(name string) bool {
	numbers, units := 0, 0
	for w := range strings.FieldsSeq(name) {
		w = strings.Trim(w, ":,;()[]")
		switch {
		case w == "":
		case topicNumber.MatchString(w):
			numbers++
		case topicUnit.MatchString(w):
			units++
		case utf8.RuneCountInString(w) > 3 || strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsLower(r) }):
			return false
		}
	}
	return numbers > 0 && (units > 0 || numbers > 1)
}

// stripTopicPrefix strips numbering and structure words in front of a
// name until none is left: "Folie 4: Task 1" loses both.
func stripTopicPrefix(name string) string {
	label := name
	for range 4 {
		next := strings.TrimSpace(topicPrefix.ReplaceAllString(" "+label+" ", ""))
		if next == label {
			break
		}
		label = next
	}
	return label
}

// allGeneric is whether every word of the folded name k is a generic
// name ("Exercise Sessions", "Questions Online Quiz").
func (s *Store) allGeneric(k string) bool {
	words := strings.Fields(k)
	for _, w := range words {
		if !s.generic[w] {
			return false
		}
	}
	return len(words) > 0
}

// fragment is whether label is a piece of a sentence: it starts with a
// function word in lower case ("ein Prädikat ...", "the list ...") or
// with a lower-case word and runs on for four words or more.
func (s *Store) fragment(label string) bool {
	words := strings.Fields(label)
	first := words[0]
	if r, _ := utf8.DecodeRuneInString(first); !unicode.IsLower(r) || strings.ContainsFunc(first, func(r rune) bool { return !unicode.IsLower(r) }) {
		return false
	}
	return slices.Contains(functionWords, first) || len(words) >= 4
}

// querier is a *sql.DB or a *sql.Tx.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// canon is the key a folded name stands for: its alias's, else itself.
func (s *Store) canon(ctx context.Context, q querier, k string) string {
	var c string
	if q.QueryRowContext(ctx, `SELECT canon FROM alias WHERE norm = ?`, k).Scan(&c) == nil {
		return c
	}
	return k
}

// FormatTime is a Unix time in loc (nil: UTC) to the minute, as the
// other answers write times ("2026-12-15T09:30+01:00").
func FormatTime(sec int64, loc *time.Location) string {
	if loc == nil {
		loc = time.UTC
	}
	return time.Unix(sec, 0).In(loc).Format("2006-01-02T15:04Z07:00")
}

// SetMeta keeps a value of the graph file (such as the user's time zone
// of the last sync).
func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value)
	return err
}

// Meta reads a value SetMeta kept, "" when there is none.
func (s *Store) Meta(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// TopicID is the id of the topic of a key.
func TopicID(key string) string { return KindTopic + ":" + key }

// propsJSON is the JSON of a node's properties.
func propsJSON(p map[string]any) string {
	b, err := json.Marshal(p)
	if len(p) == 0 || err != nil {
		return "{}"
	}
	return string(b)
}
