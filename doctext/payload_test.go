// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"encoding/base64"
	"strings"
	"testing"
)

// payload is a run of base64 as figure programs embed it: encoded
// binary, mixed case and digits, hundreds of characters.
var payload = func() string {
	b := make([]byte, 300)
	for i := range b {
		b[i] = byte(i * 7)
	}
	return base64.StdEncoding.EncodeToString(b)
}()

// LaTeXiT tags and long base64 runs leave a PDF's text; the formula
// label around them, invisible text (a scanned page's recognized text),
// URLs, hex digests and base64 shorter than minPayloadRun stay.
func TestPDFDropsEmbeddedPayloads(t *testing.T) {
	t.Parallel()
	sha512 := strings.Repeat("0123456789abcdef", 8) // 128 hex digits
	short := payload[:minPayloadRun-1]
	url := "https://example.org/files/" + strings.Repeat("a1B2", 20) + "/view?id=42"
	content := "BT /F1 10 Tf 72 700 Td (Graph G with x) Tj ET\n" +
		"BT /F1 10 Tf 72 680 Td (<latexit sha1_base64=\"Zm9vYmFyYmF6cXV4\">" + payload + "</latexit>) Tj ET\n" +
		"BT /F1 10 Tf 72 660 Td (" + payload + ") Tj ET\n" +
		"BT /F1 10 Tf 72 640 Td (label ) Tj (" + payload + ") Tj ( end) Tj ET\n" +
		"BT 3 Tr /F1 10 Tf 72 620 Td (Recognized text of a scanned page) Tj ET\n" +
		"BT /F1 10 Tf 72 600 Td (digest " + sha512 + ") Tj ET\n" +
		"BT /F1 10 Tf 72 580 Td (key " + short + ") Tj ET\n" +
		"BT /F1 10 Tf 72 560 Td (see " + url + ") Tj ET\n"
	got := readAll(t, extract(t, fontsPDF(t, &pdfB{}, content, helv)))
	for _, gone := range []string{"latexit", payload[200:240], "sha1_base64"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q stayed in %q", gone, got)
		}
	}
	for _, kept := range []string{"Graph G with x", "label end", "Recognized text of a scanned page", "digest " + sha512, "key " + short,
		"see " + url} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q is missing from %q", kept, got)
		}
	}
}

// dropPayloads on its own: what it removes, what it keeps and whether it
// says so.
func TestDropPayloads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in, want string
		dropped  bool
	}{
		{"plain text", "plain text", false},
		{"<latexit sha1_base64=\"abc\">x</latexit>", "x", true},
		{"a " + payload + "  b", "a b", true},
		{strings.Repeat("A", 200), strings.Repeat("A", 200), false},
		{strings.Repeat("deadbeef", 30), strings.Repeat("deadbeef", 30), false},
		{"latexit is a word", "latexit is a word", false},
	} {
		got, dropped := dropPayloads(tc.in)
		if got != tc.want || dropped != tc.dropped {
			t.Errorf("dropPayloads(%.40q) = %.40q, %v; want %.40q, %v", tc.in, got, dropped, tc.want, tc.dropped)
		}
	}
}
