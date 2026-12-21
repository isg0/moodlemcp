// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"regexp"
	"strconv"
	"strings"
)

// negation is the character a glyph named "negationslash" stands for:
// TeX sets "∉" as that slash over "∈", so it combines with the glyph
// after it (negate).
const negation = '\u0338'

//go:generate go run gen_glyphs.go

// The names of TeX's math fonts are in glyphtable.go, generated from
// published TeX Live files (gen_glyphs.go says which, with their
// licenses): texGlyphs, texAdobeGlyphs and texFamilyGlyphs.

// reSizedGlyph: the size variants of TeX's extensible symbols
// ("parenleftBig", "summationdisplay", "integraltext", "sixoldstyle").
var reSizedGlyph = regexp.MustCompile(`^(.+?)(?:big|Big|bigg|Bigg|display|text|oldstyle)$`)

// rePiece: the pieces extensible delimiters are built of ("parenlefttp",
// "braceex", "arrowvertex", "vextendsingle") and the hooks LaTeX joins
// with an arrow ("\\hookrightarrow"); alone they show nothing.
var rePiece = regexp.MustCompile(`^(?:(?:paren|bracket|brace|arrow|arrowdbl|radical)(?:left|right)?(?:tp|bt|ex|mid|vertex|vertexdbl)|arrowhook(?:left|right)|vextend\w*|bracehtip\w*)$`)

// isPiece tells whether a glyph name is a piece of a built-up symbol.
func isPiece(name string) bool { return glyphRune(name) == 0 && rePiece.MatchString(name) }

// texGlyphRune is the character of a TeX glyph name, its size variants
// included; 0 when unknown.
func texGlyphRune(name string) rune {
	if r, ok := texGlyphs[name]; ok {
		return r
	}
	if r, ok := texAdobeGlyphs[name]; ok {
		return r
	}
	if m := reSizedGlyph.FindStringSubmatch(name); m != nil {
		if r, ok := glyphs[m[1]]; ok {
			return r
		}
		if r, ok := texGlyphs[m[1]]; ok {
			return r
		}
	}
	return 0
}

// texTabled tells whether the generated tables read a glyph name in a
// font of a family (texFamily): the family's own table, or the names of
// TeX's math fonts, their size variants included.
func texTabled(family, name string) bool {
	if _, ok := texFamilyGlyphs[family][name]; ok {
		return true
	}
	return texGlyphRune(name) != 0
}

// isTeXGlyphName tells whether only TeX's math fonts use a glyph name.
func isTeXGlyphName(name string) bool {
	if _, ok := texGlyphs[name]; ok {
		return true
	}
	for _, m := range texFamilyGlyphs {
		if _, ok := m[name]; ok {
			_, adobe := glyphs[name]
			return !adobe
		}
	}
	return false
}

// texFamilyPattern is a font family of texFamilyGlyphs and the pattern
// of its font names.
type texFamilyPattern struct {
	family string
	re     *regexp.Regexp
}

// texFamilies: the TeX math font families whose glyph names read their
// own way (texFamilyGlyphs) by font name, a subset prefix aside: Computer
// Modern and Latin Modern (Type 1 and PostScript names), bold included.
var texFamilies = []texFamilyPattern{
	{"cmsy", regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:(?:cm|lm)b?sy|LMMathSymbols)`)},
	{"cmmi", regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:(?:cm|lm)mi|LMMathItalic)`)},
	{"cmex", regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:(?:cm|lm)ex|LMMathExtension)`)},
	{"msam", regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?msam`)},
	{"msbm", regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?msbm`)},
}

// texFamily is the family of texFamilyGlyphs a font belongs to by its
// name; "" for any other font.
func texFamily(font string) string {
	for _, f := range texFamilies {
		if f.re.MatchString(font) {
			return f.family
		}
	}
	return ""
}

// fontGlyphRune is the character of a glyph name in a font of a family
// (texFamily): the family's own reading (msbm "kappa" is ϰ), else
// glyphRune. Adobe's ASCII names stay ASCII in every font: cmmi "slash"
// is the "/" of "a/b".
func fontGlyphRune(family, name string) rune {
	if r, ok := glyphs[name]; ok && r < 0x80 {
		return r
	}
	if r, ok := texFamilyGlyphs[family][name]; ok {
		return r
	}
	return glyphRune(name)
}

// presentationLigatures are the letters of the Latin ligature
// characters (U+FB00-U+FB06).
var presentationLigatures = map[rune]string{
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
}

// letterGroups are glyph names of several letters no table spells:
// LaTeX's T1 encoding has "SS" at 0xDF, the capital of ß that
// \MakeUppercase{Straße} sets.
var letterGroups = map[string]string{"SS": "SS"}

// ligatureName is the text of a glyph name made of several glyph names
// ("t_i", "f_f_i.alt"), of several characters ("uni00660074"), of
// several letters ("SS"), or of a ligature character ("fi", "uniFB01");
// else "".
func ligatureName(name string) string {
	name, _, _ = strings.Cut(name, ".")
	if t, ok := letterGroups[name]; ok {
		return t
	}
	if t, ok := presentationLigatures[glyphRune(name)]; ok {
		return t
	}
	if h, ok := strings.CutPrefix(name, "uni"); ok && len(h) >= 8 && len(h)%4 == 0 && len(h) <= 16 {
		var b strings.Builder
		for i := 0; i < len(h); i += 4 {
			v, err := strconv.ParseUint(h[i:i+4], 16, 16)
			if err != nil {
				return ""
			}
			b.WriteRune(rune(v))
		}
		return b.String()
	}
	parts := strings.Split(name, "_")
	if len(parts) < 2 || len(parts) > 4 {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		r := glyphRune(p)
		if r == 0 {
			return ""
		}
		b.WriteRune(r)
	}
	return b.String()
}

// negated are the negated forms of relations, for TeX's slash over a
// relation.
var negated = map[rune]rune{
	'∈': '∉', '∋': '∌', '=': '≠', '≤': '≰', '≥': '≱', '<': '≮', '>': '≯', '⊂': '⊄', '⊃': '⊅', '⊆': '⊈', '⊇': '⊉',
	'∃': '∄', '≡': '≢', '∼': '≁', '≈': '≉', '≃': '≄', '≅': '≇', '|': '∤', '∣': '∤', '∥': '∦', '≺': '⊀', '≻': '⊁',
	'→': '↛', '←': '↚', '↔': '↮', '⇒': '⇏', '⇐': '⇍', '⇔': '⇎', '⊢': '⊬', '⊨': '⊭',
}

// slashNegated are the relations LaTeX negates by setting a plain slash
// over them ("\\notin" is "/" over "∈"); "/" right before one of them
// is its negation. ASCII signs are left out: "/=" and "/>" are code.
const slashNegated = "∈∋⊂⊃⊆⊇≤≥≡∼≈≃≅∃∣∥≺≻⊢⊨"

// negate joins each negation slash with the character after it: the
// negated relation where there is one, else the character followed by
// the combining slash (its place in Unicode). A plain slash right before
// a relation of slashNegated negates it too.
func negate(s string) string {
	if !strings.ContainsRune(s, negation) && !strings.Contains(s, "/") {
		return s
	}
	rs := []rune(s)
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		if rs[i] == '/' && i+1 < len(rs) && strings.ContainsRune(slashNegated, rs[i+1]) {
			b.WriteRune(negated[rs[i+1]])
			i++
			continue
		}
		if rs[i] != negation {
			b.WriteRune(rs[i])
			continue
		}
		j := i + 1
		for j < len(rs) && rs[j] == ' ' {
			j++
		}
		if j == len(rs) || rs[j] == negation {
			b.WriteRune('/')
			continue
		}
		if n, ok := negated[rs[j]]; ok {
			b.WriteRune(n)
		} else {
			b.WriteRune(rs[j])
			b.WriteRune(negation)
		}
		i = j
	}
	return b.String()
}

// alphabet is how a math font's letter glyphs read: plain, or the
// double-struck letters of a blackboard font (AMS msbm: "R" is ℝ), the
// Fraktur letters of a Fraktur font (AMS eufm) or the script capitals of
// TeX's symbol fonts (cmsy: "G" is 𝒢, as \mathcal sets it).
type alphabet int

const (
	alphaPlain alphabet = iota
	alphaDoubleStruck
	alphaFraktur
	alphaScript
)

// reBlackboard and reFraktur: the blackboard and Fraktur fonts of TeX
// (a subset prefix aside).
var (
	reBlackboard = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:msbm|bbm|bbold|dsrom)`)
	reFraktur    = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:eufm|eufb|yfrak|ufrak)`)
	// reScript: TeX's symbol fonts, whose only letters are the capitals
	// \mathcal draws, and the script font rsfs (\mathscr).
	reScript = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:(?:cm|lm)b?sy|LMMathSymbols|txsy|pxsy|rsfs)`)
)

// fontAlphabet is the alphabet of a font by its name.
func fontAlphabet(name string) alphabet {
	switch {
	case reBlackboard.MatchString(name):
		return alphaDoubleStruck
	case reFraktur.MatchString(name):
		return alphaFraktur
	case reScript.MatchString(name):
		return alphaScript
	}
	return alphaPlain
}

// letter is the character of the ASCII letter r in alphabet a.
func (a alphabet) letter(r rune) rune {
	upper, lower := r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z'
	if !upper && !lower {
		return r
	}
	switch a {
	case alphaDoubleStruck:
		if r, ok := map[rune]rune{'C': 'ℂ', 'H': 'ℍ', 'N': 'ℕ', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'Z': 'ℤ'}[r]; ok {
			return r
		}
		if upper {
			return 0x1d538 + r - 'A'
		}
		return 0x1d552 + r - 'a'
	case alphaFraktur:
		if r, ok := map[rune]rune{'C': 'ℭ', 'H': 'ℌ', 'I': 'ℑ', 'R': 'ℜ', 'Z': 'ℨ'}[r]; ok {
			return r
		}
		if upper {
			return 0x1d504 + r - 'A'
		}
		return 0x1d51e + r - 'a'
	case alphaScript:
		if !upper {
			return r // the fonts have no small letters; their codes are symbols
		}
		if r, ok := map[rune]rune{'B': 'ℬ', 'E': 'ℰ', 'F': 'ℱ', 'H': 'ℋ', 'I': 'ℐ', 'L': 'ℒ', 'M': 'ℳ', 'R': 'ℛ'}[r]; ok {
			return r
		}
		return 0x1d49c + r - 'A'
	case alphaPlain:
	}
	return r
}
