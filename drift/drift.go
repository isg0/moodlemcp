// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package drift notices when a Moodle update changes what a site's web
// service answers. An update rarely breaks a tool loudly: a renamed field
// decodes as empty, and the answer is thin without an error.
//
// A Watch records per site and Moodle version which of the fields
// moodlemcp reads were there, and of which JSON type, and compares a
// version with the one before it. Within one version it reports nothing:
// what an answer holds differs from course to course, and only an update
// makes a field go away everywhere. The record holds names of functions
// and fields (from moodlemcp's own list, never from an answer), types,
// counts, dates, and the site's address and release. It never holds a
// value of an answer.
package drift

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// minSeen and minAnswers are the evidence each side of a comparison
	// needs: so many objects that could hold the field, in so many answers.
	minSeen    = 5
	minAnswers = 3
	// settledAnswers: a function is read no more once it has so many
	// answers and enough evidence for every field it holds; maxAnswers
	// ends it in any case.
	settledAnswers = 12
	maxAnswers     = 200
	// maxVersions caps the versions kept per site, maxSites the sites.
	maxVersions = 6
	maxSites    = 20
	// saveEvery is the least time between two saves of new counts.
	saveEvery = time.Minute
	maxDepth  = 16
)

// Field is the evidence for one field: In counts the objects that could
// hold it, Held those that did, Types the JSON types seen (null aside; one
// letter each, see typeName).
type Field struct {
	In    int    `json:"in"`
	Held  int    `json:"held"`
	Types string `json:"types,omitempty"`
}

// Shape is the evidence for one function's answers.
type Shape struct {
	Answers int               `json:"answers"`
	Fields  map[string]*Field `json:"fields,omitempty"`
}

// Version is one Moodle version a site ran.
type Version struct {
	Release string `json:"release"`
	Version string `json:"version"`
	// First and Last are the days it was seen (YYYY-MM-DD, UTC).
	First string `json:"first"`
	Last  string `json:"last"`
	// Offered are the functions of moodlemcp's tools the site offered.
	Offered []string          `json:"offered,omitempty"`
	Shapes  map[string]*Shape `json:"shapes,omitempty"`
}

type state struct {
	// Sites are the versions of each site by its address, newest last.
	Sites map[string][]*Version `json:"sites"`
}

// Options of a Watch. Only Fields is required.
type Options struct {
	// Fields are the fields read of a function, as dotted paths in which
	// lists do not appear.
	Fields func(function string) []string
	// Optional tells a field that may be missing without an update: only
	// its type is compared. nil: none is.
	Optional func(function, path string) bool
	// Load and Save keep the record between runs; nil keeps it in memory.
	Load func() ([]byte, error)
	Save func([]byte) error
	// Now is the clock (tests).
	Now func() time.Time
}

// Watch records and compares. It is safe for concurrent use, and a nil
// Watch does nothing.
type Watch struct {
	o     Options
	mu    sync.Mutex
	st    state
	trees map[string]*node
	dirty bool
	saved time.Time
}

// node is a field and the fields below it.
type node struct {
	path string
	sub  map[string]*node
}

// New returns a Watch with the record Load gives; one that cannot be read
// starts empty.
func New(o Options) *Watch {
	if o.Now == nil {
		o.Now = time.Now
	}
	w := &Watch{o: o, trees: map[string]*node{}}
	w.st = w.load()
	return w
}

func (w *Watch) load() state {
	var st state
	if w.o.Load != nil {
		if raw, err := w.o.Load(); err != nil || json.Unmarshal(raw, &st) != nil {
			st = state{}
		}
	}
	if st.Sites == nil {
		st.Sites = map[string][]*Version{}
	}
	for site, vs := range st.Sites {
		st.Sites[site] = slices.DeleteFunc(vs, func(v *Version) bool { return v == nil })
	}
	return st
}

// Site records that a site runs a version and offers functions (those of
// the tools; the caller leaves out the others).
func (w *Watch) Site(site, release, version string, offered []string) {
	if w == nil || version == "" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	today := w.o.Now().UTC().Format(time.DateOnly)
	vs := w.st.Sites[site]
	if len(vs) == 0 && len(w.st.Sites) >= maxSites {
		w.forgetOldest()
	}
	i := slices.IndexFunc(vs, func(v *Version) bool { return v.Version == version })
	if i < 0 {
		vs = append(vs, &Version{Release: release, Version: version, First: today, Last: today})
		vs = vs[max(0, len(vs)-maxVersions):]
		i = len(vs) - 1
		w.dirty, w.saved = true, time.Time{}
	} else if i < len(vs)-1 {
		// An update taken back: the version runs again.
		vs = append(slices.Delete(slices.Clone(vs), i, i+1), vs[i])
		i = len(vs) - 1
		w.dirty = true
	}
	w.st.Sites[site] = vs
	v := vs[i]
	if v.Last != today {
		v.Last, w.dirty = today, true
	}
	for _, f := range offered {
		if at, ok := slices.BinarySearch(v.Offered, f); !ok {
			v.Offered, w.dirty = slices.Insert(v.Offered, at, f), true
		}
	}
	w.save(false)
}

// forgetOldest drops the site seen longest ago.
func (w *Watch) forgetOldest() {
	oldest, day := "", ""
	for site, vs := range w.st.Sites {
		last := ""
		if len(vs) > 0 {
			last = vs[len(vs)-1].Last
		}
		if oldest == "" || last < day || last == day && site < oldest {
			oldest, day = site, last
		}
	}
	delete(w.st.Sites, oldest)
}

// Saw records one answer of a function (its JSON). Site comes first.
func (w *Watch) Saw(site, function string, answer []byte) {
	if w == nil || !w.wants(site, function) {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(answer))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cur := w.current(site)
	if cur == nil {
		return
	}
	if cur.Shapes == nil {
		cur.Shapes = map[string]*Shape{}
	}
	sh := cur.Shapes[function]
	if sh == nil {
		sh = &Shape{}
		cur.Shapes[function] = sh
	}
	if sh.Fields == nil {
		sh.Fields = map[string]*Field{}
	}
	sh.Answers++
	sh.walk(w.tree(function), v, 0)
	w.dirty = true
	w.save(false)
}

// wants tells whether another answer of a function adds evidence.
func (w *Watch) wants(site, function string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	cur := w.current(site)
	if cur == nil || len(w.tree(function).sub) == 0 {
		return false
	}
	sh := cur.Shapes[function]
	if sh == nil || sh.Answers < settledAnswers {
		return true
	}
	if sh.Answers >= maxAnswers {
		return false
	}
	for _, p := range w.o.Fields(function) {
		if f := sh.Fields[p]; f == nil || f.In < minSeen {
			return true
		}
	}
	return false
}

func (w *Watch) current(site string) *Version {
	if vs := w.st.Sites[site]; len(vs) > 0 {
		return vs[len(vs)-1]
	}
	return nil
}

func (w *Watch) tree(function string) *node {
	if t, ok := w.trees[function]; ok {
		return t
	}
	root := &node{}
	for _, p := range w.o.Fields(function) {
		n := root
		for name := range strings.SplitSeq(p, ".") {
			next := n.sub[name]
			if next == nil {
				if n.sub == nil {
					n.sub = map[string]*node{}
				}
				next = &node{path: strings.TrimPrefix(n.path+"."+name, ".")}
				n.sub[name] = next
			}
			n = next
		}
	}
	w.trees[function] = root
	return root
}

func (s *Shape) walk(n *node, v any, depth int) {
	if len(n.sub) == 0 || depth > maxDepth {
		return
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			s.walk(n, e, depth+1)
		}
	case map[string]any:
		if numberKeyed(x) { // PHP's list with gaps
			for _, e := range x {
				s.walk(n, e, depth+1)
			}
			return
		}
		for name, sub := range n.sub {
			f := s.Fields[sub.path]
			if f == nil {
				f = &Field{}
				s.Fields[sub.path] = f
			}
			f.In++
			val, ok := x[name]
			if !ok {
				continue
			}
			f.Held++
			if t := typeOf(val); t != "" && !strings.Contains(f.Types, t) {
				f.Types += t
			}
			s.walk(sub, val, depth+1)
		}
	}
}

func numberKeyed(m map[string]any) bool {
	for k := range m {
		if k == "" || strings.Trim(k, "0123456789") != "" {
			return false
		}
	}
	return len(m) > 0
}

// typeOf is the letter of a value's type; "" for null and for an empty
// list, which PHP also sends for an empty object.
func typeOf(v any) string {
	switch x := v.(type) {
	case map[string]any:
		return "o"
	case []any:
		if len(x) > 0 {
			return "l"
		}
	case string:
		return "t"
	case json.Number:
		return "n"
	case bool:
		return "b"
	}
	return ""
}

var typeNames = map[rune]string{'o': "an object", 'l': "a list", 't': "text", 'n': "a number", 'b': "true or false"}

func typeName(types string) string {
	var out []string
	for _, t := range types {
		out = append(out, typeNames[t])
	}
	return strings.Join(out, " or ")
}

// Change is one field that an update changed: gone (Now is ""), or of
// another type.
type Change struct {
	Function string `json:"function"`
	Field    string `json:"field"`
	Was      string `json:"was,omitempty"`
	Now      string `json:"now,omitempty"`
}

// Report is what is known of a site.
type Report struct {
	// Release runs since the day Since; Before is the release before it,
	// "" when none was seen.
	Release string `json:"release"`
	Since   string `json:"since"`
	Before  string `json:"before,omitempty"`
	// Lost are functions the update took away, Changes the fields.
	Lost    []string `json:"lost,omitempty"`
	Changes []Change `json:"changes,omitempty"`
}

// Report compares a site's version with those before it: each function
// with the last version that has enough evidence for it.
func (w *Watch) Report(site string) (Report, bool) {
	if w == nil {
		return Report{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	cur := w.current(site)
	if cur == nil {
		return Report{}, false
	}
	r := Report{Release: cur.Release, Since: cur.First}
	vs := w.st.Sites[site]
	if len(vs) == 1 {
		return r, true
	}
	before := vs[len(vs)-2]
	r.Before = before.Release
	for _, f := range before.Offered {
		if _, ok := slices.BinarySearch(cur.Offered, f); !ok {
			r.Lost = append(r.Lost, f)
		}
	}
	for _, fn := range slices.Sorted(maps.Keys(cur.Shapes)) {
		now := cur.Shapes[fn]
		if now == nil || now.Answers < minAnswers {
			continue
		}
		read := w.o.Fields(fn)
		for _, p := range slices.Sorted(maps.Keys(now.Fields)) {
			f := now.Fields[p]
			if f == nil || f.In < minSeen || !slices.Contains(read, p) {
				continue
			}
			if c, ok := compare(earlier(vs[:len(vs)-1], fn, p), f); ok && (c.Now != "" || w.o.Optional == nil || !w.o.Optional(fn, p)) {
				c.Function, c.Field = fn, p
				r.Changes = append(r.Changes, c)
			}
		}
	}
	return r, true
}

// earlier is the evidence for a field of the last version that has enough
// and sent it: a field stays reported when another update follows.
func earlier(vs []*Version, fn, path string) *Field {
	for _, v := range slices.Backward(vs) {
		if sh := v.Shapes[fn]; sh != nil && sh.Answers >= minAnswers {
			if f := sh.Fields[path]; f != nil && f.In >= minSeen && f.Held > 0 {
				return f
			}
		}
	}
	return nil
}

// compare tells what became of a field: one that was in every object and
// is in none, or whose types have nothing in common.
func compare(was, now *Field) (Change, bool) {
	switch {
	case was == nil:
	case now.Held == 0:
		return Change{Was: typeName(was.Types)}, was.Held == was.In
	case now.Held >= minSeen && was.Held >= minSeen && was.Types != "" && now.Types != "" && !strings.ContainsAny(was.Types, now.Types):
		return Change{Was: typeName(was.Types), Now: typeName(now.Types)}, true
	}
	return Change{}, false
}

// Flush saves what is not saved yet.
func (w *Watch) Flush() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.save(true)
}

// save writes the record at most once in saveEvery, unless now. Another
// moodlemcp may have written meanwhile: of each version the richer
// evidence stays.
func (w *Watch) save(now bool) {
	if !w.dirty || w.o.Save == nil || !now && w.o.Now().Sub(w.saved) < saveEvery {
		return
	}
	w.merge(w.load())
	raw, err := json.Marshal(w.st)
	w.saved = w.o.Now()
	if err == nil && w.o.Save(raw) == nil {
		w.dirty = false
	}
}

func (w *Watch) merge(other state) {
	for site, theirs := range other.Sites {
		ours := w.st.Sites[site]
		if len(ours) == 0 {
			if len(w.st.Sites) < maxSites {
				w.st.Sites[site] = theirs
			}
			continue
		}
		for _, t := range theirs {
			i := slices.IndexFunc(ours, func(v *Version) bool { return v.Version == t.Version })
			if i < 0 {
				// The other one saw an update first, or the version was
				// dropped here as too old and is dropped again below.
				ours = append(ours, t)
				continue
			}
			o := ours[i]
			o.First, o.Last = min(o.First, t.First), max(o.Last, t.Last)
			for _, f := range t.Offered {
				if at, ok := slices.BinarySearch(o.Offered, f); !ok {
					o.Offered = slices.Insert(o.Offered, at, f)
				}
			}
			for fn, sh := range t.Shapes {
				if sh != nil && (o.Shapes[fn] == nil || o.Shapes[fn].Answers < sh.Answers) {
					if o.Shapes == nil {
						o.Shapes = map[string]*Shape{}
					}
					o.Shapes[fn] = sh
				}
			}
		}
		slices.SortStableFunc(ours, func(a, b *Version) int { return strings.Compare(a.Last, b.Last) })
		w.st.Sites[site] = ours[max(0, len(ours)-maxVersions):]
	}
}
