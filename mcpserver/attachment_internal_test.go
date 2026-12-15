// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/tools"
)

// SEC 8 / F-FILE 6: only PNG, JPEG, GIF and WebP whose bytes are what
// their type says become image content (what model APIs accept as an
// image); an SVG, HTML and every other file is an embedded resource of
// type application/octet-stream (a PDF stays application/pdf).
func TestAttachmentContentTypes(t *testing.T) {
	t.Parallel()
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpeg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF")
	gif := []byte("GIF89a\x01\x00\x01\x00")
	webp := []byte("RIFF\x10\x00\x00\x00WEBPVP8 ")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	for _, c := range []struct {
		name, mime string
		data       []byte
		image      string // the image type, "" for a resource
		resource   string // the resource type
	}{
		{"graph.png", "image/png", png, "image/png", ""},
		{"photo.jpg", "image/jpeg", jpeg, "image/jpeg", ""},
		{"anim.gif", "image/gif", gif, "image/gif", ""},
		{"pic.webp", "image/webp", webp, "image/webp", ""},
		// Moodle's type is a guess from the name: the bytes decide.
		{"photo.png", "image/png", jpeg, "image/jpeg", ""},
		{"drawing.svg", "image/svg+xml", svg, "", "application/octet-stream"},
		{"fake.png", "image/png", svg, "", "application/octet-stream"},
		{"page.html", "text/html", []byte("<html><script>x</script></html>"), "", "application/octet-stream"},
		{"scan.bmp", "image/bmp", []byte("BM\x00\x00"), "", "application/octet-stream"},
		{"slides.pdf", "application/pdf", []byte("%PDF-1.4\n"), "", "application/pdf"},
		{"notpdf.pdf", "application/pdf", []byte("<html>"), "", "application/octet-stream"},
		{"notes.txt", "text/plain", []byte("Hello"), "", "application/octet-stream"},
		{"blob", "", []byte{0, 1, 2}, "", "application/octet-stream"},
	} {
		out := attachmentContent([]tools.Attachment{{MIME: c.mime, Data: c.data, Name: c.name}})
		if len(out) != 1 {
			t.Fatalf("%s: %d contents", c.name, len(out))
		}
		switch v := out[0].(type) {
		case *mcp.ImageContent:
			if c.image == "" || v.MIMEType != c.image {
				t.Errorf("%s: image of type %q, want %q", c.name, v.MIMEType, c.image)
			}
		case *mcp.EmbeddedResource:
			if c.image != "" || v.Resource.MIMEType != c.resource || string(v.Resource.Blob) != string(c.data) {
				t.Errorf("%s: resource of type %q, want image %q or resource %q", c.name, v.Resource.MIMEType, c.image, c.resource)
			}
		default:
			t.Errorf("%s: content %T", c.name, v)
		}
	}
}
