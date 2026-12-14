// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/moodle"
	"github.com/isg0/moodlemcp/netguard"
	"github.com/isg0/moodlemcp/tools"
)

// A handler's attachments reach the answer next to the value, their names
// redacted, their bytes untouched; past the cap the call fails with a
// fixed text.
func TestRegistryAttachments(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	data := []byte("%PDF-1.4 " + testmoodle.Token)
	size := 0
	if err := e.reg.Add(&tools.Tool{Name: "att", InputSchema: map[string]any{"type": "object"},
		Handler: func(context.Context, tools.Session, tools.Policy, tools.Request) (*tools.Result, error) {
			return &tools.Result{Value: map[string]any{"ok": true}, Attachments: []tools.Attachment{
				{MIME: "application/pdf", Data: append(data, make([]byte, size)...), Name: "a-" + testmoodle.Token + ".pdf"},
			}}, nil
		}}); err != nil {
		t.Fatal(err)
	}
	a, err := e.reg.Call(t.Context(), e.sess, e.pol, "att", json.RawMessage(`{}`), tools.Confirm{})
	if err != nil || a.Err != "" || len(a.Attachments) != 1 {
		t.Fatalf("answer %+v %v", a, err)
	}
	at := a.Attachments[0]
	if at.MIME != "application/pdf" || !bytes.Equal(at.Data, data) || strings.Contains(at.Name, testmoodle.Token) || !strings.HasSuffix(at.Name, ".pdf") {
		t.Errorf("attachment %q %q %d bytes", at.MIME, at.Name, len(at.Data))
	}
	size = tools.MaxAttachmentBytes
	a, _ = e.reg.Call(t.Context(), e.sess, e.pol, "att", json.RawMessage(`{}`), tools.Confirm{})
	if !strings.Contains(a.Err, "5 MB") || len(a.Attachments) != 0 {
		t.Errorf("over the cap: %q", a.Err)
	}
}

// callFile runs moodle_read_file on course 12 and returns the whole answer.
func callFile(t *testing.T, e *env, args string) (*tools.Answer, map[string]any) {
	t.Helper()
	a := e.call(tools.ToolReadFile, `{"courseId":12,`+args+`}`, tools.Confirm{})
	var v map[string]any
	if a.Err == "" {
		if err := json.Unmarshal(a.Value, &v); err != nil {
			t.Fatal(err)
		}
	}
	return a, v
}

// as: original sends the file itself (the estimate first, in the value);
// as: image an image downscaled to 1024 pixels; an SVG is never
// rasterized (as: source gives its stripped markup); a sheet's as: source
// shows the formulas.
func TestReadFileAs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	pdf := simplePDF("Graphen", "Bäume")
	url := e.f.AddFile(testmoodle.CourseAlgo, 971, "folien.pdf", "application/pdf", pdf)
	a, v := callFile(t, e, fileArg(url)+`,"as":"original"`)
	if a.Err != "" || len(a.Attachments) != 1 || a.Attachments[0].MIME != "application/pdf" || !bytes.Equal(a.Attachments[0].Data, pdf) ||
		a.Attachments[0].Name != "folien.pdf" {
		t.Fatalf("original pdf %q %+v", a.Err, a.Attachments)
	}
	if v["mode"] != "original" || v["units"] != 2.0 || !strings.Contains(v["original"].(string), "tokens") || v["text"] != nil {
		t.Errorf("original value %v", v)
	}
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"image"`); !strings.Contains(a.Err, "only images") {
		t.Errorf("pdf as image %q", a.Err)
	}
	// Text stays the default: no attachment.
	if a, _ := callFile(t, e, fileArg(url)); a.Err != "" || len(a.Attachments) != 0 {
		t.Errorf("text read %q %d", a.Err, len(a.Attachments))
	}

	var ib bytes.Buffer
	_ = png.Encode(&ib, image.NewGray(image.Rect(0, 0, 2048, 1024)))
	url = e.f.AddFile(testmoodle.CourseAlgo, 972, "graph.png", "image/png", ib.Bytes())
	a, v = callFile(t, e, fileArg(url)+`,"as":"image"`)
	if a.Err != "" || len(a.Attachments) != 1 || a.Attachments[0].MIME != "image/png" {
		t.Fatalf("image %q %+v", a.Err, a.Attachments)
	}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(a.Attachments[0].Data)); err != nil || cfg.Width != 1024 || cfg.Height != 512 {
		t.Errorf("downscaled %+v %v", cfg, err)
	}
	if v["mode"] != "image" || !strings.Contains(v["original"].(string), "about 700 tokens") {
		t.Errorf("image value %v", v)
	}
	a, _ = callFile(t, e, fileArg(url)+`,"as":"original"`)
	if a.Err != "" || len(a.Attachments) != 1 || !bytes.Equal(a.Attachments[0].Data, ib.Bytes()) {
		t.Errorf("original image %q", a.Err)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><title>Baum</title><path d="M0 0 L9 9"/><text>Wurzel</text></svg>`)
	url = e.f.AddFile(testmoodle.CourseAlgo, 973, "baum.svg", "image/svg+xml", svg)
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"image"`); !strings.Contains(a.Err, `as "source"`) {
		t.Errorf("svg as image %q", a.Err)
	}
	a, v = callFile(t, e, fileArg(url)+`,"as":"source"`)
	if text, _ := v["text"].(string); a.Err != "" || !strings.Contains(text, "<title>Baum</title>") || strings.Contains(text, "M0 0") ||
		len(a.Attachments) != 0 || v["mode"] != "source" {
		t.Errorf("svg source %q %v", a.Err, v)
	}

	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	for name, body := range map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="Punkte" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1"><v>7</v></c><c r="B1"><f>A1*2</f><v>14</v></c></row>` +
			`<row r="2"><c r="A2"><v>1</v></c></row></sheetData></worksheet>`,
	} {
		f, _ := w.Create(name)
		_, _ = f.Write([]byte(body))
	}
	_ = w.Close()
	url = e.f.AddFile(testmoodle.CourseAlgo, 974, "punkte.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", zb.Bytes())
	_, v = callFile(t, e, fileArg(url)+`,"mode":"outline"`)
	if !strings.Contains(strings.Join(strList(v["notes"]), " "), `as "source"`) {
		t.Errorf("sheet notes %v", v["notes"])
	}
	a, v = callFile(t, e, fileArg(url)+`,"cells":"1!A1:B2","as":"source"`)
	if a.Err != "" || v["text"] != "R1: 7 | =A1*2\nR2: 1\n" {
		t.Errorf("formulas %q %v", a.Err, v["text"])
	}
	if _, v = callFile(t, e, fileArg(url)+`,"cells":"1!A1:B2"`); v["text"] != "R1: 7 | 14\nR2: 1\n" {
		t.Errorf("values %v", v["text"])
	}
	md := e.f.AddFile(testmoodle.CourseAlgo, 975, "n.md", "text/markdown", []byte("# T\nx\n"))
	if a, _ := callFile(t, e, fileArg(md)+`,"as":"source"`); !strings.Contains(a.Err, "SVG") {
		t.Errorf("md as source %q", a.Err)
	}
	if a, _ := callFile(t, e, fileArg(md)+`,"as":"original"`); a.Err != "" || len(a.Attachments) != 1 || a.Attachments[0].MIME != "text/markdown" {
		t.Errorf("md original %q %+v", a.Err, a.Attachments)
	}

	// Past the attachment cap, below the 10 MB read cap (the server's
	// HTTP cap, as cmd/moodlemcp sets it).
	e = newEnv(t)
	mc := moodle.New(netguard.New(netguard.Options{AllowHTTP: true, AllowAddr: func(netip.Addr) bool { return true }, MaxBytes: 10 << 20}))
	if e.reg, _ = tools.New(mc, tools.Options{Now: func() time.Time { return time.Unix(testmoodle.Now, 0) }}); e.reg == nil {
		t.Fatal("registry")
	}
	big := append([]byte("%PDF-1.4\n"), make([]byte, tools.MaxAttachmentBytes)...)
	url = e.f.AddFile(testmoodle.CourseAlgo, 976, "gross.pdf", "application/pdf", big)
	if a, _ := callFile(t, e, fileArg(url)+`,"as":"original"`); !strings.Contains(a.Err, "5 MB") {
		t.Errorf("big original %q", a.Err)
	}
}

func strList(v any) []string {
	var out []string
	for _, x := range list(v) {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
