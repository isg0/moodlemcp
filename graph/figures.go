// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Figures: moodlemcp calls no model itself. The client's model looks at
// a page as an image (moodle_read_file as original with pages) and
// describes a figure or formula on it once; the graph keeps that
// description as a figure node (source agent) that its file contains,
// so later sessions reuse it instead of looking again. The text may
// hold Markdown, LaTeX, tables, Mermaid or edge lists: stored and
// returned as it is, shown verbatim, never run or rendered. When the
// file changes, its figures turn stale (FigureVersion, FigureAdopt,
// Sync.FileModified): kept with the mark, never deleted.

// Figure kinds (FigureInfo.Kind).
const (
	FigureDiagram = "diagram"
	FigureGraph   = "graph"
	FigurePlot    = "plot"
	FigureFormula = "formula"
	FigureTable   = "table"
	FigureImage   = "image"
)

// FigureKinds lists the figure kinds.
var FigureKinds = []string{FigureDiagram, FigureGraph, FigurePlot, FigureFormula, FigureTable, FigureImage}

// Limits of a figure.
const (
	// MaxFigureBytes caps a figure's text.
	MaxFigureBytes = 8 << 10
	// MaxFigurePage is the highest page a figure can be on.
	MaxFigurePage = 100_000
	// figurePreviewRunes is how much of the text its label shows.
	figurePreviewRunes = 120
)

// Errors of a figure (fixed texts).
var (
	ErrFigureFile = errors.New("a figure belongs to a file: from must be a file node id")
	ErrFigurePage = errors.New("page must be a page number from 1")
	ErrFigureKind = errors.New("kind of a figure must be diagram, graph, plot, formula, table or image")
	ErrFigureText = errors.New("text must hold the figure's description, at most 8 KB")
)

// FigureInfo is what the agent saves of a figure.
type FigureInfo struct {
	Page int
	Kind string
	// Text is the description, shown verbatim.
	Text string
	// SHA256 is the file's SHA-256 when it was described ("" when
	// unknown); Modified Moodle's time of that version (0 when unknown);
	// Source the file's path on Moodle (moodle.FilePath), by which
	// downloads and moodle_read_file find it.
	SHA256   string
	Modified int64
	Source   string
}

// Figure is a saved figure.
type Figure struct {
	ID     string `json:"id"`
	FileID string `json:"file"`
	Page   int    `json:"page"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	// Stale: the file changed since the figure was described.
	Stale    bool   `json:"stale,omitempty"`
	SHA256   string `json:"-"`
	Modified int64  `json:"-"`
	Source   string `json:"-"`
}

// FigureID is the id of the figure of kind on page of a file: the same
// three name the same node, so a figure written again replaces its text.
func FigureID(fileID string, page int, kind string) string {
	h := sha256.Sum256([]byte(fileID + "\x00" + strconv.Itoa(page) + "\x00" + kind))
	return KindFigure + ":" + hex.EncodeToString(h[:8])
}

// FigureLabel is a figure's label: its kind and page, and the start of
// its text.
func FigureLabel(page int, kind, text string) string {
	head := "Figure (" + kind + "), page " + strconv.Itoa(page)
	if t := strings.Join(strings.Fields(text), " "); t != "" {
		head += ": " + clipRunes(t, figurePreviewRunes)
	}
	return head
}

// figureProps are the node properties of a figure.
func (f FigureInfo) props() map[string]any {
	p := map[string]any{"page": f.Page, "kind": f.Kind, "text": f.Text, "sha256": f.SHA256, "source": f.Source}
	if f.Modified > 0 {
		p["modified"] = f.Modified
	}
	return p
}

// AddFigure saves the agent's description of a figure on a page of the
// file fileID. Written again for the same file, page and kind, it
// replaces the text and its version (replaced) and is no longer stale.
// The label and the folded text go into the search index (the node's
// own columns, so the index triggers keep it in step).
func (s *Store) AddFigure(ctx context.Context, fileID string, f FigureInfo, now int64) (id string, replaced bool, err error) {
	if f.Page < 1 || f.Page > MaxFigurePage {
		return "", false, ErrFigurePage
	}
	if !slices.Contains(FigureKinds, f.Kind) {
		return "", false, ErrFigureKind
	}
	f.Text = strings.TrimSpace(strings.ReplaceAll(f.Text, "\r\n", "\n"))
	if f.Text == "" || len(f.Text) > MaxFigureBytes || !utf8.ValidString(f.Text) {
		return "", false, ErrFigureText
	}
	var kind string
	var course sql.NullInt64
	var url string
	err = s.db.QueryRowContext(ctx, `SELECT kind, course_id, url FROM node WHERE id = ?`, fileID).Scan(&kind, &course, &url)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", false, ErrNoNode
	case err != nil:
		return "", false, err
	case kind != KindFile:
		return "", false, ErrFigureFile
	}
	id = FigureID(fileID, f.Page, f.Kind)
	label := FigureLabel(f.Page, f.Kind, f.Text)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer func() { _ = tx.Rollback() }()
	var had int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM node WHERE id = ?`, id).Scan(&had); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO node(id, kind, label, norm, course_id, url, props, source, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'agent', ?, ?)
		ON CONFLICT(id) DO UPDATE SET label = excluded.label, norm = excluded.norm, props = excluded.props, url = excluded.url,
			last_seen = excluded.last_seen, stale = 0`,
		id, KindFigure, label, s.fold(label+"\n"+f.Text), course, url, propsJSON(f.props()), now, now); err != nil {
		return "", false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO edge(src, dst, kind, source, first_seen, last_seen) VALUES (?, ?, 'contains', 'agent', ?, ?)
		ON CONFLICT(src, dst, kind) DO UPDATE SET last_seen = excluded.last_seen, stale = 0`, fileID, id, now, now); err != nil {
		return "", false, err
	}
	return id, had > 0, tx.Commit()
}

// figureCols are the columns scanFigures reads, from node n.
const figureCols = `n.id, COALESCE((SELECT c.src FROM edge c WHERE c.dst = n.id AND c.kind = 'contains' LIMIT 1), ''), n.props, n.stale`

// scanFigures reads rows of figureCols.
func scanFigures(rows *sql.Rows, err error) ([]Figure, error) {
	return collect(rows, err, func(r *sql.Rows, f *Figure) error {
		var props string
		if err := r.Scan(&f.ID, &f.FileID, &props, &f.Stale); err != nil {
			return err
		}
		var p struct {
			Page     int    `json:"page"`
			Kind     string `json:"kind"`
			Text     string `json:"text"`
			SHA256   string `json:"sha256"`
			Modified int64  `json:"modified"`
			Source   string `json:"source"`
		}
		_ = json.Unmarshal([]byte(props), &p) // written by AddFigure
		f.Page, f.Kind, f.Text, f.SHA256, f.Modified, f.Source = p.Page, p.Kind, p.Text, p.SHA256, p.Modified, p.Source
		return nil
	})
}

// figureOrder sorts figures by page, then kind.
const figureOrder = ` ORDER BY json_extract(n.props, '$.page'), json_extract(n.props, '$.kind'), n.id`

// Figures are the saved figures of the file at a path on Moodle
// (FigureInfo.Source), by page.
func (s *Store) Figures(ctx context.Context, source string) ([]Figure, error) {
	if source == "" {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+figureCols+` FROM node n WHERE n.kind = 'figure'
		AND json_extract(n.props, '$.source') = ?`+figureOrder, source)
	return scanFigures(rows, err)
}

// FileFigures are the saved figures of a file node, by page.
func (s *Store) FileFigures(ctx context.Context, fileID string) ([]Figure, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+figureCols+` FROM node n JOIN edge e ON e.dst = n.id AND e.kind = 'contains'
		WHERE e.src = ? AND n.kind = 'figure'`+figureOrder, fileID)
	return scanFigures(rows, err)
}

// GetFigure answers one figure (ErrNoNode when there is none).
func (s *Store) GetFigure(ctx context.Context, id string) (Figure, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+figureCols+` FROM node n WHERE n.id = ? AND n.kind = 'figure'`, id)
	fs, err := scanFigures(rows, err)
	if err == nil && len(fs) == 0 {
		err = ErrNoNode
	}
	if err != nil {
		return Figure{}, err
	}
	return fs[0], nil
}

// FigureVersion tells the figures of the file at source (a path on
// Moodle) the version a download holds: its SHA-256 and Moodle's time.
// A figure described from a known version is stale exactly when the
// SHA-256 differs (the same bytes take the new time, so a sync stops
// marking it). One described without a SHA-256 takes this one when it
// was described at this time, and turns stale when it was described at
// another; without either it stays as it is.
func (s *Store) FigureVersion(ctx context.Context, source, sha string, modified int64) error {
	if source == "" || sha == "" {
		return nil
	}
	const of = ` WHERE kind = 'figure' AND json_extract(props, '$.source') = ?3`
	for _, q := range []string{
		`UPDATE node SET stale = json_extract(props, '$.sha256') != ?1,
			props = CASE WHEN json_extract(props, '$.sha256') = ?1 AND ?2 > 0 THEN json_set(props, '$.modified', ?2) ELSE props END` +
			of + ` AND json_extract(props, '$.sha256') != ''`,
		`UPDATE node SET props = json_set(props, '$.sha256', ?1), stale = 0` + of +
			` AND json_extract(props, '$.sha256') = '' AND ?2 > 0 AND json_extract(props, '$.modified') = ?2`,
		`UPDATE node SET stale = 1` + of + ` AND json_extract(props, '$.sha256') = ''
			AND COALESCE(json_extract(props, '$.modified'), 0) > 0 AND json_extract(props, '$.modified') != ?2`,
	} {
		if _, err := s.db.ExecContext(ctx, q, sha, modified, source); err != nil {
			return err
		}
	}
	return nil
}

// FigureAdopt gives the figures of the file at source that were saved
// without any version (no SHA-256, no Moodle time) the version of the
// file at hand, the one a download holds or a read read: from then on a
// change of the file marks them stale. sha or modified may be unknown
// ("" or 0); the stale mark stays as it is.
func (s *Store) FigureAdopt(ctx context.Context, source, sha string, modified int64) error {
	if source == "" || sha == "" && modified <= 0 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE node SET props = json_set(props, '$.sha256', ?1, '$.modified', ?2)
		WHERE kind = 'figure' AND json_extract(props, '$.source') = ?3 AND COALESCE(json_extract(props, '$.sha256'), '') = ''
			AND COALESCE(json_extract(props, '$.modified'), 0) = 0`, sha, max(modified, 0), source)
	return err
}

// FileModified marks the figures of a file stale when Moodle's time of
// the file is not the one they were described at: the file changed.
// A download of the same bytes takes the mark back (FigureVersion).
func (y *Sync) FileModified(fileID string, modified int64) {
	if modified <= 0 {
		return
	}
	y.exec(`UPDATE node SET stale = 1 WHERE kind = 'figure' AND stale = 0
		AND COALESCE(json_extract(props, '$.modified'), 0) > 0 AND json_extract(props, '$.modified') != ?
		AND id IN (SELECT dst FROM edge WHERE src = ? AND kind = 'contains')`, modified, fileID)
}
