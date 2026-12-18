// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"bytes"
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// as original with pages sends only those pages of a PDF, as a new PDF;
// the answer names them and their size.
func TestReadFilePDFPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	long := " " + strings.Repeat("Ein Graph hat Knoten und Kanten. ", 6)
	pdf := simplePDF("Erste Seite"+long, "", "Dritte Seite"+long, "Vierte Seite"+long, "Fuenfte Seite"+long)
	url := e.f.AddFile(testmoodle.CourseAlgo, 981, "folien.pdf", "application/pdf", pdf)
	a, v := callFile(t, e, fileArg(url)+`,"as":"original","pages":"4-5, 1,4"`)
	if a.Err != "" || len(a.Attachments) != 1 {
		t.Fatalf("pages %q %+v", a.Err, a.Attachments)
	}
	at := a.Attachments[0]
	if at.MIME != "application/pdf" || at.Name != "folien (pages 1, 4-5).pdf" {
		t.Errorf("attachment %q %q", at.MIME, at.Name)
	}
	d, err := doctext.Extract(t.Context(), at.Data, "x.pdf", "", doctext.DefaultLimits())
	if err != nil || d.Units() != 3 {
		t.Fatalf("subset %v", err)
	}
	if c, _ := d.Read(doctext.Selection{}, 0); !strings.Contains(c.Text, "Vierte") || strings.Contains(c.Text, "Dritte") {
		t.Errorf("subset text %q", c.Text)
	}
	if v["mode"] != "pages" || v["units"] != 5.0 || fmt.Sprint(v["sentPages"]) != "[1 4 5]" || v["sentBytes"] != float64(len(at.Data)) ||
		!strings.Contains(strings.Join(strList(v["notes"]), " "), "sent pages 1, 4-5 (3 of 5) as a PDF of") ||
		!strings.Contains(v["original"].(string), "3 pages") {
		t.Errorf("value %v", v)
	}
	// The outline points at the page without text.
	_, v = callFile(t, e, fileArg(url)+`,"mode":"outline"`)
	if notes := strings.Join(strList(v["notes"]), " "); !strings.Contains(notes, `pages 2 are mostly images`) {
		t.Errorf("hint %q", notes)
	}
	for args, want := range map[string]string{
		`"pages":"x"`:      "4,9,12-14",
		`"pages":"1,,"`:    "",
		`"pages":" , "`:    "4,9,12-14",
		`"pages":"1-11"`:   "at most 10 pages",
		`"pages":"6"`:      "outside the document",
		`"pages":"2-1"`:    "4,9,12-14",
		`"pages":"1,2-3-"`: "4,9,12-14",
	} {
		a, _ := callFile(t, e, fileArg(url)+`,"as":"original",`+args)
		if want == "" && a.Err != "" || want != "" && !strings.Contains(a.Err, want) {
			t.Errorf("%s: %q", args, a.Err)
		}
	}
	// Pages of anything but a PDF are refused.
	txt := e.f.AddFile(testmoodle.CourseAlgo, 982, "notes.txt", "text/plain", []byte("hello"))
	if a, _ := callFile(t, e, fileArg(txt)+`,"as":"original","pages":"1"`); !strings.Contains(a.Err, "only for PDFs") {
		t.Errorf("txt %q", a.Err)
	}
}

// A PDF over 5 MB is not sent whole, but its small pages are; pages
// that make more than 5 MB are refused.
func TestReadFilePDFPagesOfLargeFile(t *testing.T) {
	t.Parallel()
	// The site client reads up to 10 MB, as the server's does.
	e := newEnv(t)
	site, err := moodle.ParseSite(e.f.URL(), true)
	if err != nil {
		t.Fatal(err)
	}
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }, MaxBytes: 10 << 20}))
	if e.reg, err = tools.New(mc, tools.Options{}); err != nil {
		t.Fatal(err)
	}
	e.sess = &tools.StaticSession{SiteURL: site, TokenValue: testmoodle.Token}
	big := "% " + strings.Repeat("x", tools.MaxAttachmentBytes+1000) + "\n"
	pdf := simplePDF("Kleine Seite", "Grosse Seite")
	pdf = bytes.Replace(pdf, []byte("(Grosse Seite) Tj ET"), []byte("(Grosse Seite) Tj ET\n"+big), 1)
	pdf = bytes.Replace(pdf, []byte(fmt.Sprintf("/Length %d", len("BT /F1 12 Tf 72 700 Td 14 TL (Grosse Seite) Tj ET"))),
		[]byte(fmt.Sprintf("/Length %d", len("BT /F1 12 Tf 72 700 Td 14 TL (Grosse Seite) Tj ET\n"+big))), 1)
	url := e.f.AddFile(testmoodle.CourseAlgo, 983, "gross.pdf", "application/pdf", pdf)
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"original"`); !strings.Contains(a.Err, "larger than 5 MB") {
		t.Errorf("whole %q", a.Err)
	}
	a, v := callFile(t, e, fileArg(url)+`,"as":"original","pages":"1"`)
	if a.Err != "" || len(a.Attachments) != 1 || len(a.Attachments[0].Data) > 10_000 || v["units"] != 2.0 {
		t.Errorf("small page %q %v", a.Err, v)
	}
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"original","pages":"2"`); !strings.Contains(a.Err, "choose fewer pages") {
		t.Errorf("large page %q", a.Err)
	}
	broken := e.f.AddFile(testmoodle.CourseAlgo, 984, "kaputt.pdf", "application/pdf", []byte("%PDF-1.4 nothing here"))
	if a, _ := callFile(t, e, fileArg(broken)+`,"as":"original","pages":"1"`); !strings.Contains(a.Err, "damaged") {
		t.Errorf("broken %q", a.Err)
	}
}
