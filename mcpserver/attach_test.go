// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/isg0/moodlemcp/internal/testmoodle"
	"github.com/isg0/moodlemcp/tools"
)

// moodle_read_file with as original or image answers through the real
// handler: the JSON text first (it states the cost), then the file as an
// embedded resource (blob) or the image as image content; the structured
// answer stays.
func TestReadFileBinaryContent(t *testing.T) {
	t.Parallel()
	fx := newFixture(t, false)
	pdf := []byte("%PDF-1.4\n% no pages\n")
	pdfURL := fx.f.AddFile(testmoodle.CourseAlgo, 981, "Folien 1.pdf", "application/pdf", pdf)
	var ib bytes.Buffer
	_ = png.Encode(&ib, image.NewGray(image.Rect(0, 0, 2000, 500)))
	pngURL := fx.f.AddFile(testmoodle.CourseAlgo, 982, "graph.png", "image/png", ib.Bytes())

	r := fx.callV2(tools.ToolReadFile, map[string]any{"courseId": testmoodle.CourseAlgo, "fileUrl": pdfURL, "as": "original"}, nil)
	c, _ := r.Result["content"].([]any)
	if len(c) != 2 || r.Result["structuredContent"] == nil {
		t.Fatalf("pdf content %s", r.Raw)
	}
	if text := toolText(t, r); !strings.Contains(text, `"mode":"original"`) {
		t.Errorf("text part %s", text)
	}
	res, _ := c[1].(map[string]any)
	inner, _ := res["resource"].(map[string]any)
	blob, _ := base64.StdEncoding.DecodeString(asString(inner["blob"]))
	if res["type"] != "resource" || inner["mimeType"] != "application/pdf" || !bytes.Equal(blob, pdf) ||
		!strings.HasPrefix(asString(inner["uri"]), "moodlemcp://files/") || !strings.HasSuffix(asString(inner["uri"]), "Folien%201.pdf") {
		t.Errorf("resource %v", res)
	}

	r = fx.callV2(tools.ToolReadFile, map[string]any{"courseId": testmoodle.CourseAlgo, "fileUrl": pngURL, "as": "image"}, nil)
	c, _ = r.Result["content"].([]any)
	if len(c) != 2 {
		t.Fatalf("image content %s", r.Raw)
	}
	img, _ := c[1].(map[string]any)
	data, _ := base64.StdEncoding.DecodeString(asString(img["data"]))
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if img["type"] != "image" || img["mimeType"] != "image/png" || err != nil || cfg.Width != 1024 || cfg.Height != 256 {
		t.Errorf("image %v %+v %v", img["mimeType"], cfg, err)
	}

	// Without as: text only.
	r = fx.callV2(tools.ToolReadFile, map[string]any{"courseId": testmoodle.CourseAlgo, "fileUrl": pngURL}, nil)
	if c, _ := r.Result["content"].([]any); len(c) != 1 {
		t.Errorf("text read has %d parts", len(c))
	}
}

func asString(v any) string { s, _ := v.(string); return s }
