// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package graph

import (
	"cmp"
	"context"
	"database/sql"
)

// RulesVersion is the version of the rules a sync derives topics by (the
// headings an outline gives and TopicKey's noise filter). A graph made
// under another version is cleaned once (Reclean): a sync keeps the
// headings of files that did not change, so their topics would keep the
// old rules' noise.
const RulesVersion = "5"

// MetaRules is the meta key (SetMeta) of the rules version the graph was
// last cleaned with.
const MetaRules = "rules"

// Reclean runs the derived topics through the current rules when the
// graph was made under other ones (MetaRules is not RulesVersion), then
// keeps the version. It reads no file again: each section's and
// heading's stored name gives its topic anew; a link the rules no longer
// give turns stale, and so does a derived topic left without a live link;
// a derived topic's name is trimmed when the rules trim it. The agent's
// and the user's nodes and links stay as they are (a topic they link
// stays live). recleaned counts the topics that turned stale or were
// renamed; 0 when the version is current.
func (s *Store) Reclean(ctx context.Context, now int64) (recleaned int, err error) {
	v, err := s.Meta(ctx, MetaRules)
	if err != nil || v == RulesVersion {
		return 0, err
	}
	renamed := 0
	c, err := s.Write(ctx, now, func(y *Sync) {
		renamed = y.reclean()
		y.exec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, MetaRules, RulesVersion)
	})
	return renamed + c.Stale, err
}

// derived is a derived covers link of a section or a heading (src, dst
// and the source's name) or a derived topic (src, its key, its name).
type derived struct{ src, dst, name string }

// reclean derives the topics of the stored section and heading names
// again and renames derived topics the rules now trim; it answers how
// many it renamed. The rows are read before anything is written (the
// sync holds the one connection).
func (y *Sync) reclean() (renamed int) {
	links := y.derived(`SELECT e.src, e.dst, n.label FROM edge e JOIN node n ON n.id = e.src
		WHERE e.kind = 'covers' AND e.source = 'derived' AND e.stale = 0 AND n.kind IN ('section', 'heading')`)
	for _, l := range links {
		if id := y.Topic(l.name); id != l.dst {
			y.exec(`UPDATE edge SET stale = 1 WHERE src = ? AND dst = ? AND kind = 'covers'`, l.src, l.dst)
			y.Edge(l.src, id, EdgeCovers)
		}
	}
	for _, t := range y.derived(`SELECT id, norm, label FROM node WHERE kind = 'topic' AND source = 'derived' AND stale = 0`) {
		key, label, ok := y.s.topicKey(y.ctx, y.tx, t.name)
		if ok && key == t.dst && label != t.name {
			renamed += y.exec(`UPDATE node SET label = ? WHERE id = ?`, label, t.src)
		}
	}
	return renamed
}

// derived reads rows of three text columns.
func (y *Sync) derived(q string) []derived {
	rows, err := y.tx.QueryContext(y.ctx, q)
	out, err := collect(rows, err, func(r *sql.Rows, d *derived) error { return r.Scan(&d.src, &d.dst, &d.name) })
	y.err = cmp.Or(y.err, err)
	return out
}
