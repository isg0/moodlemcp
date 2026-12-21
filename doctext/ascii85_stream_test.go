// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	a85 "encoding/ascii85"
	"fmt"
	"strings"
	"testing"
)

// Ghostscript with -dASCII85EncodePages and older Distiller versions
// write page content as ASCII85 text, often chained before Flate. The
// last group of a stream is usually partial and is padded with 'u'
// when decoded; 'u' is also an ordinary digit inside the data. Both
// must decode exactly, or the page's text comes out garbled or lost.
func TestPDFASCII85Content(t *testing.T) {
	t.Parallel()
	// A tool that stamps a page wraps its content in streams as short
	// as "q\n" and "Q\n": all of it one partial group.
	for _, piece := range []string{"q\n", "Q\n", "ET\n", "Q"} {
		enc := make([]byte, a85.MaxEncodedLen(len(piece)))
		enc = enc[:a85.Encode(enc, []byte(piece))]
		if got, ok := ascii85(append(enc, "~>"...), -1); !ok || string(got) != piece {
			t.Errorf("ascii85(%q) = %q, %v; want %q", enc, got, ok, piece)
		}
	}
	for _, content := range []string{
		"BT /F1 12 Tf 72 700 Td (Summe) Tj ET\n",
		"BT /F1 12 Tf 72 700 Td (Summary) Tj ET\n",
		"BT /F1 12 Tf 72 700 Td (Aufgabe 3) Tj ET\n",
	} {
		enc := make([]byte, a85.MaxEncodedLen(len(content)))
		enc = enc[:a85.Encode(enc, []byte(content))]
		// Decode it alone, as the filter sees it.
		got, ok := ascii85(append(append([]byte("<~"), enc...), "~>"...), -1)
		if !ok || !bytes.Equal(got, []byte(content)) {
			t.Errorf("ascii85(%q) = %q, %v; want %q", enc, got, ok, content)
		}
		word := content[strings.Index(content, "(")+1 : strings.Index(content, ")")]
		t.Run(word, func(t *testing.T) {
			t.Parallel()
			if !bytes.ContainsRune(enc, 'u') && len(content)%4 < 2 {
				t.Fatalf("%q has neither a 'u' nor a partial last group", content)
			}
			p := &pdfB{}
			cat, pagesN, fontN := p.add(""), p.add(""), p.add(helv)
			cs := p.add(fmt.Sprintf("<< /Filter /ASCII85Decode /Length %d >>\nstream\n%s~>\nendstream", len(enc)+2, enc))
			pg := p.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /Contents %d 0 R >>", pagesN, cs))
			p.set(pagesN, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 /MediaBox [0 0 612 792] /Resources << /Font << /F1 %d 0 R >> >> >>",
				pg, fontN))
			p.set(cat, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesN))
			if text := readAll(t, extract(t, p.bytes(cat))); !strings.Contains(text, word) {
				t.Errorf("page reads %q, want %q", text, word)
			}
		})
	}
}
