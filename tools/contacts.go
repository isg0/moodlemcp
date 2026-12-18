// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/isg0/moodlemcp/moodle"
)

// E-mail addresses (docs/security-model.md): the address fields of people
// never reach an answer; in Moodle's free text (descriptions, pages,
// labels, forum posts, moodle_call_readonly) an address is removed only
// when it is a person's of the course: one the answer's person fields
// held, or one of the course's participant list (read once per course and
// kept while the server runs, only when the text holds an address). An
// address used as an example ("alice@mail.com" on an exercise sheet)
// stays. File contents are never changed. When the list cannot be read,
// the text keeps its addresses and the answer says so.

// maxContactCourses caps the courses whose participant lists one answer
// reads (one batch).
const maxContactCourses = 25

// contactsUnread is the note of an answer whose addresses stay because a
// participant list could not be read.
const contactsUnread = "e-mail addresses in the text were kept: the course's participant list could not be read to tell people's addresses from examples"

// contactBook keeps the participants' addresses per site, user and
// course while the server runs.
type contactBook struct {
	mu    sync.Mutex
	lists map[contactKey]map[string]bool
}

type contactKey struct {
	site         string
	user, course int64
}

// contactState is a call's part: the addresses of people the answer's
// person fields held, the courses it read, and whether the user asked for
// contact addresses (includeContacts).
type contactState struct {
	seen    map[string]bool
	courses []int64
	keep    bool
}

// notePerson records the address of a person field (lower case).
func (c *call) notePerson(addr string) {
	if addr = strings.ToLower(strings.TrimSpace(addr)); addr != "" {
		if c.contacts.seen == nil {
			c.contacts.seen = map[string]bool{}
		}
		c.contacts.seen[addr] = true
	}
}

// touch records courses the call read.
func (c *call) touch(ids ...int64) {
	for _, id := range ids {
		if id > 0 && !containsID(c.contacts.courses, id) {
			c.contacts.courses = append(c.contacts.courses, id)
		}
	}
}

func containsID(ids []int64, id int64) bool { return slices.Contains(ids, id) }

// textAddresses are the addresses in the strings of a decoded answer,
// leaving out a file's hit (kind "file": its words are the file's).
func textAddresses(v any, out map[string]bool) {
	switch t := v.(type) {
	case string:
		if strings.Contains(t, "@") {
			for _, a := range reAddress.FindAllString(t, -1) {
				out[strings.ToLower(a)] = true
			}
		}
	case []any:
		for _, e := range t {
			textAddresses(e, out)
		}
	case map[string]any:
		if t["kind"] == "file" {
			return
		}
		for _, e := range t {
			textAddresses(e, out)
		}
	}
}

// answerCourses are the course ids a decoded answer names (courseId,
// courseid keys).
func answerCourses(v any, out *[]int64) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			answerCourses(e, out)
		}
	case map[string]any:
		for k, e := range t {
			if lk := strings.ToLower(k); lk == "courseid" {
				if n, ok := e.(json.Number); ok {
					if id, err := n.Int64(); err == nil && id > 0 && !containsID(*out, id) {
						*out = append(*out, id)
					}
				}
				continue
			}
			answerCourses(e, out)
		}
	}
}

// maskContacts removes from the strings of a decoded answer the addresses
// of people of its courses (see above): the answer (changed in place),
// the note to add ("" for none) and whether an address went.
func (c *call) maskContacts(v any) (any, string, bool) {
	if c.contacts.keep {
		return v, "", false
	}
	found := map[string]bool{}
	textAddresses(v, found)
	if len(found) == 0 {
		return v, "", false
	}
	// The courses the answer names, else those the call read.
	var courses []int64
	answerCourses(v, &courses)
	if len(courses) == 0 {
		courses = c.contacts.courses
	}
	known, ok := c.knownContacts(courses)
	if !ok {
		return v, contactsUnread, false
	}
	n := 0
	return maskKnown(v, known, &n), "", n > 0
}

// maskKnown replaces the addresses of known in the strings of v and
// counts them in n.
func maskKnown(v any, known map[string]bool, n *int) any {
	switch t := v.(type) {
	case string:
		if !strings.Contains(t, "@") {
			return t
		}
		return reAddress.ReplaceAllStringFunc(t, func(a string) string {
			if known[strings.ToLower(a)] {
				*n++
				return addressRemoved
			}
			return a
		})
	case []any:
		for i, e := range t {
			t[i] = maskKnown(e, known, n)
		}
	case map[string]any:
		if t["kind"] == "file" {
			return t
		}
		for k, e := range t {
			t[k] = maskKnown(e, known, n)
		}
	}
	return v
}

// knownContacts are the addresses of the call's person fields and of the
// participants of courses; ok is false when a list could not be read.
func (c *call) knownContacts(courses []int64) (map[string]bool, bool) {
	known := map[string]bool{}
	for a := range c.contacts.seen {
		known[a] = true
	}
	if len(courses) > maxContactCourses {
		return nil, false
	}
	book := c.book
	key := func(id int64) contactKey {
		return contactKey{site: c.ws.Info.SiteURL, user: c.ws.Info.UserID, course: id}
	}
	var need []int64
	book.mu.Lock()
	for _, id := range courses {
		if l, ok := book.lists[key(id)]; ok {
			for a := range l {
				known[a] = true
			}
		} else {
			need = append(need, id)
		}
	}
	book.mu.Unlock()
	if len(need) == 0 {
		return known, true
	}
	if !c.full.Has(moodle.FnParticipants) {
		return nil, false
	}
	reqs := make([]moodle.Req, len(need))
	for i, id := range need {
		reqs[i] = moodle.ParticipantEmailsReq(id)
	}
	// Run answers every request (a refused token or the end of the call
	// is err besides).
	res, runErr := c.full.Run(c.ctx, reqs)
	got := map[int64]map[string]bool{}
	for i, r := range res {
		ps, err := moodle.Participants(r)
		if runErr != nil || r.Err != nil || err != nil {
			return nil, false
		}
		l := map[string]bool{}
		for _, p := range ps {
			if a := strings.ToLower(strings.TrimSpace(p.Email)); a != "" {
				l[a], known[a] = true, true
			}
		}
		got[need[i]] = l
	}
	book.mu.Lock()
	if book.lists == nil {
		book.lists = map[contactKey]map[string]bool{}
	}
	for id, l := range got {
		book.lists[key(id)] = l
	}
	book.mu.Unlock()
	return known, true
}

// contactsAnswer masks the people's addresses in a tool's answer (see
// maskContacts): v as it is when nothing changes, else its decoded form,
// with the note as emailNote, keeping the answer's passcodes when it kept
// them.
func (c *call) contactsAnswer(v any) any {
	raw, err := marshalPlain(v)
	var g any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err != nil || !bytes.Contains(raw, []byte("@")) || dec.Decode(&g) != nil {
		return v
	}
	g, note, changed := c.maskContacts(g)
	m, isMap := g.(map[string]any)
	if !changed && (note == "" || !isMap) {
		return v
	}
	if note != "" {
		m["emailNote"] = note
	}
	out, _ := marshalPlain(g) // decoded JSON always marshals
	pk, ok := v.(passcodeKeeper)
	return maskedAnswer{raw: out, keep: ok && pk.keepsPasscodes()}
}

// maskedAnswer is an answer whose addresses were masked: its JSON, and
// whether it keeps meeting passcodes.
type maskedAnswer struct {
	raw  json.RawMessage
	keep bool
}

func (m maskedAnswer) MarshalJSON() ([]byte, error) { return m.raw, nil }
func (m maskedAnswer) keepsPasscodes() bool         { return m.keep }
