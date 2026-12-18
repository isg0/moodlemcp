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

// texGlyphs are the glyph names of TeX's math fonts (Computer Modern,
// Latin Modern, the AMS fonts) that Adobe's glyph list lacks or names
// differently.
var texGlyphs = map[string]rune{
	"negationslash": negation, "Rfractur": 'ℜ', "Ifractur": 'ℑ', "aleph": 'ℵ', "beth": 'ℶ', "gimel": 'ℷ',
	"daleth": 'ℸ', "weierstrass": '℘', "lscript": 'ℓ', "planckover2pi": 'ℏ', "planckover2pi1": 'ℏ', "Finv": 'Ⅎ',
	"Gmir": '⅁', "Omegainv": '℧', "epsilon1": 'ϵ', "epsiloninv": '϶', "pi1": 'ϖ', "rho1": 'ϱ', "Digamma": 'Ϝ',
	"asteriskmath": '∗', "diamondmath": '⋄', "openbullet": '◦', "star": '⋆', "minusplus": '∓', "circleminus": '⊖',
	"circledivide": '⊘', "circledot": '⊙', "circlecopyrt": '○', "circlering": '⊚', "circleasterisk": '⊛',
	"circleequal": '⊜', "equivasymptotic": '≍', "similarequal": '≃', "precedes": '≺', "follows": '≻',
	"precedesequal": '⪯', "followsequal": '⪰', "lessmuch": '≪', "greatermuch": '≫', "muchless": '⋘',
	"muchgreater": '⋙', "owner": '∋', "mapsto": '↦', "arrownortheast": '↗', "arrownorthwest": '↖',
	"arrowsoutheast": '↘', "arrowsouthwest": '↙', "arrowbothv": '↕', "arrowdblbothv": '⇕', "arrowhookleft": '↩',
	"arrowhookright": '↪', "arrowlefttophalf": '↼', "arrowleftbothalf": '↽', "arrowrighttophalf": '⇀',
	"arrowrightbothalf": '⇁', "arrowtailleft": '↢', "arrowtailright": '↣', "dblarrowheadleft": '↞',
	"dblarrowheadright": '↠', "dblarrowleft": '⇇', "dblarrowright": '⇉', "dblarrowup": '⇈', "dblarrowdwn": '⇊',
	"harpoonleftright": '⇌', "harpoonrightleft": '⇋', "shiftleft": '↰', "shiftright": '↱', "multimap": '⊸',
	"notarrowleft": '↚', "notarrowright": '↛', "notarrowboth": '↮', "notdblarrowleft": '⇍', "notdblarrowright": '⇏',
	"notdblarrowboth": '⇎', "latticetop": '⊤', "turnstileleft": '⊢', "turnstileright": '⊣', "forces": '⊩',
	"satisfies": '⊨', "floorleft": '⌊', "floorright": '⌋', "ceilingleft": '⌈', "ceilingright": '⌉',
	"angbracketleft": '⟨', "angbracketright": '⟩', "bardbl": '‖', "wreathproduct": '≀', "coproduct": '∐',
	"unionmulti": '⊎', "unionsq": '⊔', "intersectionsq": '⊓', "subsetsqequal": '⊑', "supersetsqequal": '⊒',
	"contintegral": '∮', "triangle": '△', "triangleinv": '▽', "triangleleft": '◁', "triangleright": '▷',
	"square": '□', "squaresolid": '■', "squareplus": '⊞', "squareminus": '⊟', "squaremultiply": '⊠',
	"squaredot": '⊡', "check": '✓', "because": '∵', "therefore": '∴', "complement": '∁', "circleR": '®',
	"circleS": 'Ⓢ', "dotplus": '∔', "intercal": '⊺', "smile": '⌣', "frown": '⌢', "defines": '≜', "between": '≬',
	"fork": '⋔', "approxorequal": '≊', "lessorsimilar": '≲', "greaterorsimilar": '≳',
	"lessorequalslant": '⩽', "greaterorequalslant": '⩾', "lessorgreater": '≶', "greaterorless": '≷',
	"subsetdbl": '⋐', "supersetdbl": '⋑', "uniondbl": '⋓', "intersectiondbl": '⋒', "subsetnoteql": '⊊',
	"supersetnoteql": '⊋', "notsubseteql": '⊈', "notsuperseteql": '⊉', "notless": '≮', "notgreater": '≯',
	"notlessequal": '≰', "notgreaterequal": '≱', "notsimilar": '≁', "notapproxequal": '≉', "notexistential": '∄',
	"notprecedes": '⊀', "notfollows": '⊁', "notparallel": '∦', "parallel": '∥', "measuredangle": '∡',
	"sphericalangle": '∢', "flat": '♭', "natural": '♮', "sharp": '♯', "club": '♣', "diamond": '♦', "heart": '♥',
	"spade": '♠', "maltesecross": '✠', "Yen": '¥', "dotlessj": 'ȷ', "nbspace": ' ', "sfthyphen": '-',
	"integerdivide": '∖',
}

// reSizedGlyph: the size variants of TeX's extensible symbols
// ("parenleftBig", "summationdisplay", "integraltext", "sixoldstyle").
var reSizedGlyph = regexp.MustCompile(`^(.+?)(?:big|Big|bigg|Bigg|display|text|oldstyle)$`)

// rePiece: the pieces extensible delimiters are built of ("parenlefttp",
// "braceex", "arrowvertex", "vextendsingle"); alone they show nothing.
var rePiece = regexp.MustCompile(`^(?:(?:paren|bracket|brace|arrow|arrowdbl|radical)(?:left|right)?(?:tp|bt|ex|mid|vertex|vertexdbl)|vextend\w*|bracehtip\w*)$`)

// isPiece tells whether a glyph name is a piece of a built-up symbol.
func isPiece(name string) bool { return glyphRune(name) == 0 && rePiece.MatchString(name) }

// texGlyphRune is the character of a TeX glyph name, its size variants
// included; 0 when unknown.
func texGlyphRune(name string) rune {
	if r, ok := texGlyphs[name]; ok {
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

// presentationLigatures are the letters of the Latin ligature
// characters (U+FB00-U+FB06).
var presentationLigatures = map[rune]string{
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl", 'ﬅ': "st", 'ﬆ': "st",
}

// ligatureName is the text of a glyph name made of several glyph names
// ("t_i", "f_f_i.alt"), of several characters ("uni00660074"), or of a
// ligature character ("fi", "uniFB01"); else "".
func ligatureName(name string) string {
	name, _, _ = strings.Cut(name, ".")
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
// double-struck letters of a blackboard font (AMS msbm: "R" is ℝ) or the
// Fraktur letters of a Fraktur font (AMS eufm).
type alphabet int

const (
	alphaPlain alphabet = iota
	alphaDoubleStruck
	alphaFraktur
)

// reBlackboard and reFraktur: the blackboard and Fraktur fonts of TeX
// (a subset prefix aside).
var (
	reBlackboard = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:msbm|bbm|bbold|dsrom)`)
	reFraktur    = regexp.MustCompile(`(?i)^(?:[A-Z]{6}\+)?(?:eufm|eufb|yfrak|ufrak)`)
)

// fontAlphabet is the alphabet of a font by its name.
func fontAlphabet(name string) alphabet {
	switch {
	case reBlackboard.MatchString(name):
		return alphaDoubleStruck
	case reFraktur.MatchString(name):
		return alphaFraktur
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
	case alphaPlain:
	}
	return r
}
