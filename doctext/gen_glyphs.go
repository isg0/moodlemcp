// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

//go:build ignore

// gen_glyphs writes glyphtable.go, the characters of the glyph names of
// TeX's math fonts, from published TeX Live files:
//
//   - the AFM files of the Computer Modern and AMS fonts (cmsy10, cmmi10,
//     cmex10, msam10, msbm10; amsfonts, SIL Open Font License 1.1): the
//     glyph name of each code of the font's built-in encoding;
//   - LaTeX's symbol declarations (base/fontmath.ltx, amsfonts.sty,
//     amssymb.sty; LaTeX Project Public License 1.3c): the command each
//     code of those fonts sets (\varsubsetneqq is msbm code 0x26);
//   - unicode-math's command table (unicode-math-table.tex, LPPL 1.3c)
//     and its aliases of LaTeX's names (unicode-math-xetex.sty: \diamond
//     is \smwhtdiamond, \alpha is \mitalpha): the character of each
//     command;
//   - the tex4ht font tables of the same fonts (tex4ht/ht-fonts/unicode,
//     LPPL 1.3c): the Unicode text of the codes no command names (size
//     variants, letters), and where the commands of one code disagree;
//   - Adobe's glyph list (fonts/map/glyphlist/glyphlist.txt, Apache
//     License 2.0), to tell names only TeX uses from Adobe's.
//
// Joining them by code gives each glyph name its character; the
// tables hold facts (name, code point) taken from those files, no part of
// their text. Run: go generate ./doctext (texmf root: -texmf, default
// /usr/share/texmf-dist).
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// sources: each font family by its AFM and tex4ht file under the texmf
// root.
// root, and the LaTeX symbol font name its declarations use.
var sources = []struct{ family, afm, htf, symfont string }{
	{"cmsy", "fonts/afm/public/amsfonts/cm/cmsy10.afm", "tex4ht/ht-fonts/unicode/cm/cmsy.htf", "symbols"},
	{"cmmi", "fonts/afm/public/amsfonts/cm/cmmi10.afm", "tex4ht/ht-fonts/unicode/cm/cmmi.htf", "letters"},
	{"cmex", "fonts/afm/public/amsfonts/cm/cmex10.afm", "tex4ht/ht-fonts/unicode/cm/cmex.htf", "largesymbols"},
	{"msam", "fonts/afm/public/amsfonts/symbols/msam10.afm", "tex4ht/ht-fonts/unicode/ams/symbols/msam.htf", "AMSa"},
	{"msbm", "fonts/afm/public/amsfonts/symbols/msbm10.afm", "tex4ht/ht-fonts/unicode/ams/symbols/msbm.htf", "AMSb"},
}

// declFiles: LaTeX's symbol declarations, under the texmf root.
var declFiles = []string{"tex/latex/base/fontmath.ltx", "tex/latex/amsfonts/amsfonts.sty", "tex/latex/amsfonts/amssymb.sty"}

// unicodeMath and unicodeMathAliases: unicode-math's command table and
// the file of its aliases, under the texmf root.
const (
	unicodeMath        = "tex/latex/unicode-math/unicode-math-table.tex"
	unicodeMathAliases = "tex/latex/unicode-math/unicode-math-xetex.sty"
)

// overrides replace what the sources say, for a reason: negationslash
// is the combining long solidus, which the reader joins with the
// relation after it (LaTeX's \not; tex4ht: the fraction slash); the
// sized radicals of cmex are the root sign \sqrt sets (LaTeX declares
// them with \DeclareMathRadical, which names no symbol, and tex4ht
// gives these codes the placeholder U+2218).
var overrides = map[string]string{
	"negationslash": "\u0338",
	"radicalbig":    "\u221a",
	"radicalBig":    "\u221a",
	"radicalbigg":   "\u221a",
	"radicalBigg":   "\u221a",
}

// rePiece: the pieces of built-up symbols (cmex delimiters, the hooks
// of cmmi \hookrightarrow); alone they show nothing, so they get no character (the reader's rePiece, kept equal by
// a test).
var rePiece = regexp.MustCompile(`^(?:(?:paren|bracket|brace|arrow|arrowdbl|radical)(?:left|right)?(?:tp|bt|ex|mid|vertex|vertexdbl)|arrowhook(?:left|right)|vextend\w*|bracehtip\w*)$`)

var reAFM = regexp.MustCompile(`^C (\d+) ;.*\bN ([^ ;]+) ;`)

func main() {
	texmf := flag.String("texmf", "/usr/share/texmf-dist", "the texmf root")
	out := flag.String("out", "glyphtable.go", "the file to write")
	flag.Parse()
	agl := readAGL(filepath.Join(*texmf, "fonts/map/glyphlist/glyphlist.txt"))
	cmds := readUnicodeMath(filepath.Join(*texmf, unicodeMath), filepath.Join(*texmf, unicodeMathAliases))
	decls := map[string]map[int][]string{} // symbol font -> code -> commands
	for _, f := range declFiles {
		readDecls(filepath.Join(*texmf, f), decls)
	}
	byName := map[string]map[string]string{} // name -> family -> text
	for _, s := range sources {
		names := readAFM(filepath.Join(*texmf, s.afm))
		texts := readHTF(filepath.Join(*texmf, s.htf))
		for c, name := range names {
			t, ok := byCommand(decls[s.symfont][c], cmds, texts[c])
			if !ok {
				t, ok = texts[c]
			}
			if o, over := overrides[name]; over {
				t, ok = o, true
			}
			if !ok || !usable(name, t) {
				continue
			}
			if byName[name] == nil {
				byName[name] = map[string]string{}
			}
			if old, seen := byName[name][s.family]; seen && old != t {
				log.Printf("%s: %s is both %q and %q; keeping the first", s.family, name, old, t)
				continue
			}
			byName[name][s.family] = t
		}
	}
	only, shared := map[string]string{}, map[string]string{}
	family := map[string]map[string]string{}
	for name, fams := range byName {
		var texts []string
		for _, t := range fams {
			texts = append(texts, t)
		}
		slices.Sort(texts)
		a, inAGL := agl[name]
		agree := slices.Compact(texts)
		switch {
		case len(agree) == 1 && !inAGL:
			only[name] = agree[0]
		case len(agree) == 1 && a == agree[0]:
			shared[name] = agree[0]
		default:
			for f, t := range fams {
				if family[f] == nil {
					family[f] = map[string]string{}
				}
				family[f][name] = t
			}
		}
	}
	var b bytes.Buffer
	b.WriteString("// Code generated by gen_glyphs.go from TeX Live files (AFM, LaTeX, unicode-math, tex4ht); DO NOT EDIT.\n" +
		"// gen_glyphs.go names the files and their licenses.\n\npackage doctext\n\n")
	writeMap(&b, "texGlyphs are the glyph names of TeX's math fonts that Adobe's glyph list lacks, read the same in every\n"+
		"// font that has them.", "texGlyphs", only)
	writeMap(&b, "texAdobeGlyphs are the glyph names of TeX's math fonts that Adobe's glyph list has with the same character.",
		"texAdobeGlyphs", shared)
	b.WriteString("// texFamilyGlyphs are the glyph names whose character depends on the font (AMS \"triangle\" is ▵, cmsy\n" +
		"// \"triangle\" is △) or differs from Adobe's glyph list, by font family.\nvar texFamilyGlyphs = map[string]map[string]rune{\n")
	for _, f := range sortedKeys(family) {
		fmt.Fprintf(&b, "%q: {\n", f)
		writeEntries(&b, family[f])
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, src, 0o600); err != nil {
		log.Fatal(err)
	}
}

// byCommand is the character of a code by the commands that set it: the
// one they agree on, else the tex4ht text where it is one of theirs.
func byCommand(names []string, cmds map[string]string, htf string) (string, bool) {
	var texts []string
	for _, n := range names {
		if t, ok := cmds[n]; ok {
			texts = append(texts, t)
		}
	}
	slices.Sort(texts)
	texts = slices.Compact(texts)
	switch {
	case len(texts) == 1:
		return texts[0], true
	case slices.Contains(texts, htf):
		return htf, true
	}
	return "", false
}

var (
	reDecl = regexp.MustCompile(`\\DeclareMath(?:Symbol|Delimiter)\{?(\\[A-Za-z]+|[^\\{}\s])\}?\s*\{\\\w+\}\s*` +
		`\{(\w+)\}\s*\{"([0-9A-Fa-f]+)\}(?:\s*\{(\w+)\}\s*\{"([0-9A-Fa-f]+)\})?`)
	reUnicodeMath = regexp.MustCompile(`\\UnicodeMathSymbol\{"([0-9A-Fa-f]+)\}\{\\([A-Za-z]+)\s*\}`)
	reAlias       = regexp.MustCompile(`(?m)^\\protected\\def\\([A-Za-z]+)\{(?:\\mathord\{)?\\([A-Za-z]+)\}`)
	reHexbox      = regexp.MustCompile(`\\edef\\([A-Za-z]+)\{\\noexpand\\mathhexbox\{\\hexnumber@\\sym(\w+)\}([0-9A-Fa-f]{2})\}`)
)

// readDecls adds the \DeclareMathSymbol and \DeclareMathDelimiter
// lines of a LaTeX file to decls: symbol font -> code -> commands
// (without the backslash; a character declared as itself is left to
// the tex4ht table).
func readDecls(path string, decls map[string]map[int][]string) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a path of the texmf tree.
	if err != nil {
		log.Fatal(err)
	}
	add := func(cmd, font, hex string) {
		c, err := strconv.ParseUint(hex, 16, 8)
		if err != nil || font == "" {
			return
		}
		if decls[font] == nil {
			decls[font] = map[int][]string{}
		}
		decls[font][int(c)] = append(decls[font][int(c)], strings.TrimPrefix(cmd, `\`))
	}
	for _, m := range reDecl.FindAllStringSubmatch(string(data), -1) {
		add(m[1], m[2], m[3])
		add(m[1], m[4], m[5])
	}
	for _, m := range reHexbox.FindAllStringSubmatch(string(data), -1) {
		add(m[1], m[2], m[3]) // \maltese: a text symbol of msam
	}
}

// readUnicodeMath reads unicode-math's table (command -> character; the
// first line of a command wins) and adds LaTeX's names: its aliases and
// the Greek letters, which unicode-math sets as math italic ("mitalpha").
func readUnicodeMath(path, aliases string) map[string]string {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a path of the texmf tree.
	if err != nil {
		log.Fatal(err)
	}
	m := map[string]string{}
	for _, g := range reUnicodeMath.FindAllStringSubmatch(string(data), -1) {
		v, err := strconv.ParseUint(g[1], 16, 32)
		if _, seen := m[g[2]]; err == nil && !seen {
			m[g[2]] = string(foldMath(rune(v)))
		}
	}
	for cmd, t := range m {
		if greek, ok := strings.CutPrefix(cmd, "mit"); ok && m[greek] == "" {
			m[greek] = t
		}
	}
	data, err = os.ReadFile(aliases) //nolint:gosec // G304: a path of the texmf tree.
	if err != nil {
		log.Fatal(err)
	}
	for _, g := range reAlias.FindAllStringSubmatch(string(data), -1) {
		if t, ok := m[g[2]]; ok {
			m[g[1]] = t
		}
	}
	return m
}

// usable tells whether a glyph's text belongs in the table: not a letter
// or digit glyph (single-character names; the font's alphabet reads
// them), not a piece, one character, no replacement character, and no
// lone combining mark (an accent placed over the next glyph would join
// the one before it), the negation slash aside.
func usable(name, t string) bool {
	if utf8.RuneCountInString(name) == 1 || rePiece.MatchString(name) || utf8.RuneCountInString(t) != 1 || t == string(unicode.ReplacementChar) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(t)
	return r == '\u0338' || !unicode.Is(unicode.Mn, r)
}

func writeMap(b *bytes.Buffer, doc, name string, m map[string]string) {
	fmt.Fprintf(b, "// %s\nvar %s = map[string]rune{\n", doc, name)
	writeEntries(b, m)
	b.WriteString("}\n\n")
}

func writeEntries(b *bytes.Buffer, m map[string]string) {
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "%q: %s,\n", k, quote(m[k]))
	}
}

// quote writes a character as a Go rune literal, combining marks and
// quote characters escaped.
func quote(t string) string {
	r, _ := utf8.DecodeRuneInString(t)
	if unicode.Is(unicode.Mn, r) || r == '\'' || r == '\\' || r < ' ' {
		return fmt.Sprintf(`'\u%04x'`, r)
	}
	return "'" + string(r) + "'"
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func open(path string) *bufio.Scanner {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a path of the texmf tree.
	if err != nil {
		log.Fatal(err)
	}
	return bufio.NewScanner(bytes.NewReader(data))
}

// readAGL reads Adobe's glyph list: name -> text.
func readAGL(path string) map[string]string {
	m := map[string]string{}
	sc := open(path)
	for sc.Scan() {
		name, hex, ok := strings.Cut(sc.Text(), ";")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		m[name] = codepoints(strings.Fields(hex))
	}
	return m
}

// readAFM reads the encoded glyphs of an AFM file: code -> name.
func readAFM(path string) map[int]string {
	m := map[int]string{}
	sc := open(path)
	for sc.Scan() {
		if g := reAFM.FindStringSubmatch(sc.Text()); g != nil {
			c, _ := strconv.Atoi(g[1])
			m[c] = g[2]
		}
	}
	return m
}

var reEntity = regexp.MustCompile(`(?i)&#x([0-9a-f]+);?`)

// readHTF reads a tex4ht font table: a header "font first last", then
// one line per code from first to last whose first field, between the
// line's first character and its next occurrence, is the code's text
// (characters or &#x...; entities). Mathematical alphanumeric Greek
// (math italic ϵ, ϑ, ϰ) and the math italic dotless i and j read as the
// plain letters, as the rest of
// the tables have it.
func readHTF(path string) map[int]string {
	m := map[int]string{}
	sc := open(path)
	if !sc.Scan() {
		log.Fatalf("%s: empty", path)
	}
	head := strings.Fields(sc.Text())
	if len(head) < 3 {
		log.Fatalf("%s: bad header", path)
	}
	first, _ := strconv.Atoi(head[1])
	last, _ := strconv.Atoi(head[2])
	for c := first; c <= last && sc.Scan(); c++ {
		line := sc.Text()
		if line == "" {
			continue
		}
		d := line[:1]
		end := strings.Index(line[1:], d)
		if end < 0 {
			continue
		}
		field := line[1 : 1+end]
		rest := strings.TrimLeft(line[2+end:], " ")
		if rest == "" || !strings.HasPrefix(rest, d) || !strings.HasPrefix(rest[1:], d) {
			continue // a picture or a class: no plain text
		}
		field = reEntity.ReplaceAllStringFunc(field, func(e string) string {
			v, err := strconv.ParseUint(reEntity.FindStringSubmatch(e)[1], 16, 32)
			if err != nil {
				log.Fatalf("%s: %s", path, e)
			}
			return string(foldMath(rune(v)))
		})
		m[c] = field
	}
	return m
}

// greekStyle is the layout of each style of the mathematical
// alphanumeric Greek letters (U+1D6A8 onward, 58 code points a style).
var greekStyle = []rune("ΑΒΓΔΕΖΗΘΙΚΛΜΝΞΟΠΡϴΣΤΥΦΧΨΩ∇αβγδεζηθικλμνξοπρςστυφχψω∂ϵϑϰϕϱϖ")

// foldMath reads a mathematical Greek letter, the math italic dotless i
// and j, and a fullwidth sign as the plain character.
func foldMath(r rune) rune {
	if r >= 0xff01 && r <= 0xff5e {
		return r - 0xfee0 // a fullwidth form (cmex "tildewide": ～) as its ASCII sign
	}
	switch r {
	case 0x1d6a4:
		return 'ı'
	case 0x1d6a5:
		return 'ȷ'
	}
	if r >= 0x1d6a8 && r <= 0x1d7c9 {
		return greekStyle[(r-0x1d6a8)%58]
	}
	return r
}

func codepoints(hex []string) string {
	var b strings.Builder
	for _, h := range hex {
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return ""
		}
		b.WriteRune(rune(v))
	}
	return b.String()
}
