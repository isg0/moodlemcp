// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"regexp"
	"strings"
)

// More kinds of a Doc.
const (
	KindLaTeX    = "latex"
	KindBibTeX   = "bibtex"
	KindNotebook = "notebook"
	KindData     = "data"
	KindSVG      = "svg"
	KindArchive  = "archive"
)

// Marker is a line of a code or text file that marks work to do: TODO,
// "your code here", an exercise number.
type Marker struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

var reMarker = regexp.MustCompile(`(?i)\b(?:TODO|FIXME|XXX)\b|your code here|ihr code|hier (?:ergänzen|einfügen|implementieren)|` +
	`implement (?:this|me)|\b(?:aufgabe|exercise|task)\s*\d|NotImplementedError|UnsupportedOperationException|unimplemented!|todo!\(`)

// Markers lists the lines that mark work to do (at most limit, 0: all).
func (d *Doc) Markers(limit int) []Marker {
	var out []Marker
	for _, l := range d.lines {
		if reMarker.MatchString(l.text) {
			out = append(out, Marker{Line: l.unit, Text: clip(strings.TrimSpace(l.text), 120)})
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out
}

var reTestFile = regexp.MustCompile(`(?i)(?:_test\.go|^test_.*\.py|_test\.py|test\.java|tests?\.(?:kt|cs|scala)|\.(?:test|spec)\.[jt]sx?|_spec\.rb|test\.cpp|_test\.(?:c|cc|cpp))$`)

// IsTestFile tells whether a file name is one of a test.
func IsTestFile(name string) bool {
	if i := strings.LastIndexAny(name, "/\\"); i >= 0 {
		name = name[i+1:]
	}
	return reTestFile.MatchString(name)
}

// reLicense: a comment block that is a license header.
var reLicense = regexp.MustCompile(`(?i)copyright|licen[cs]e|spdx-license|all rights reserved`)

// reComment is a comment line of the common languages.
var reComment = regexp.MustCompile(`^\s*(?://|#|/\*|\*|--|%|;|\(\*)`)

// licenseHeader finds a license header at the start of a source file:
// a comment block of at least three lines that names a license or a
// copyright. It returns its lines and the text after it.
func licenseHeader(s string) (n int, rest string) {
	ls := strings.SplitN(s, "\n", 200)
	for n < len(ls) && reComment.MatchString(ls[n]) && !strings.HasPrefix(strings.TrimSpace(ls[n]), "#!") {
		n++
	}
	if n < 3 || !reLicense.MatchString(strings.Join(ls[:n], "\n")) {
		return 0, s
	}
	if n == len(ls) {
		return n, ""
	}
	return n, strings.Join(ls[n:], "\n")
}

// LaTeX

var (
	reTeXHead  = regexp.MustCompile(`^\s*\\(part|chapter|section|subsection|subsubsection|paragraph)\*?(?:\[[^\]]*\])?\{(.*)`)
	reTeXFrame = regexp.MustCompile(`^\s*(?:\\begin\{frame\}(?:<[^>]*>)?(?:\[[^\]]*\])?\{(.*)|\\frametitle\{(.*))`)
	reBibEntry = regexp.MustCompile(`^\s*@(\w+)\s*\{\s*([^,\s]+)`)
)

var texLevels = map[string]int{"part": 1, "chapter": 2, "section": 3, "subsection": 4, "subsubsection": 5, "paragraph": 6}

// readLaTeX keeps LaTeX source as it is (math stays LaTeX, which models
// read best); sectioning commands and frame titles head the outline.
func readLaTeX(ctx context.Context, s string, lim Limits) *Doc {
	b := newBuilder(ctx, KindLaTeX, UnitLine, lim)
	top := 99
	for _, l := range strings.Split(s, "\n") {
		if m := reTeXHead.FindStringSubmatch(l); m != nil {
			top = min(top, texLevels[m[1]])
		}
	}
	lastSec := 0
	b.lines(s, func(l string) int {
		if m := reTeXHead.FindStringSubmatch(l); m != nil {
			lastSec = texLevels[m[1]] - top + 1
			return lastSec
		}
		if reTeXFrame.MatchString(l) {
			return lastSec + 1
		}
		return 0
	})
	b.d.titles = texTitle
	return b.finish()
}

// texTitle is the title of a LaTeX heading line: the text in its braces.
func texTitle(l string) string {
	m := reTeXHead.FindStringSubmatch(l)
	arg := ""
	switch {
	case m != nil:
		arg = m[2]
	default:
		if f := reTeXFrame.FindStringSubmatch(l); f != nil {
			arg = f[1] + f[2]
		}
	}
	depth := 1
	for i, r := range arg {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return strings.TrimSpace(arg[:i])
			}
		}
	}
	return strings.TrimSpace(arg)
}

// readBibTeX reads a bibliography: each entry heads an outline entry.
func readBibTeX(ctx context.Context, s string, lim Limits) *Doc {
	b := newBuilder(ctx, KindBibTeX, UnitLine, lim)
	b.lines(s, func(l string) int {
		if reBibEntry.MatchString(l) {
			return 1
		}
		return 0
	})
	return b.finish()
}

// Notebooks

// notebook is the part of a Jupyter notebook read here.
type notebook struct {
	Cells []struct {
		Type    string          `json:"cell_type"`
		Source  json.RawMessage `json:"source"`
		Outputs []struct {
			Type   string                     `json:"output_type"`
			Text   json.RawMessage            `json:"text"`
			Data   map[string]json.RawMessage `json:"data"`
			EName  string                     `json:"ename"`
			EValue string                     `json:"evalue"`
		} `json:"outputs"`
	} `json:"cells"`
	Metadata struct {
		Kernel struct {
			Language string `json:"language"`
		} `json:"kernelspec"`
		Lang struct {
			Name string `json:"name"`
		} `json:"language_info"`
	} `json:"metadata"`
}

// multiline is a notebook text: a string or a list of strings.
func multiline(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []string
	if json.Unmarshal(raw, &parts) == nil {
		return strings.Join(parts, "")
	}
	return ""
}

// maxOutput is the longest cell output kept.
const maxOutput = 400

// readNotebook reads a Jupyter notebook: Markdown cells with their
// headings, code cells fenced, outputs dropped except short text and
// errors; output images are named only.
func readNotebook(ctx context.Context, data []byte, lim Limits) (*Doc, error) {
	var nb notebook
	if err := json.Unmarshal(data, &nb); err != nil {
		return nil, ErrBroken
	}
	b := newBuilder(ctx, KindNotebook, UnitLine, lim)
	lang := nb.Metadata.Kernel.Language
	if lang == "" {
		lang = nb.Metadata.Lang.Name
	}
	dropped := false
	for i, c := range nb.Cells {
		if b.stop() {
			break
		}
		src := multiline(c.Source)
		switch c.Type {
		case "markdown":
			for _, l := range strings.Split(src, "\n") {
				lv := 0
				if m := reATX.FindStringSubmatch(l); m != nil {
					lv, l = len(m[1]), m[2]
				}
				b.add(l, 0, lv)
			}
		case "code":
			b.add("```"+lang+" [cell "+itoa(i+1)+"]", 0, 0)
			b.add(src, 0, 0)
			b.add("```", 0, 0)
			for _, o := range c.Outputs {
				switch {
				case o.Type == "error":
					b.add("Error: "+clip(o.EName+": "+o.EValue, maxOutput), 0, 0)
				case o.Text != nil:
					b.add("Output: "+clip(strings.TrimSpace(multiline(o.Text)), maxOutput), 0, 0)
				default:
					for mime, v := range o.Data {
						switch {
						case strings.HasPrefix(mime, "image/"):
							b.add("[output image: "+mime+"]", 0, 0)
						case mime == "text/plain":
							b.add("Output: "+clip(strings.TrimSpace(multiline(v)), maxOutput), 0, 0)
						default:
							dropped = true
						}
					}
				}
			}
		default:
			b.add(src, 0, 0)
		}
	}
	if dropped {
		b.d.removed("rich cell outputs (HTML, widgets)")
	}
	return b.finish(), nil
}

// Data files

var reYAMLKey = regexp.MustCompile(`^["']?[A-Za-z_][\w .-]*["']?\s*:`)
var reJSONKey = regexp.MustCompile(`^ {2}"[^"]+"\s*:`)

// readData reads JSON (indented first when it is packed) and YAML; the
// top-level keys head the outline.
func readData(ctx context.Context, ext string, data []byte, lim Limits) *Doc {
	b := newBuilder(ctx, KindData, UnitLine, lim)
	s := toUTF8(data)
	if ext == "json" {
		var out bytes.Buffer
		if json.Indent(&out, []byte(s), "", "  ") == nil {
			s = out.String()
		}
		b.lines(s, func(l string) int {
			if reJSONKey.MatchString(l) {
				return 1
			}
			return 0
		})
		return b.finish()
	}
	b.lines(s, func(l string) int {
		if reYAMLKey.MatchString(l) {
			return 1
		}
		return 0
	})
	return b.finish()
}

// SVG

// readSVG keeps the words of a drawing: its title, description, text and
// labels; the drawing data itself is left out.
func readSVG(ctx context.Context, data []byte, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindSVG, UnitLine, lim)
	var cur strings.Builder
	depth := 0
	err := xmlWalk(data, b.stop, func(t xml.Token) {
		switch e := t.(type) {
		case xml.StartElement:
			if l := attr(e, "aria-label"); l != "" {
				b.add(l, 0, 0)
			}
			switch e.Name.Local {
			case "title", "desc", "text":
				if depth == 0 {
					cur.Reset()
				}
				depth++
			case "tspan":
				if cur.Len() > 0 {
					cur.WriteByte(' ')
				}
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "title", "desc", "text":
				depth--
				if depth == 0 {
					lv := 0
					if e.Name.Local == "title" {
						lv = 1
					}
					b.add(strings.Join(strings.Fields(cur.String()), " "), 0, lv)
				}
			}
		case xml.CharData:
			if depth > 0 {
				cur.Write(e)
			}
		}
	})
	if err != nil && len(b.d.lines) == 0 {
		return nil, ErrBroken
	}
	b.d.removed("drawing data (paths, shapes, styles)")
	return b.finish(), nil
}
