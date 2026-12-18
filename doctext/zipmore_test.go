// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"strings"
	"testing"
)

// Word headings from styles: a style named "Title" (or "Titel") is level
// 1, a style with an outline level is a heading one below it, and a
// paragraph's own outline level counts too.
func TestDocxTitleAndOutlineLevels(t *testing.T) {
	t.Parallel()
	styles := `<w:styles ` + wNS + `><w:style w:styleId="T"><w:name w:val="Titel"/></w:style>` +
		`<w:style w:styleId="Lv"><w:name w:val="Chapter"/><w:pPr><w:outlineLvl w:val="1"/></w:pPr></w:style></w:styles>`
	body := `<w:p><w:pPr><w:pStyle w:val="T"/></w:pPr><w:r><w:t>Course notes</w:t></w:r></w:p>` + wp("Intro text") +
		`<w:p><w:pPr><w:pStyle w:val="Lv"/></w:pPr><w:r><w:t>Graphs</w:t></w:r></w:p>` + wp("Graph text") +
		`<w:p><w:pPr><w:outlineLvl w:val="0"/></w:pPr><w:r><w:t>Appendix</w:t></w:r></w:p>` + wp("End text")
	d := get(t, docxOf(t, body, "word/styles.xml", styles), "a.docx")
	if got := outlineOf(d); got != "1:Course notes@1-4 | 2:Graphs@3-4 | 1:Appendix@5-6" {
		t.Errorf("outline %q", got)
	}
}

// ODS cells: several paragraphs and headings of a cell join with spaces,
// as do spaces, tabs and line breaks set as elements; a cell's comment
// stays out.
func TestODSCellText(t *testing.T) {
	t.Parallel()
	ods := `<office:document-content xmlns:office="o" xmlns:table="tb" xmlns:text="t"><office:body><office:spreadsheet>
<table:table table:name="Notes"><table:table-row><table:table-cell>` +
		`<office:annotation><text:p>hidden remark</text:p></office:annotation>` +
		`<text:h>Head</text:h><text:p>one<text:s/>two<text:tab/>three<text:line-break/>four</text:p></table:table-cell></table:table-row>
</table:table></office:spreadsheet></office:body></office:document-content>`
	d := get(t, zipOf(t, "content.xml", ods), "n.ods")
	if c, _ := d.Cells(1, "A1", 0); c.Text != "R1: Head one two three four\n" {
		t.Errorf("cells %q", c.Text)
	}
}

// A notebook without a kernel language takes the language_info name for
// its code fences; a raw cell stays as text, a plain-text result shows,
// an image result is named and a source that is neither string nor list
// reads as empty.
func TestNotebookLanguageInfoAndResults(t *testing.T) {
	t.Parallel()
	nb := `{"metadata":{"language_info":{"name":"julia"}},"cells":[
{"cell_type":"raw","source":"raw notes"},
{"cell_type":"code","source":["x = 1"],"outputs":[{"output_type":"execute_result","data":{"text/plain":["2"],"image/png":"AAA="}}]},
{"cell_type":"code","source":17,"outputs":[]}]}`
	got := readAll(t, get(t, []byte(nb), "c.ipynb"))
	for _, want := range []string{"raw notes", "```julia [cell 2]", "Output: 2", "[output image: image/png]", "```julia [cell 3]\n\n```"} {
		if !strings.Contains(got, want) {
			t.Errorf("text %q lacks %q", got, want)
		}
	}
}
