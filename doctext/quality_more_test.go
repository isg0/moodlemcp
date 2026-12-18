// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"fmt"
	"strings"
	"testing"
)

// The other Office math structures, and the fallback copy of alternate
// content, which repeats the choice, left out.
func TestOfficeMathStructures(t *testing.T) {
	t.Parallel()
	r := func(s string) string { return `<m:r><m:t>` + s + `</m:t></m:r>` }
	e := func(s string) string { return `<m:e>` + r(s) + `</m:e>` }
	for _, tc := range []struct{ math, want string }{
		{`<m:sSubSup>` + e("x") + `<m:sub>` + r("i") + `</m:sub><m:sup>` + r("2") + `</m:sup></m:sSubSup>`, "x_i^2"},
		{`<m:sPre><m:sub>` + r("a") + `</m:sub><m:sup>` + r("bc") + `</m:sup>` + e("X") + `</m:sPre>`, "_a^{bc}X"},
		{`<m:rad><m:deg>` + r("3") + `</m:deg>` + e("8") + `</m:rad>`, `\sqrt[3]{8}`},
		{`<m:bar>` + e("z") + `</m:bar>`, `\overline{z}`},
		{`<m:limLow>` + e("lim") + `<m:lim>` + r("n→∞") + `</m:lim></m:limLow>`, "lim_{n→∞}"},
		{`<m:limUpp>` + e("X") + `<m:lim>` + r("") + `</m:lim></m:limUpp>`, "X"},
		{`<m:func><m:fName>` + r("sin") + `</m:fName>` + e("x") + `</m:func>`, "sin x"},
		{`<m:m><m:mr>` + e("1") + e("2") + `</m:mr><m:mr>` + e("3") + e("4") + `</m:mr></m:m>`, "[1, 2; 3, 4]"},
		{`<m:eqArr>` + e("a=b") + e("c=d") + `</m:eqArr>`, "[a=b; c=d]"},
		{`<m:d><m:dPr><m:begChr m:val="["/><m:sepChr m:val=";"/><m:endChr m:val="]"/></m:dPr>` + e("0") + e("1") + `</m:d>`, "[0;1]"},
		{`<m:nary>` + e("f") + `</m:nary>`, "∫f"},
	} {
		s := `<p:sld ` + pNS + ` ` + mNS + ` xmlns:mc="mc"><p:cSld><p:spTree><p:sp><p:txBody><a:p>` +
			`<mc:AlternateContent><mc:Choice><m:oMath>` + tc.math + `</m:oMath></mc:Choice>` +
			`<mc:Fallback><mc:Fallback/><a:r><a:t>copy</a:t></a:r></mc:Fallback></mc:AlternateContent>` +
			`</a:p></p:txBody></p:sp></p:spTree></p:cSld></p:sld>`
		got := readAll(t, get(t, deck(t, s), "m.pptx"))
		if !strings.Contains(got, "\n"+tc.want+"\n") || strings.Contains(got, "copy") {
			t.Errorf("%s: %q, want %q", tc.math, got, tc.want)
		}
	}
}

// ZapfDingbats and Wingdings 2 by name; a symbol code the ToUnicode map
// puts in the private use area; an unknown Wingdings code is a bullet.
func TestPDFSymbolFontsMore(t *testing.T) {
	t.Parallel()
	p := &pdfB{}
	cmap := "begincmap\n1 begincodespacerange <00> <FF> endcodespacerange\n1 beginbfchar <41> <F0E0> endbfchar\nendcmap\n"
	tu := p.stream("", []byte(cmap), true)
	fonts := map[string]string{
		"F1": "<< /Type /Font /Subtype /Type1 /BaseFont /ZapfDingbats >>",
		"F2": "<< /Type /Font /Subtype /TrueType /BaseFont /Wingdings2 >>",
		"F3": fmt.Sprintf("<< /Type /Font /Subtype /TrueType /BaseFont /XYZABC+Wingdings /ToUnicode %d 0 R >>", tu),
	}
	content := "BT /F1 12 Tf 72 700 Td (4u) Tj ET\nBT /F2 12 Tf 72 680 Td (PZ) Tj ET\nBT /F3 12 Tf 72 660 Td (A\\001) Tj ET\n"
	got := readAll(t, extract(t, pdfWithB(t, p, fonts, content)))
	for _, want := range []string{"✔◆", "✓•", "→"} {
		if !strings.Contains(got, want) {
			t.Errorf("text %q lacks %q", got, want)
		}
	}
	if tab, other := symbolFont("Helvetica"); tab != nil || other != 0 {
		t.Error("Helvetica is no symbol font")
	}
	if ligatureName("t_x9") != "" || ligatureName("a_b_c_d_e") != "" || ligatureName("f_f.alt") != "ff" {
		t.Error("ligature names")
	}
}

// A superscript that holds no text leaves nothing behind.
func TestPDFEmptyScript(t *testing.T) {
	t.Parallel()
	content := "BT /F1 12 Tf 72 700 Td (a) Tj /F1 8 Tf 10 5 Td ( ) Tj /F1 12 Tf 10 -5 Td (b) Tj ET\n"
	if got := readAll(t, extract(t, buildPDF(t, nil, helv, false, content))); strings.Contains(got, "^{") || !strings.Contains(got, "a") {
		t.Errorf("text %q", got)
	}
}

// pdfWithB is pdfWith on a builder that already holds objects.
func pdfWithB(t testing.TB, p *pdfB, fonts map[string]string, contents ...string) []byte {
	t.Helper()
	cat := p.add("")
	pagesN := p.add("")
	var res, kids []string
	for _, n := range []string{"F1", "F2", "F3"} {
		res = append(res, fmt.Sprintf("/%s %d 0 R", n, p.add(fonts[n])))
	}
	for _, c := range contents {
		cs := p.stream("", []byte(c), false)
		kids = append(kids, fmt.Sprintf("%d 0 R", p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))))
	}
	p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d /Resources << /Font << %s >> >> >>",
		strings.Join(kids, " "), len(kids), strings.Join(res, " ")))
	p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
	return p.bytes(cat)
}
