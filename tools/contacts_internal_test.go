// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// A file's hit keeps its words; the course ids of an answer and of a
// call's parameters are found.
func TestContactWalks(t *testing.T) {
	t.Parallel()
	var v any
	_ = json.Unmarshal([]byte(`{"courseId":12,"hits":[{"kind":"file","snippet":"a@b.example"},{"kind":"page","courseid":13,`+
		`"text":"c@d.example"}],"n":"x@y"}`), &v)
	found := map[string]bool{}
	textAddresses(v, found)
	if len(found) != 1 || !found["c@d.example"] {
		t.Errorf("addresses %v", found)
	}
	n := 0
	maskKnown(v, map[string]bool{"a@b.example": true, "c@d.example": true}, &n)
	if n != 1 || v.(map[string]any)["hits"].([]any)[0].(map[string]any)["snippet"] != "a@b.example" {
		t.Errorf("masked %d: %v", n, v)
	}
	dec := json.NewDecoder(strings.NewReader(`{"courseId":12,"list":[{"courseid":13},{"courseid":12},{"courseid":"x"}]}`))
	dec.UseNumber()
	var w any
	_ = dec.Decode(&w)
	var ids []int64
	answerCourses(w, &ids)
	slices.Sort(ids)
	if !slices.Equal(ids, []int64{12, 13}) {
		t.Errorf("answer courses %v", ids)
	}
	got := paramCourses(url.Values{"courseid": {"5"}, "courseids[0]": {"6"}, "courseids[1]": {"x"}, "options[ids][0]": {"7"}})
	slices.Sort(got)
	if !slices.Equal(got, []int64{5, 6}) {
		t.Errorf("parameter courses %v", got)
	}
}

// Too many courses, or a site that cannot be reached, leave the text as
// it is.
func TestContactListsUnreadable(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	k := &kit{client: mc, reg: &Registry{}}
	c, err := k.openUnrestricted(t.Context(), &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}, &StaticPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	many := make([]int64, maxContactCourses+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	if _, ok := c.knownContacts(many); ok {
		t.Error("more courses than the cap were read")
	}
	f.Server.Close()
	if _, ok := c.knownContacts([]int64{testmoodle.CourseAlgo}); ok {
		t.Error("a site that cannot be reached gave a list")
	}
}
