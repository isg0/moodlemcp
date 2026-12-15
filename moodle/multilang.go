// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package moodle

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Moodle's multi-language markup: a site writes a name or a text in
// several languages, and Moodle's filters show the reader's language.
// Web service answers come unfiltered (core_external's settings default
// to no filters), so the markup can arrive as it is:
//
//	<span lang="de" class="multilang">Tutor/in</span><span lang="en" class="multilang">Tutor</span>
//	{mlang de}Tutor/in{mlang}{mlang en}Tutor{mlang}   (the multilang2 filter's form)
//	<lang lang="de">Tutor/in</lang>                    (the old form)
//
// Making the text plain would glue the languages ("Tutor/inTutor"), so
// the answers are read per language first: every string keeps the text
// of the user's language (the site info's lang), else the markup's
// fallback ("other"), else its first language. A name format_string
// already stripped of its tags on the site (formatstringstriptags) comes
// glued and stays so.

var (
	reMlangSpan  = regexp.MustCompile(`(?is)<span\b([^>]*)>(.*?)</span>`)
	reMlangOld   = regexp.MustCompile(`(?is)<lang\b([^>]*)>(.*?)</lang>`)
	reMlangBrace = regexp.MustCompile(`(?is)\{mlang\s+([a-z_-]+)\s*\}(.*?)\{mlang\s*\}`)
	reLangAttr   = regexp.MustCompile(`(?i)\blang\s*=\s*["']?([a-z_-]+)`)
	reMultiClass = regexp.MustCompile(`(?i)\bclass\s*=\s*["'][^"']*\bmultilang\b`)
)

// langBlock is one language's part of the markup at s[from:to].
type langBlock struct {
	from, to int
	lang     string
	text     string
}

// langBlocks finds the markup's blocks of a text in text order.
func langBlocks(s string) []langBlock {
	var blocks []langBlock
	for _, m := range reMlangSpan.FindAllStringSubmatchIndex(s, -1) {
		attrs := s[m[2]:m[3]]
		if l := reLangAttr.FindStringSubmatch(attrs); l != nil && reMultiClass.MatchString(attrs) {
			blocks = append(blocks, langBlock{m[0], m[1], l[1], s[m[4]:m[5]]})
		}
	}
	for _, m := range reMlangOld.FindAllStringSubmatchIndex(s, -1) {
		if l := reLangAttr.FindStringSubmatch(s[m[2]:m[3]]); l != nil {
			blocks = append(blocks, langBlock{m[0], m[1], l[1], s[m[4]:m[5]]})
		}
	}
	for _, m := range reMlangBrace.FindAllStringSubmatchIndex(s, -1) {
		blocks = append(blocks, langBlock{m[0], m[1], s[m[2]:m[3]], s[m[4]:m[5]]})
	}
	for i := range blocks {
		blocks[i].lang = strings.ToLower(strings.ReplaceAll(blocks[i].lang, "-", "_"))
	}
	// Insertion sort by position: few blocks, and stable.
	for i := 1; i < len(blocks); i++ {
		for j := i; j > 0 && blocks[j].from < blocks[j-1].from; j-- {
			blocks[j], blocks[j-1] = blocks[j-1], blocks[j]
		}
	}
	return blocks
}

// chooseLang is the language of the markup to keep: lang ("de" also
// takes "de_du", "en_us" also "en"), else "other", else the first.
func chooseLang(langs []string, lang string) string {
	lang = strings.ToLower(strings.ReplaceAll(lang, "-", "_"))
	base, _, _ := strings.Cut(lang, "_")
	for _, want := range []string{lang, base, "other"} {
		if want == "" {
			continue
		}
		for _, l := range langs {
			if l == want || strings.HasPrefix(l, want+"_") {
				return l
			}
		}
	}
	return langs[0]
}

// pickLanguage keeps the text of one language of the markup in s (see
// chooseLang); the text outside the markup belongs to every language. A
// block inside another one is left out. A text without markup is
// returned as it is.
func pickLanguage(s, lang string) string {
	blocks := langBlocks(s)
	if len(blocks) == 0 {
		return s
	}
	var langs []string
	for _, b := range blocks {
		if !slices.Contains(langs, b.lang) {
			langs = append(langs, b.lang)
		}
	}
	keep := chooseLang(langs, lang)
	var out strings.Builder
	at := 0
	for _, b := range blocks {
		if b.from < at {
			continue
		}
		out.WriteString(s[at:b.from])
		if b.lang == keep {
			out.WriteString(b.text)
		}
		at = b.to
	}
	out.WriteString(s[at:])
	return out.String()
}

// hasLangMarkup is a cheap check for markup in an answer's bytes.
func hasLangMarkup(raw []byte) bool {
	return bytes.Contains(raw, []byte("multilang")) || bytes.Contains(raw, []byte("{mlang")) || bytes.Contains(raw, []byte("<lang"))
}

// langRaw returns an answer with the markup of every string read for
// lang (pickLanguage). An answer without markup, or one that does not
// decode, is returned as it is.
func langRaw(raw json.RawMessage, lang string) json.RawMessage {
	if !hasLangMarkup(raw) {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return raw
	}
	v = langValue(v, lang)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return raw
	}
	return json.RawMessage(bytes.TrimRight(buf.Bytes(), "\n"))
}

// langValue reads the markup of every string in a decoded answer.
func langValue(v any, lang string) any {
	switch x := v.(type) {
	case string:
		return pickLanguage(x, lang)
	case []any:
		for i := range x {
			x[i] = langValue(x[i], lang)
		}
	case map[string]any:
		for k, e := range x {
			x[k] = langValue(e, lang)
		}
	}
	return v
}
