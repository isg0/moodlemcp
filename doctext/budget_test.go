// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	a85 "encoding/ascii85"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Budgets of a hostile file: it must be answered within this CPU time and
// these allocated bytes, however its content multiplies. The readers
// without their protections took 39 seconds to forever on these files.
const (
	budgetTime  = 4 * time.Second
	budgetAlloc = 200 << 20
)

// within runs fn and fails the test when it uses more than budgetTime of
// CPU (raceSlowdown times that under the race detector) or allocates more
// than budgetAlloc (raceAlloc times). CPU time, not wall-clock time: a
// machine busy with other work slows the test but does not make it use
// more CPU, while a reader that loses its bound burns CPU until the
// 60-second context stops it. The tests calling it do not run in
// parallel, so the counters are theirs (the garbage collector's own CPU
// included, which only adds). Where CPU time cannot be read, wall-clock
// time is checked.
func within(t *testing.T, fn func(ctx context.Context)) {
	t.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	start := time.Now()
	cpu0, haveCPU := cpuTime()
	fn(ctx)
	cpu1, _ := cpuTime()
	took, used := time.Since(start), cpu1-cpu0
	runtime.ReadMemStats(&after)
	t.Logf("took %v (CPU %v), allocated %d MB", took, used, (after.TotalAlloc-before.TotalAlloc)>>20)
	if !haveCPU {
		used = took
	}
	if limit := budgetTime * raceSlowdown; used > limit {
		t.Errorf("used %v of CPU (wall %v), want at most %v", used, took, limit)
	}
	if alloc, limit := after.TotalAlloc-before.TotalAlloc, uint64(budgetAlloc*raceAlloc); alloc > limit {
		t.Errorf("allocated %d MB, want at most %d MB", alloc>>20, limit>>20)
	}
}

// inTime runs one fuzz input with a context of fuzzBudget and fails when
// the readers do not return within fuzzBudget and fuzzGrace (times
// raceSlowdown): a reader that ignores its context or does quadratic work
// is a finding, as a panic is.
func inTime(t *testing.T, fn func(ctx context.Context)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), fuzzBudget)
	defer cancel()
	start := time.Now()
	fn(ctx)
	if took, limit := time.Since(start), (fuzzBudget+fuzzGrace)*raceSlowdown; took > limit {
		t.Errorf("one input took %v, want at most %v", took, limit)
	}
}

// The time of one fuzz input.
const (
	fuzzBudget = 2 * time.Second
	fuzzGrace  = 3 * time.Second
)

// hasNote tells whether a Doc carries a note.
func hasNote(d *Doc, n string) bool { return d != nil && slices.Contains(d.Notes, n) }

// unbounded is the output of a filter run without a limit.
func unbounded(out []byte, _ bool) []byte { return out }

// filterPDF is a one-page PDF whose content stream is data under the
// given /Filter value.
func filterPDF(filter string, data []byte) []byte {
	var b bytes.Buffer
	var offs []int
	obj := func(s string) { offs = append(offs, b.Len()); b.WriteString(s) }
	b.WriteString("%PDF-1.4\n")
	obj("1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n")
	obj("2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n")
	obj("3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Contents 4 0 R>>endobj\n")
	offs = append(offs, b.Len())
	fmt.Fprintf(&b, "4 0 obj<</Length %d/Filter %s>>stream\n", len(data), filter)
	b.Write(data)
	b.WriteString("\nendstream endobj\n")
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, x)
	return b.Bytes()
}

// RunLengthDecode and ASCII85 ("z" is four zero bytes) multiply their
// input; chained, a few kilobytes would unpack to gigabytes. Their output
// counts toward MaxStream and MaxUncompressed as Flate's does, so the
// stream is cut and the Doc says so.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestPDFFilterBombsStayWithinTheLimits(t *testing.T) {
	rl := bytes.Repeat([]byte{0x81, 0x81}, 3<<10) // 6 KB, x64 a stage
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, filterPDF("[/RL /RL /RL]", rl), "a.pdf", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("RL x3: err %v, doc %v", err, d)
		}
	})
	within(t, func(ctx context.Context) {
		enc := make([]byte, a85.MaxEncodedLen(len(rl)))
		enc = enc[:a85.Encode(enc, rl)]
		d, err := Extract(ctx, filterPDF("[/A85 /RL /RL /RL]", append(enc, "~>"...)), "a.pdf", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("A85 then RL: err %v, doc %v", err, d)
		}
	})
}

// The output of RunLengthDecode and ASCIIHexDecode counts toward
// MaxStream and MaxUncompressed.
func TestPDFFilterOutputCountsTowardTheLimits(t *testing.T) {
	t.Parallel()
	small := DefaultLimits()
	small.MaxStream, small.MaxUncompressed = 1<<20, 2<<20
	d, err := Extract(t.Context(), filterPDF("/RL", bytes.Repeat([]byte{0x81, 'a'}, 32<<10)), "a.pdf", "", small)
	if err != nil || !hasNote(d, NoteCapped) {
		t.Errorf("RL past MaxStream (4 MB of 1 MB): err %v, doc %v", err, d)
	}
	z := append([]byte("<~"), bytes.Repeat([]byte("z"), 512<<10)...)
	if d, err := Extract(t.Context(), filterPDF("/A85", append(z, "~>"...)), "a.pdf", "", small); err != nil || !hasNote(d, NoteCapped) {
		t.Errorf("A85 z past MaxStream (2 MB of 1 MB): err %v, doc %v", err, d)
	}
	hex := []byte(strings.Repeat("41", 64<<10) + ">")
	tiny := DefaultLimits()
	tiny.MaxStream = 1 << 10
	if d, err := Extract(t.Context(), filterPDF("/AHx", hex), "a.pdf", "", tiny); err != nil || !hasNote(d, NoteCapped) {
		t.Errorf("AHx past MaxStream: err %v, doc %v", err, d)
	}
}

// A stream names at most maxFilters filters; a longer chain is not
// unpacked.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestPDFFilterChainIsCapped(t *testing.T) {
	chain := "[" + strings.Repeat("/AHx ", 4096) + "]"
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, filterPDF(chain, []byte("41>")), "a.pdf", "", DefaultLimits())
		if err != nil || !hasNote(d, NoteCapped) {
			t.Errorf("chain of 4096: err %v, doc %v", err, d)
		}
	})
	text := []byte("BT /F1 12 Tf 72 700 Td (Hallo) Tj ET")
	enc := []byte(fmt.Sprintf("%X>", text))
	enc = []byte(fmt.Sprintf("%X>", enc))
	d, err := Extract(t.Context(), filterPDF("[/AHx /AHx]", enc), "a.pdf", "", DefaultLimits())
	if err != nil || hasNote(d, NoteCapped) {
		t.Errorf("a chain of two: err %v, notes %v", err, d.Notes)
	}
}

// A PDF made of objects and trailers that never end (an open string) is
// An object stream whose objects all start in one open string is read in
// odsBomb is an OpenDocument spreadsheet of tables whose rows and cells
// Repeated rows and columns of an ODS spread out within one text budget:
// xlsxOf is a workbook of one sheet with the given sheet XML and shared
// Cells far to the right are not padded past column 16384 (XFD, the last
// Many script elements are skipped in linear time (no lower-cased copy of
// The cursor of a cell range names its sheet, so going on reads the same
// A BMP image is described (format and size) and refused for downscaling

// Flate output counts toward MaxUncompressed across streams: two pages
// that each fit alone do not fit together.
func TestPDFTotalUnpackedCountsEveryStream(t *testing.T) {
	t.Parallel()
	page := textOps(strings.Repeat("Wort ", 120_000))
	data := buildPDF(t, nil, helv, true, page, page)
	lim := DefaultLimits()
	lim.MaxUncompressed = int64(len(page)) * 3 / 2
	d, err := Extract(t.Context(), data, "a.pdf", "", lim)
	if err != nil || !hasNote(d, NoteCapped) {
		t.Errorf("two pages over the total: err %v, doc %v", err, d)
	}
	if d, err := Extract(t.Context(), data, "a.pdf", "", DefaultLimits()); err != nil || hasNote(d, NoteCapped) {
		t.Errorf("within the default limits: err %v, doc %v", err, d)
	}
}
