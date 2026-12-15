// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// svgDrop are the elements left out of an SVG source with everything in
// them: scripts, styles and metadata.
var svgDrop = map[string]bool{"script": true, "style": true, "metadata": true}

// svgEditors are the namespace prefixes of drawing programs' own data.
var svgEditors = map[string]bool{"inkscape": true, "sodipodi": true, "sketch": true, "serif": true, "rdf": true, "cc": true,
	"dc": true}

// svgDropAttr are the attributes left out: path data, point lists and
// inline styles.
var svgDropAttr = map[string]bool{"d": true, "points": true, "style": true}

// SVGSource is the markup of an SVG drawing without its drawing data: path
// data and point lists, styles, scripts, event handlers, embedded images
// (data: links), metadata and editor data are left out; elements, their
// ids, classes, positions, titles and texts stay. One element starts
// each line. Nothing is rasterized.
func SVGSource(ctx context.Context, data []byte, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindSVG, UnitLine, lim)
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	var out strings.Builder
	// open: a start tag is written up to its attributes ("<g id=..."),
	// not yet closed; skip counts the depth inside a dropped element.
	open, skip, elems, dropped := false, 0, 0, false
	for n := 0; ; n++ {
		if n%8192 == 0 && b.stop() {
			break
		}
		t, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if elems == 0 {
				return nil, ErrBroken
			}
			b.d.note(NoteBroken)
			break
		}
		switch e := t.(type) {
		case xml.StartElement:
			if skip > 0 || svgDrop[e.Name.Local] || svgEditors[e.Name.Space] {
				skip++
				dropped = true
				continue
			}
			if open {
				out.WriteByte('>')
			}
			elems++
			out.WriteString("\n<" + xmlName(e.Name))
			for _, a := range e.Attr {
				if svgAttrDropped(a) {
					dropped = true
					continue
				}
				out.WriteString(" " + xmlName(a.Name) + `="` + xmlEscape(a.Value) + `"`)
			}
			open = true
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if open {
				out.WriteString("/>")
				open = false
				continue
			}
			out.WriteString("</" + xmlName(e.Name) + ">")
		case xml.CharData:
			text := strings.Join(strings.Fields(string(e)), " ")
			if skip > 0 || text == "" {
				continue
			}
			if open {
				out.WriteByte('>')
				open = false
			}
			out.WriteString(xmlEscape(text))
		}
	}
	if elems == 0 {
		return nil, ErrBroken
	}
	if open {
		out.WriteString("/>")
	}
	// The markup was read within the time budget: keep it all, even when
	// the deadline stopped the reading.
	b.linesUntil(strings.TrimPrefix(out.String(), "\n"), nil, func() bool { return false })
	if dropped {
		b.d.removed("drawing data (path data, point lists, styles, scripts, embedded images, editor data)")
	}
	return b.finish(), nil
}

// svgAttrDropped tells whether an attribute of an SVG element is left out.
func svgAttrDropped(a xml.Attr) bool {
	switch {
	case svgDropAttr[a.Name.Local] && a.Name.Space == "":
		return true
	case strings.HasPrefix(strings.ToLower(a.Name.Local), "on") && a.Name.Space == "":
		return true
	case svgEditors[a.Name.Space], a.Name.Space == "xmlns" && svgEditors[a.Name.Local]:
		return true
	case a.Name.Local == "href" && strings.HasPrefix(strings.TrimSpace(strings.ToLower(a.Value)), "data:"):
		return true
	}
	return false
}

// xmlName is a raw name with its prefix.
func xmlName(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func xmlEscape(s string) string { return xmlEscaper.Replace(s) }
