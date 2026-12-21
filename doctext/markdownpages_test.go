// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"testing"
)

// A lecture script exported from LaTeX whose last page is empty (the
// blank back page pdfTeX adds for duplex printing): the Markdown has a
// marker for every page, in order, the first at the very start and a
// blank line before each later one, and it still ends with the marker
// of the empty last page, so a reader who cites "page 3" finds it.
// (A page's one line is its title, hence the headings.)
func TestMarkdownMarksEveryPageUpToAnEmptyLastPage(t *testing.T) {
	t.Parallel()
	d := extract(t, buildPDF(t, nil, helv, false,
		textOps("Chapter one opens the script."),
		textOps("Chapter two closes it."),
		""))
	want := "<!-- page 1 -->\n## Chapter one opens the script.\n\n<!-- page 2 -->\n## Chapter two closes it.\n\n<!-- page 3 -->\n"
	if got := d.Markdown(func(int) string { return "" }); got != want {
		t.Errorf("markdown %q\nwant     %q", got, want)
	}
}
