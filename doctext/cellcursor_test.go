// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// The cursor of a cell range names its sheet, so going on reads the same
// sheet.
func TestCellsCursorNamesTheSheet(t *testing.T) {
	t.Parallel()
	var s strings.Builder
	s.WriteString(`<worksheet><sheetData>`)
	for r := 1; r <= 50; r++ {
		fmt.Fprintf(&s, `<row r="%d"><c r="A%d"><v>%d</v></c></row>`, r, r, r)
	}
	s.WriteString(`</sheetData></worksheet>`)
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, f := range [][2]string{
		{"xl/workbook.xml", `<workbook xmlns:r="r"><sheets><sheet name="A" r:id="rId1"/><sheet name="B" r:id="rId2"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="worksheets/sheet2.xml"/></Relationships>`},
		{"xl/worksheets/sheet1.xml", `<worksheet><sheetData><row r="1"><c r="A1"><v>one</v></c></row></sheetData></worksheet>`},
		{"xl/worksheets/sheet2.xml", s.String()},
	} {
		fw, _ := w.Create(f[0])
		_, _ = fw.Write([]byte(f[1]))
	}
	_ = w.Close()
	d := get(t, b.Bytes(), "two.xlsx")
	c, err := d.Cells(2, "A1:A50", 40)
	if err != nil || c.Continue == "" {
		t.Fatalf("chunk %+v, %v", c, err)
	}
	if want := "cells 2!A" + strconv.Itoa(c.To+1) + ":A50"; c.Continue != want {
		t.Errorf("continue %q, want %q", c.Continue, want)
	}
	if f, err := d.Formulas(2, "A1:A50", 40); err != nil || !strings.HasPrefix(f.Continue, "formulas 2!") {
		t.Errorf("formulas continue %q, %v", f.Continue, err)
	}
}
