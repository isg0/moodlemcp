// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The exact ends of what the PDF reader takes: the first and last byte
// of a file, the depth of a tree, a page's limits.

func TestScanObjectsAtTheFirstByte(t *testing.T) {
	t.Parallel()
	if f := scanned("trailer<</Root 1 0 R>>", DefaultLimits()); f.trailer["Root"] == nil {
		t.Error("a trailer at the first byte was missed")
	}
	if f := scanned("obj\n1 0 obj\n7\nendobj", DefaultLimits()); f.objs[1] != int64(7) {
		t.Errorf("an object after a stray obj: %v", f.objs)
	}
	for s, want := range map[string]bool{"1 0 obj": true, "x1 0 obj": false, ">1 0 obj": true} {
		if _, _, ok := objHeader([]byte(s), strings.Index(s, "obj")); ok != want {
			t.Errorf("%q: a header: %v", s, ok)
		}
	}
}

// An object stream may be empty, and an offset may not lie before or at
// the end of its data.
func TestObjectStreamEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		n, first int64
		data     string
		broken   bool
		want     map[int64]any
	}{
		{0, 0, "", false, nil},
		{3, 3, "   ", false, nil},
		{4, 0, "   ", true, nil},
		{0, 4, "   ", true, nil},
		{-1, 0, "   ", true, nil},
		{0, -1, "   ", true, nil},
		{1, 4, "5 0 7", false, map[int64]any{5: int64(7)}},
		{2, 8, "5 0 6 1 7", false, map[int64]any{5: int64(7)}},
		{2, 9, "5 0 6 -2 7", false, map[int64]any{5: int64(7)}},
	} {
		f := scanned("", DefaultLimits())
		f.objs[1] = &pstream{dict: pdict{"Type": pname("ObjStm"), "N": tc.n, "First": tc.first}, raw: []byte(tc.data)}
		f.loadObjectStreams()
		if f.broken != tc.broken || len(f.objs) != 1+len(tc.want) {
			t.Errorf("N %d, First %d, %q: broken %v, objects %v", tc.n, tc.first, tc.data, f.broken, f.objs)
		}
		for n, v := range tc.want {
			if f.objs[n] != v {
				t.Errorf("N %d, First %d, %q: object %d is %v", tc.n, tc.first, tc.data, n, f.objs[n])
			}
		}
	}
}

// Strings of no object (the trailer's) are not encrypted.
func TestStringsOutsideObjectsAreNotDecrypted(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	f.crypt = &pdfCrypt{key: []byte("12345")}
	if got := string(f.str(pstring("plain"), pref{})); got != "plain" {
		t.Errorf("a string of the trailer: %q", got)
	}
	if got := string(f.str(pstring("plain"), pref{n: 1})); got == "plain" {
		t.Error("a string of object 1 was not decrypted")
	}
}

// With no room left a stream is capped, an empty one too.
func TestUnpackWithoutRoom(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	lim.MaxUncompressed = 10
	f := scanned("", lim)
	f.used = 10
	if f.room() != 0 {
		t.Fatalf("room %d", f.room())
	}
	if _, err := f.unpack(strings.NewReader("")); !errors.Is(err, errCapped) || !f.capped {
		t.Errorf("%v, capped %v", err, f.capped)
	}
}

// pageChain is a page tree with n nodes over its one page.
func pageChain(n int) *pdfFile {
	f := scanned("", DefaultLimits())
	f.trailer = pdict{"Root": pdict{"Pages": pref{n: 1}}}
	for i := range int64(n) {
		f.objs[i+1] = pdict{"Kids": []any{pref{n: i + 2}}}
	}
	f.objs[int64(n)+1] = pdict{"Contents": pref{n: 999}}
	return f
}

func TestPageTreeDepth(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]int{1: 1, 64: 1, 65: 0, 200: 0} {
		if got, _ := pageChain(n).pages(); len(got) != want {
			t.Errorf("a page under %d nodes: %d pages, want %d", n, len(got), want)
		}
	}
}

func TestBookmarkCaps(t *testing.T) {
	t.Parallel()
	refs := map[int64]int{1: 1}
	mark := func(more pdict) pdict {
		d := pdict{"Title": pstring("x"), "Dest": []any{pref{n: 1}}}
		for k, v := range more {
			d[k] = v
		}
		return d
	}
	outlines := func(first any) *pdfFile {
		f := scanned("", DefaultLimits())
		f.trailer = pdict{"Root": pdict{"Outlines": pdict{"First": first}}}
		return f
	}
	var nested any
	for range 20 {
		nested = mark(pdict{"First": nested})
	}
	if got := outlines(nested).bookmarks(refs); len(got) != 12 {
		t.Errorf("%d levels, want 12", len(got))
	}
	f := outlines(pref{n: 10})
	for i := range int64(maxBookmarks + 5) {
		f.objs[10+i] = mark(pdict{"Next": pref{n: 11 + i}})
	}
	if got := f.bookmarks(refs); len(got) != maxBookmarks {
		t.Errorf("%d bookmarks, want %d", len(got), maxBookmarks)
	}
}

func TestNamedDestinationCaps(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	tree := func(dests any) pdict { return pdict{"Names": pdict{"Dests": dests}} }
	var node any
	for i := 40; i >= 0; i-- {
		node = pdict{"Names": []any{pstring(strconv.Itoa(i)), int64(i)}, "Kids": []any{node}}
	}
	if got := f.namedDests(tree(node)); len(got) != 33 || got["32"] == nil {
		t.Errorf("%d names from a deep tree, want those of depth 0 to 32", len(got))
	}
	// A node is read while no more than 50,000 names are known.
	many := make([]any, 0, 100_000)
	for i := range 50_000 {
		many = append(many, pstring(strconv.Itoa(i)), int64(0))
	}
	leaf := func(name string) pdict { return pdict{"Names": []any{pstring(name), int64(0)}} }
	got := f.namedDests(tree(pdict{"Names": many, "Kids": []any{leaf("a"), leaf("b")}}))
	if _, b := got["b"]; got["a"] == nil || b {
		t.Errorf("%d names, the 50,002nd read: %v", len(got), b)
	}
}

func TestTitleAndEmphasisOfFewLetters(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 100)
	for _, tc := range []struct {
		lines   []string
		heights []float64
		want    string
	}{
		{[]string{"A", "b"}, []float64{20, 10}, "A"},
		// 100 letters are the most a title has.
		{[]string{long, long + long}, []float64{20, 10}, long},
		{[]string{long + "a", long + long}, []float64{20, 10}, ""},
		// Text of no height gives no body size to compare with.
		{[]string{"A", "body"}, []float64{20, 0.1}, ""},
	} {
		if got := largestLine(tc.lines, tc.heights); got != tc.want {
			t.Errorf("%q in %v: %q, want %q", tc.lines, tc.heights, got, tc.want)
		}
	}
	if got := emphasized([]string{"A", "b"}, []float64{20, 10}, make([]bool, 2)); !slices.Equal(got, []bool{true, false}) {
		t.Errorf("a large letter over a small one: %v", got)
	}
	if got := emphasized([]string{"A", "body"}, []float64{0.2, 0.1}, make([]bool, 2)); got[0] || got[1] {
		t.Errorf("text of no height stands out: %v", got)
	}
	// Bold text stands out while less than half of the page is bold.
	for text, want := range map[string]bool{"abcd": false, "abc": true} {
		if got := emphasized([]string{text, "wxyz"}, []float64{10, 10}, []bool{true, false}); got[0] != want {
			t.Errorf("%q bold beside 4 letters: %v", text, got[0])
		}
	}
	if pageRegions([]float64{5}, [4]float64{0, 5, 10, 5}, true) != nil {
		t.Error("regions on a page of no height")
	}
}

// A square page is no slide.
func TestSquarePagesAreNoSlides(t *testing.T) {
	t.Parallel()
	for box, want := range map[string]int{"0 0 500 500": 0, "0 0 501 500": 2} {
		d, err := Extract(t.Context(), pagesBoxed(t, []string{box, box}, "BT /F1 12 Tf 50 400 Td (one) Tj ET", "BT /F1 12 Tf 50 400 Td (two) Tj ET"), "a.pdf", "", DefaultLimits())
		if err != nil || d.landscape != want {
			t.Errorf("%s: %d wide pages, want %d (%v)", box, d.landscape, want, err)
		}
	}
}

// The text state.

func textPage() *pageText { return newPageText(scanned("", DefaultLimits()), map[any]*pfont{}) }

func TestFontHeightOfSizeZero(t *testing.T) {
	t.Parallel()
	p := textPage()
	p.tm, p.size = identity, 0
	if h := p.fontHeight(); h != 1 {
		t.Errorf("font size 0 gives height %v", h)
	}
}

func TestOperatorCaps(t *testing.T) {
	t.Parallel()
	// The end of the content is read as one more operator.
	for used, stopped := range map[int]bool{maxOps - 2: false, maxOps - 1: true} {
		p := textPage()
		p.ops = used
		p.run([]byte("q"), nil, 0)
		if p.stopped != stopped || p.f.capped != stopped {
			t.Errorf("one more operator after %d: stopped %v", used, p.stopped)
		}
	}
	// Of more than 64 operands the first 64 are kept.
	p := textPage()
	p.run([]byte(strings.Repeat("0 ", 63)+"5 6 TL"), nil, 0)
	if p.l != 5 {
		t.Errorf("the leading is operand %v, want the 64th", p.l)
	}
	p = textPage()
	for range maxSaveDepth + 1 {
		p.save()
	}
	if len(p.saved) != maxSaveDepth || p.over != 1 {
		t.Errorf("%d states saved, %d over", len(p.saved), p.over)
	}
}

func TestPaintWithoutAPathDrawsNothing(t *testing.T) {
	t.Parallel()
	p := textPage()
	p.run([]byte("S f B 0 0 m 9 9 l S"), nil, 0)
	if p.paths != 1 {
		t.Errorf("%d drawings, want 1", p.paths)
	}
}

func TestRunsFollowATrimmedLine(t *testing.T) {
	t.Parallel()
	p := &pageText{}
	p.cur.WriteString("  ab ")
	p.runs = []textRun{{at: 2, text: "ab"}}
	p.newline()
	if !slices.Equal(p.lines, []string{"ab"}) || p.runs[0].line != 0 || p.runs[0].at != 0 {
		t.Errorf("lines %q, run %+v", p.lines, p.runs[0])
	}
}

// An empty string shown with a glyph of an extension font still to come.
func TestHangingGlyphOfAnEmptyString(t *testing.T) {
	t.Parallel()
	p := textPage()
	p.tm, p.size = identity, 10
	p.font = &pfont{codeLen: 1, dw: 0.5, hang: true}
	p.show(nil)
	if p.hangBase == nil || p.hangBase.opens {
		t.Errorf("%+v", p.hangBase)
	}
}

func TestInlineImageKeyNamedEI(t *testing.T) {
	t.Parallel()
	l := &lexer{b: []byte("/F EI ID \x01\x02 EI Q")}
	skipInlineImage(l)
	if rest := string(l.b[l.pos:]); rest != " Q" {
		t.Errorf("goes on at %q", rest)
	}
}

// Page subsets.

func subsetOf(f *pdfFile) *subsetWriter {
	return &subsetWriter{f: f, direct: map[int64]bool{}, ids: map[int64]int64{}, next: 3, maxBytes: 1 << 20}
}

// nest is v inside n arrays.
func nest(v any, n int) any {
	for range n {
		v = []any{v}
	}
	return v
}

// unnest counts the arrays around what stands innermost.
func unnest(v any) (any, int) {
	for n := 0; ; n++ {
		a, ok := v.([]any)
		if !ok {
			return v, n
		}
		v = a[0]
	}
}

func TestSubsetValueDepth(t *testing.T) {
	t.Parallel()
	w := subsetOf(scanned("", DefaultLimits()))
	for n, want := range map[int]any{maxDepth: int64(7), maxDepth + 1: nil} {
		if v, _ := unnest(w.conv(nest(int64(7), n), pref{}, 0)); v != want {
			t.Errorf("a number in %d arrays: %v, want %v", n, v, want)
		}
		var b bytes.Buffer
		writeObj(&b, nest(int64(7), n), 0)
		if !strings.Contains(b.String(), "7") {
			t.Errorf("a number in %d arrays is not written: %s", n, &b)
		}
	}
}

// The writer itself ends a value nested deeper than any copy.
func TestSubsetWriterDepth(t *testing.T) {
	t.Parallel()
	inDicts := func(v any, n int) any {
		for range n {
			v = pdict{"A": v}
		}
		return v
	}
	for name, in := range map[string]func(any, int) any{"arrays": nest, "dictionaries": inDicts} {
		for n, want := range map[int]bool{maxDepth + 2: true, maxDepth + 3: false} {
			var b bytes.Buffer
			writeObj(&b, in(int64(7), n), 0)
			if got := strings.Contains(b.String(), "7"); got != want {
				t.Errorf("a number in %d %s is written: %v", n, name, got)
			}
		}
	}
}

func TestSubsetStringsOfNoObject(t *testing.T) {
	t.Parallel()
	w := subsetOf(scanned("", DefaultLimits()))
	w.f.crypt, w.direct = &pdfCrypt{key: []byte("12345")}, map[int64]bool{0: true, 1: true}
	for n, want := range map[int64]bool{0: true, 1: false} {
		if got, _ := w.conv(pstring("plain"), pref{n: n}, 0).(pstring); (string(got) == "plain") != want {
			t.Errorf("a string of object %d: %q", n, got)
		}
	}
}

func TestSubsetInheritsUpTheTree(t *testing.T) {
	t.Parallel()
	for up, want := range map[int]bool{maxDepth: true, maxDepth + 1: false, 3 * maxDepth: false} {
		f := scanned("", DefaultLimits())
		for i := range int64(up) {
			f.objs[i+1] = pdict{"Parent": pref{n: i + 2}}
		}
		f.objs[int64(up)] = pdict{"Rotate": int64(90)}
		out := subsetOf(f).page(page{d: pdict{"Parent": pref{n: 1}}}, pref{n: 1000})
		if got := out["Rotate"] != nil; got != want {
			t.Errorf("a rotation %d nodes up is inherited: %v", up, got)
		}
	}
}

func TestSubsetNames(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	writeName(&b, "!~ \x7f#")
	if b.String() != "/!~#20#7F#23" {
		t.Errorf("%s", &b)
	}
}

func TestSubsetByteLimits(t *testing.T) {
	t.Parallel()
	stream := func(limit int) error {
		f := scanned("", DefaultLimits())
		f.objs[9] = &pstream{dict: pdict{}, raw: []byte("12345678")}
		w := subsetOf(f)
		w.maxBytes, w.queue, w.ids = limit, []pref{{n: 9}}, map[int64]int64{9: 3}
		return w.copyAll()
	}
	if err := stream(8); err != nil {
		t.Errorf("8 bytes of 8: %v", err)
	}
	if err := stream(7); !errors.Is(err, ErrPagesTooLarge) {
		t.Errorf("8 bytes of 7: %v", err)
	}
	write := func(limit int) ([]byte, error) {
		w := subsetOf(scanned("", DefaultLimits()))
		w.maxBytes = limit
		return w.write(nil)
	}
	whole, err := write(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write(len(whole)); err != nil {
		t.Errorf("a file of exactly the limit: %v", err)
	}
	if _, err := write(len(whole) - 1); !errors.Is(err, ErrPagesTooLarge) {
		t.Errorf("a file a byte over the limit: %v", err)
	}
}

// A copy of many objects ends when its time does, not after the first
// look at the clock.
func TestSubsetStopsInTheMiddle(t *testing.T) {
	t.Parallel()
	f := scanned("", DefaultLimits())
	f.ctx = cancelAfter(1)
	w := subsetOf(f)
	for i := range int64(2 * scanCheck) {
		f.objs[i+1] = i
		w.queue, w.ids[i+1] = append(w.queue, pref{n: i + 1}), i+3
	}
	if err := w.copyAll(); !errors.Is(err, context.Canceled) {
		t.Errorf("%v after %d objects", err, len(w.objs))
	}
}
