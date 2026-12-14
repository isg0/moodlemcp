// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
)

// The fake answers the action events as Moodle's event vault does
// (calendar/classes/local/event/data_access/event_vault.php, 4.5 and
// 5.3): the window timesortfrom..timesortto (both inclusive), sorted by
// timesort then id, after the event aftereventid (a later timesort, or the
// same timesort and a higher id); a limit outside 1..50 is refused
// (calendar/classes/local/api.php). Each event carries its timesort, and
// firstid/lastid name the first and last.
func TestFakeActionEventsLikeMoodle(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() {
		f.ActionEvents = nil
		for i, ts := range []int64{500, 100, 300, 300, 200, 900} {
			f.ActionEvents = append(f.ActionEvents, map[string]any{"id": 10 + i, "name": "E", "timesort": ts, "timestart": ts})
		}
	})
	ws := open(t, f)
	at := func(n int64) time.Time { return time.Unix(n, 0) }
	after := moodle.ActionEventsReq(at(100), at(500), 50)
	after.Params.Set("aftereventid", "12") // timesort 300, id 12: then 13 (300), 10 (500)
	res, err := ws.Run(t.Context(), []moodle.Req{
		moodle.ActionEventsReq(at(100), at(500), 50), moodle.ActionEventsReq(at(150), at(300), 50), after,
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(r moodle.Res) []int64 {
		evs, err := moodle.ActionEvents(r)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for i, e := range evs {
			if i > 0 && e.TimeSort < evs[i-1].TimeSort {
				t.Errorf("not sorted by timesort: %+v", evs)
			}
			out = append(out, e.ID)
		}
		return out
	}
	for i, want := range [][]int64{{11, 14, 12, 13, 10}, {14, 12, 13}, {13, 10}} {
		if got := ids(res[i]); !slices.Equal(got, want) {
			t.Errorf("request %d: %v, want %v", i, got, want)
		}
	}
	var page struct {
		FirstID, LastID *int64
	}
	if err := json.Unmarshal(res[1].Raw, &page); err != nil || page.FirstID == nil || *page.FirstID != 14 || *page.LastID != 13 {
		t.Errorf("firstid/lastid: %s", res[1].Raw)
	}
	f.AllowInvalid = true
	var out any
	for _, n := range []string{"0", "51"} {
		r := moodle.ActionEventsReq(at(100), at(500), 1)
		r.Params.Set("limitnum", n)
		if err := ws.Call(t.Context(), moodle.FnActionEvents, r.Params, &out); err == nil {
			t.Errorf("limitnum %s accepted", n)
		}
	}
}

// A reply's answer is Moodle's: the new post id, warnings, the post as
// the forum's post exporter sends it and the success messages.
func TestFakeReplyAnswerIsAPostExport(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	ws := open(t, f)
	raw, err := ws.Write(t.Context(), moodle.AddPostReq(1001, "Re: Exam dates", "<p>Thanks</p>"))
	if err != nil {
		t.Fatal(err)
	}
	var ans struct {
		PostID   int64            `json:"postid"`
		Warnings []any            `json:"warnings"`
		Messages []map[string]any `json:"messages"`
		Post     map[string]any   `json:"post"`
	}
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	p := ans.Post
	author, _ := p["author"].(map[string]any)
	if ans.PostID == 0 || ans.Warnings == nil || len(ans.Messages) != 2 || toID(p["id"]) != ans.PostID ||
		p["subject"] != "Re: Exam dates" || toID(p["parentid"]) != 1001 || p["hasparent"] != true ||
		toID(p["discussionid"]) != 101 || author == nil || toID(author["id"]) != testmoodle.UserID || p["capabilities"] == nil {
		t.Errorf("answer: %s", raw)
	}
}

func toID(v any) int64 {
	n, _ := v.(float64)
	return int64(n)
}

// The fake answers at most limitnum action events, the first by timesort.
func TestFakeActionEventsHonorTheLimit(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.Lock(func() {
		f.ActionEvents = nil
		for i, ts := range []int64{500, 100, 300, 300, 200} {
			f.ActionEvents = append(f.ActionEvents, map[string]any{"id": 10 + i, "name": "E", "timesort": ts})
		}
	})
	ws := open(t, f)
	res, err := ws.Run(t.Context(), []moodle.Req{moodle.ActionEventsReq(time.Unix(0, 0), time.Unix(1000, 0), 2)})
	if err != nil {
		t.Fatal(err)
	}
	evs, err := moodle.ActionEvents(res[0])
	if err != nil || len(evs) != 2 || evs[0].ID != 11 || evs[1].ID != 14 {
		t.Errorf("events: %+v %v", evs, err)
	}
}
