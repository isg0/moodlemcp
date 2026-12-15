// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
)

// SEC 3 / F-FILE 8: the file reads of one registry share a byte budget
// (Options.FileReadBytes). A read waits while it is taken, gives up at its
// deadline without downloading the file, and runs once the budget is
// free again.
func TestFileReadsShareABudget(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedNotes()
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := New(mc, Options{Timeout: 300 * time.Millisecond, FileReadBytes: maxFileBytes,
		Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	sess := &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}
	args := json.RawMessage(`{"courseId":12,"fileUrl":"` + testmoodle.NotesURL + `"}`)
	read := func() *Answer {
		t.Helper()
		a, err := reg.Call(t.Context(), sess, &StaticPolicy{}, ToolReadFile, args, Confirm{})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	// Another read holds the whole budget.
	if err := reg.files.acquire(t.Context(), maxFileBytes); err != nil {
		t.Fatal(err)
	}
	if a := read(); !strings.Contains(a.Err, "budget for files") || f.FileReads != 0 {
		t.Fatalf("a read ran past a taken budget: %q, %d file reads", a.Err, f.FileReads)
	}
	reg.files.release(maxFileBytes)
	if a := read(); a.Err != "" || f.FileReads != 1 {
		t.Fatalf("a read with a free budget: %q, %d file reads", a.Err, f.FileReads)
	}
	// The budget is free again after a read.
	if !reg.files.tryAcquire(maxFileBytes) {
		t.Fatal("a finished read kept its share of the budget")
	}
	reg.files.release(maxFileBytes)
}

func TestFileGate(t *testing.T) {
	t.Parallel()
	g := newFileGate(10)
	if err := g.acquire(t.Context(), 6); err != nil {
		t.Fatal(err)
	}
	// A request past what is left waits, in order, and a canceled one
	// leaves the queue.
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if err := g.acquire(ctx, 5); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waited past its deadline: %v", err)
	}
	got := make(chan error, 1)
	go func() { got <- g.acquire(t.Context(), 8) }()
	waitFor(t, func() bool { return g.waiting() == 1 })
	if g.tryAcquire(1) {
		t.Fatal("a small request jumped the queue")
	}
	g.release(6)
	if err := <-got; err != nil {
		t.Fatal(err)
	}
	// A request above the whole budget takes all of it, never forever.
	g.release(8)
	if err := g.acquire(t.Context(), 50); err != nil {
		t.Fatal(err)
	}
	g.release(50)
	if !g.tryAcquire(10) {
		t.Fatal("the budget is not whole again")
	}
	// A nil gate (no budget) lets every read run.
	var none *fileGate
	if err := none.acquire(t.Context(), 1); err != nil || !none.tryAcquire(1) {
		t.Fatal("a nil gate refused")
	}
	none.release(1)
}

// waitFor polls cond for up to 5 s.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in 5 s")
		}
		time.Sleep(time.Millisecond)
	}
}

// moodle_search's includeFiles takes its downloads from the same budget:
// with the budget taken, it downloads nothing and says why.
func TestSearchFilesShareTheBudget(t *testing.T) {
	t.Parallel()
	f := testmoodle.New(t)
	f.SeedSearch()
	f.AddFile(testmoodle.CourseAlgo, 961, "Skript.txt", "text/plain", []byte("Kapitel 1\nDas Master-Theorem.\n"))
	site, err := moodle.ParseSite(f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }}))
	reg, err := New(mc, Options{Timeout: 2 * time.Second, FileReadBytes: maxFileBytes,
		Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }})
	if err != nil {
		t.Fatal(err)
	}
	sess := &StaticSession{SiteURL: site, TokenValue: testmoodle.Token}
	args := json.RawMessage(`{"query":"Master-Theorem","includeFiles":true}`)
	search := func() string {
		t.Helper()
		a, err := reg.Call(t.Context(), sess, &StaticPolicy{}, ToolSearch, args, Confirm{})
		if err != nil || a.Err != "" {
			t.Fatalf("search: %v %q", err, a.Err)
		}
		return string(a.Value)
	}
	if err := reg.files.acquire(t.Context(), maxFileBytes); err != nil {
		t.Fatal(err)
	}
	if v := search(); f.FileReads != 0 || !strings.Contains(v, "budget for files") {
		t.Fatalf("searched files past a taken budget: %d file reads, %s", f.FileReads, v)
	}
	reg.files.release(maxFileBytes)
	if v := search(); f.FileReads != 1 || !strings.Contains(v, "Skript.txt") {
		t.Fatalf("with a free budget: %d file reads, %s", f.FileReads, v)
	}
	if !reg.files.tryAcquire(maxFileBytes) {
		t.Fatal("a finished search kept its share of the budget")
	}
	reg.files.release(maxFileBytes)
}
