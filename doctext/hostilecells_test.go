// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"strings"
	"testing"
)

// docxNest is a Word document with one table cell opened n times inside
// itself around one paragraph of size letters (a 1.4 KB file of this
// shape once took the whole server down).
func docxNest(t testing.TB, n, size int) []byte {
	t.Helper()
	doc := `<w:document xmlns:w="w"><w:body><w:tbl><w:tr>` + strings.Repeat(`<w:tc>`, n) +
		`<w:p><w:r><w:t>` + strings.Repeat("D", size) + `</w:t></w:r></w:p>` + strings.Repeat(`</w:tc>`, n) +
		`</w:tr></w:tbl></w:body></w:document>`
	return zipOf(t, "word/document.xml", doc)
}

// A cell nested in itself is one cell: its text is kept once, not once
// per closing tag.
//
//nolint:paralleltest // measures its own allocations (runtime.MemStats), so it runs alone
func TestDocxNestedCellsKeepTheirTextOnce(t *testing.T) {
	data := docxNest(t, 2000, 60_000)
	within(t, func(ctx context.Context) {
		d, err := Extract(ctx, data, "a.docx", "", DefaultLimits())
		if err != nil {
			t.Fatalf("err %v", err)
		}
		if c := d.Chars(); c < 60_000 || c > 61_000 {
			t.Errorf("%d characters, want the cell's 60000 once", c)
		}
	})
}

// A table inside a cell belongs to that cell: the outer row keeps its
// cells before and after it, and the inner rows add no rows of their own.
func TestDocxTableInACellStaysInItsCell(t *testing.T) {
	t.Parallel()
	doc := `<w:document xmlns:w="w"><w:body><w:tbl>` +
		`<w:tr><w:tc><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc>` +
		`<w:tc><w:p><w:r><w:t>b</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>in</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:tc>` +
		`<w:tc><w:p><w:r><w:t>c</w:t></w:r></w:p></w:tc></w:tr>` +
		`<w:tr><w:tc><w:p><w:r><w:t>d</w:t></w:r></w:p><w:tbl><w:tr><w:tc><w:p><w:r><w:t>x</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:tc></w:tr>` +
		`</w:tbl></w:body></w:document>`
	d := get(t, zipOf(t, "word/document.xml", doc), "a.docx")
	c, err := d.Read(Selection{}, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	want := "| a | b in | c |\n| --- | --- | --- |\n| d x |\n"
	if !strings.Contains(c.Text, want) || strings.Count(c.Text, "---") != 3 {
		t.Errorf("text %q, want %q", c.Text, want)
	}
}
