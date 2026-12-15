// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"context"
	"html"
	"regexp"
	"strings"
)

// readText reads plain text and CSV: every line is a unit; the outline
// comes from numbered headings and exercises.
func readText(ctx context.Context, kind, s string, lim Limits) *Doc {
	b := newBuilder(ctx, kind, UnitLine, lim)
	b.lines(s, nil)
	return b.finish()
}

// lines adds the lines of s; heading, when set, gives a line's heading
// level (0: none).
func (b *builder) lines(s string, heading func(string) int) { b.linesUntil(s, heading, b.stop) }

// linesUntil is lines that asks stop every 4096 lines. Text gathered
// before a deadline (SVGSource) is added with a stop that never fires, so
// the part read in time is kept.
func (b *builder) linesUntil(s string, heading func(string) int, stop func() bool) {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	b.d.source = true
	for i, l := range strings.Split(s, "\n") {
		if i%4096 == 0 && stop() {
			return
		}
		b.src = b.base + i + 1
		lv := 0
		if heading != nil {
			lv = heading(l)
		}
		b.add(l, 0, lv)
	}
}

var (
	reATX    = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	reFence  = regexp.MustCompile("^ {0,3}(```|~~~)")
	reSetext = regexp.MustCompile(`^ {0,3}(=+|-+)\s*$`)
)

// readMarkdown reads Markdown: "#" headings (outside code fences) and
// underlined headings.
func readMarkdown(ctx context.Context, s string, lim Limits) *Doc {
	b := newBuilder(ctx, KindMarkdown, UnitLine, lim)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	ls := strings.Split(s, "\n")
	fence := false
	for i, l := range ls {
		if i%4096 == 0 && b.stop() {
			break
		}
		if reFence.MatchString(l) {
			fence = !fence
			b.add(l, 0, 0)
			continue
		}
		lv := 0
		if !fence {
			if m := reATX.FindStringSubmatch(l); m != nil {
				lv = len(m[1])
				l = m[2]
			} else if i+1 < len(ls) && strings.TrimSpace(l) != "" && reSetext.MatchString(ls[i+1]) &&
				!strings.HasPrefix(strings.TrimSpace(l), "-") {
				lv = 1
				if strings.TrimSpace(ls[i+1])[0] == '-' {
					lv = 2
				}
			}
		}
		b.add(l, 0, lv)
	}
	return b.finish()
}

// codeExt maps file extensions to the declarations that head an outline
// entry (first pattern level 1, the rest level 2, unless indentation
// says otherwise).
var codeExt = map[string][]*regexp.Regexp{
	"go": {regexp.MustCompile(`^(?:func|type)\s+\(?\w`)},
	"py": {regexp.MustCompile(`^\s*(?:async\s+)?def\s+\w+|^\s*class\s+\w+`)},
	"java": {regexp.MustCompile(`^\s*(?:(?:public|private|protected|abstract|final|static|sealed)\s+)*(?:class|interface|enum|record)\s+\w+`),
		regexp.MustCompile(`^\s+(?:(?:public|private|protected|static|final|abstract|synchronized)\s+)+[\w<>\[\], ]+\s+\w+\s*\([^;]*$`)},
	"kt": {regexp.MustCompile(`^\s*(?:\w+\s+)*(?:class|interface|object)\s+\w+|^\s*(?:\w+\s+)*fun\s+\w+`)},
	"cs": {regexp.MustCompile(`^\s*(?:(?:public|private|protected|internal|abstract|sealed|static|partial)\s+)*(?:class|interface|enum|struct|record)\s+\w+`),
		regexp.MustCompile(`^\s+(?:(?:public|private|protected|internal|static|async|override|virtual)\s+)+[\w<>\[\], ]+\s+\w+\s*\([^;]*$`)},
	"c": {regexp.MustCompile(`^(?:struct|enum|union|typedef)\s+\w+|^[A-Za-z_][\w \t*]*\b(\w+)\s*\([^;]*\)\s*\{?\s*$`)},
	"cpp": {regexp.MustCompile(`^(?:class|struct|namespace|enum|template\s*<.*>\s*class)\s+\w+|^[A-Za-z_][\w \t*&:<>,]*\b(\w+)\s*\([^;]*\)\s*(?:const)?\s*\{?\s*$`),
		regexp.MustCompile(`^\s+(?:virtual\s+|static\s+)?[\w:<>*& ]+\s+\w+\s*\([^;]*\)\s*(?:const)?\s*(?:override)?\s*\{\s*$`)},
	"js": {regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\*?\s+\w+|^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+\w+|` +
		`^(?:export\s+)?(?:const|let|var)\s+\w+\s*=\s*(?:async\s+)?(?:\([^)]*\)|\w+)\s*=>`)},
	"hs": {regexp.MustCompile(`^(?:module|data|newtype|class|instance|type)\s+\S|^[a-z_][\w']*\s*::`)},
	"r":  {regexp.MustCompile(`^\s*[\w.]+\s*(?:<-|=)\s*function\s*\(`)},
	"m":  {regexp.MustCompile(`^\s*(?:function|classdef)\b|^%%\s*\S`)},
	"rs": {regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:struct|enum|trait|impl|mod)\b`),
		regexp.MustCompile(`^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+\w+`)},
	"sh":  {regexp.MustCompile(`^\s*(?:function\s+\w+|\w+\s*\(\)\s*\{?)`)},
	"sql": {regexp.MustCompile(`(?i)^\s*create\s+(?:or\s+replace\s+)?(?:table|view|function|procedure|index|trigger)\b`)},
	"rb":  {regexp.MustCompile(`^\s*(?:class|module)\s+\w+`), regexp.MustCompile(`^\s*def\s+\w+`)},
	"php": {regexp.MustCompile(`^\s*(?:abstract\s+|final\s+)?(?:class|interface|trait)\s+\w+`),
		regexp.MustCompile(`^\s*(?:(?:public|private|protected|static)\s+)*function\s+\w+`)},
}

func init() {
	for alias, to := range map[string]string{"h": "c", "cc": "cpp", "cxx": "cpp", "hpp": "cpp", "hh": "cpp", "ts": "js", "tsx": "js",
		"jsx": "js", "mjs": "js", "cjs": "js", "lhs": "hs", "scala": "java", "kts": "kt", "pyw": "py", "bash": "sh", "zsh": "sh"} {
		codeExt[alias] = codeExt[to]
	}
}

// notDecl are C-like statements that look like a function head.
var notDecl = regexp.MustCompile(`^\s*(?:if|for|while|switch|return|else|do|catch|sizeof|case)\b`)

// readCode reads source code; declarations head the outline entries.
func readCode(ctx context.Context, ext, s string, lim Limits) *Doc {
	b := newBuilder(ctx, KindCode, UnitLine, lim)
	pats := codeExt[ext]
	if n, rest := licenseHeader(s); n > 0 {
		b.d.removed("license header")
		b.d.source, b.src = true, 1
		b.addOne("[license header, lines 1-"+itoa(n)+"]", 0, 0)
		s, b.base = rest, n
	}
	b.lines(s, func(l string) int {
		if notDecl.MatchString(l) {
			return 0
		}
		for i, p := range pats {
			if !p.MatchString(l) {
				continue
			}
			lv := i + 1
			if l != strings.TrimLeft(l, " \t") && i == 0 && (ext == "py" || ext == "pyw" || ext == "kt" || ext == "kts") {
				lv = 2
			}
			return lv
		}
		return 0
	})
	return b.finish()
}

// HTML

// blockTags end a line in HTML text.
var blockTags = map[string]bool{
	"p": true, "div": true, "br": true, "li": true, "tr": true, "ul": true, "ol": true, "table": true, "section": true,
	"article": true, "header": true, "footer": true, "nav": true, "main": true, "aside": true, "blockquote": true,
	"pre": true, "hr": true, "dt": true, "dd": true, "dl": true, "figure": true, "figcaption": true, "h1": true, "h2": true,
	"h3": true, "h4": true, "h5": true, "h6": true, "title": true, "caption": true, "summary": true, "details": true,
}

// skipTags hold no readable text.
var skipTags = map[string]bool{"script": true, "style": true, "noscript": true, "template": true, "svg": true, "head": false}

// readHTML reads HTML as text: tags dropped, blocks as lines, h1-h6 as
// headings, script and style left out, entities decoded.
func readHTML(ctx context.Context, s string, lim Limits) *Doc {
	b := newBuilder(ctx, KindHTML, UnitLine, lim)
	htmlLines(s, func(text string, level int) { b.add(text, 0, level) }, b.stop)
	return b.finish()
}

// htmlLines calls emit with each line of text of an HTML document and its
// heading level.
func htmlLines(s string, emit func(text string, level int), stop func() bool) {
	var cur strings.Builder
	level, pre := 0, 0
	flush := func() {
		t := cur.String()
		cur.Reset()
		if pre == 0 {
			t = strings.Join(strings.Fields(t), " ")
		}
		if strings.TrimSpace(t) != "" {
			emit(html.UnescapeString(t), level)
		}
	}
	for n := 0; s != ""; n++ {
		if n%4096 == 0 && stop() {
			return
		}
		i := strings.IndexByte(s, '<')
		if i < 0 {
			cur.WriteString(s)
			break
		}
		cur.WriteString(s[:i])
		s = s[i:]
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s, "-->")
			if end < 0 {
				break
			}
			s = s[end+3:]
			continue
		}
		end := strings.IndexByte(s, '>')
		if end < 0 {
			break
		}
		tag := s[1:end]
		s = s[end+1:]
		closing := strings.HasPrefix(tag, "/")
		name := tagName(tag)
		if skipTags[name] && !closing && !strings.HasSuffix(tag, "/") {
			if j := indexCloseTag(s, name); j >= 0 {
				s = s[j:]
			} else {
				s = ""
			}
			continue
		}
		if name == "td" || name == "th" {
			cur.WriteString(" \t ")
		}
		if !blockTags[name] {
			continue
		}
		flush()
		if len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6' {
			level = 0
			if !closing {
				level = int(name[1] - '0')
			}
		}
		if name == "pre" {
			pre = max(0, pre+map[bool]int{true: -1, false: 1}[closing])
		}
	}
	flush()
}

// indexCloseTag is the index of "</name" in s, the name in any case, or
// -1. It does not copy s (a lower-cased copy per element made many
// elements quadratic).
func indexCloseTag(s, name string) int {
	for i := 0; ; {
		j := strings.Index(s[i:], "</")
		if j < 0 {
			return -1
		}
		at := i + j
		if end := at + 2 + len(name); end <= len(s) && strings.EqualFold(s[at+2:end], name) {
			return at
		}
		i = at + 2
	}
}

// tagName is the lower-case name of a tag ("p" of "/p", "br/" or
// "a href=...").
func tagName(tag string) string {
	tag = strings.TrimLeft(tag, "/")
	if i := strings.IndexAny(tag, " \t\r\n/"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(tag)
}

// HTMLText is the text of an HTML fragment, one line per block.
func HTMLText(s string) string {
	var b strings.Builder
	htmlLines(s, func(t string, _ int) {
		b.WriteString(t)
		b.WriteByte('\n')
	}, func() bool { return false })
	return strings.TrimSpace(b.String())
}
