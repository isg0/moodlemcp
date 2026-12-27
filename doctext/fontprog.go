// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strconv"
	"strings"
)

// progNames are the glyph names an embedded font program gives the
// codes of a simple font: names[c] is the name of the glyph code c
// shows ("" when unknown). builtin: the names are the font's own
// encoding (a Type 1 or CFF encoding vector, or the cmap of a symbolic
// TrueType font), which a PDF font without its own /Encoding uses.
type progNames struct {
	names   [256]string
	builtin bool
}

// symbolicFlag is the Symbolic bit of a font descriptor's /Flags.
const symbolicFlag = 4

// programNames reads the glyph names of the font program embedded in
// the descriptor of the simple font d; enc is the encoding the PDF names
// (a TrueType font picks its glyphs by the characters of it). nil when
// the font embeds none or it tells nothing.
func (f *pdfFile) programNames(d pdict, enc *[256]rune) *progNames {
	fd := f.dict(d["FontDescriptor"])
	if fd == nil {
		return nil
	}
	flags, _ := asInt(f.resolve(fd["Flags"]))
	symbolic := flags&symbolicFlag != 0
	if s, ok := f.resolve(fd["FontFile"]).(*pstream); ok {
		data, err := f.decode(s)
		if err != nil {
			return nil
		}
		n, _ := asInt(f.resolve(s.dict["Length1"]))
		return type1Names(data, int(n))
	}
	if s, ok := f.resolve(fd["FontFile3"]).(*pstream); ok {
		data, err := f.decode(s)
		if err != nil {
			return nil
		}
		if f.name(s.dict["Subtype"]) == "OpenType" {
			return sfntNames(data, enc, symbolic && d["Encoding"] == nil)
		}
		return cffNames(data)
	}
	if s, ok := f.resolve(fd["FontFile2"]).(*pstream); ok {
		data, err := f.decode(s)
		if err != nil {
			return nil
		}
		return sfntNames(data, enc, symbolic && d["Encoding"] == nil)
	}
	return nil
}

// reT1Enc is one entry of a Type 1 font's encoding vector
// ("dup 20 /lessequal put").
var reT1Enc = regexp.MustCompile(`dup\s+(\d{1,3})\s*/([^\s()<>\[\]{}/%]{1,63})\s+put`)

// type1Names reads the encoding vector of a Type 1 font program from its
// clear-text part (the first n bytes, else up to "eexec"); nil for a
// font in StandardEncoding.
func type1Names(data []byte, n int) *progNames {
	if n <= 0 || n > len(data) {
		n = len(data)
	}
	text := data[:n]
	if i := bytes.Index(text, []byte("eexec")); i >= 0 {
		text = text[:i]
	}
	i := bytes.Index(text, []byte("/Encoding"))
	if i < 0 {
		return nil
	}
	text = text[i:]
	if bytes.HasPrefix(bytes.TrimLeft(text[len("/Encoding"):], " \t\r\n"), []byte("StandardEncoding")) {
		return nil
	}
	if j := bytes.Index(text, []byte("readonly def")); j >= 0 {
		text = text[:j]
	}
	pn := &progNames{builtin: true}
	found := false
	for _, m := range reT1Enc.FindAllSubmatch(text, 256*2) {
		c, err := strconv.Atoi(string(m[1]))
		if err != nil || c > 255 || string(m[2]) == ".notdef" {
			continue
		}
		pn.names[c], found = string(m[2]), true
	}
	if !found {
		return nil
	}
	return pn
}

// cff is a parsed CFF font (the parts glyph names need).
type cff struct {
	data    []byte
	strings [][]byte
	// charset, encoding and charStrings are the Top DICT's offsets;
	// cid: the font is a CID font (no glyph names).
	charset, encoding, charStrings int
	cid                            bool
}

// cffIndex reads the INDEX at off: its items and the offset after it.
func cffIndex(data []byte, off int) (items [][]byte, end int, ok bool) {
	if off < 0 || off+2 > len(data) {
		return nil, 0, false
	}
	count := int(binary.BigEndian.Uint16(data[off:]))
	if count == 0 {
		return nil, off + 2, true
	}
	if off+3 > len(data) {
		return nil, 0, false
	}
	size := int(data[off+2])
	if size < 1 || size > 4 {
		return nil, 0, false
	}
	start := off + 3
	base := start + (count+1)*size - 1
	if start+(count+1)*size > len(data) {
		return nil, 0, false
	}
	offs := make([]int, count+1)
	for i := range offs {
		v := 0
		for _, b := range data[start+i*size : start+(i+1)*size] {
			v = v<<8 | int(b)
		}
		offs[i] = base + v
		if offs[i] > len(data) || i > 0 && offs[i] < offs[i-1] {
			return nil, 0, false
		}
	}
	items = make([][]byte, count)
	for i := range count {
		items[i] = data[offs[i]:offs[i+1]]
	}
	return items, offs[count], true
}

// parseCFF reads the header, the first Top DICT and the strings of a
// CFF font.
func parseCFF(data []byte) (*cff, bool) {
	if len(data) < 4 || data[0] != 1 {
		return nil, false
	}
	_, end, ok := cffIndex(data, int(data[2])) // names
	if !ok {
		return nil, false
	}
	tops, end, ok := cffIndex(data, end)
	if !ok || len(tops) == 0 {
		return nil, false
	}
	strs, _, ok := cffIndex(data, end)
	if !ok {
		return nil, false
	}
	c := &cff{data: data, strings: strs, charStrings: -1}
	var ops []float64
	top := tops[0]
	for i := 0; i < len(top); {
		b := top[i]
		switch {
		case b == 12:
			if i+1 < len(top) && top[i+1] == 30 { // ROS
				c.cid = true
			}
			ops = ops[:0]
			i += 2
		case b <= 21:
			if len(ops) > 0 {
				v := int(ops[len(ops)-1])
				switch b {
				case 15:
					c.charset = v
				case 16:
					c.encoding = v
				case 17:
					c.charStrings = v
				}
			}
			ops = ops[:0]
			i++
		default:
			v, n := cffOperand(top[i:])
			if n == 0 {
				return nil, false
			}
			if len(ops) < 48 {
				ops = append(ops, v)
			}
			i += n
		}
	}
	return c, c.charStrings > 0
}

// cffOperand reads one DICT operand: its value and length (0: broken).
func cffOperand(b []byte) (float64, int) {
	switch b0 := b[0]; {
	case b0 >= 32 && b0 <= 246:
		return float64(int(b0) - 139), 1
	case b0 >= 247 && b0 <= 250 && len(b) >= 2:
		return float64((int(b0)-247)*256 + int(b[1]) + 108), 2
	case b0 >= 251 && b0 <= 254 && len(b) >= 2:
		return float64(-(int(b0)-251)*256 - int(b[1]) - 108), 2
	case b0 == 28 && len(b) >= 3:
		return float64(int16(binary.BigEndian.Uint16(b[1:]))), 3 //nolint:gosec // G115: a signed 16-bit operand.
	case b0 == 29 && len(b) >= 5:
		return float64(int32(binary.BigEndian.Uint32(b[1:]))), 5 //nolint:gosec // G115: a signed 32-bit operand.
	case b0 == 30:
		// A real: nibbles up to 0xf; only its length matters here.
		for i := 1; i < len(b); i++ {
			if b[i]&0x0f == 0x0f || b[i]>>4 == 0x0f {
				return 0, i + 1
			}
		}
	}
	return 0, 0
}

// sid is the name of a CFF string id.
func (c *cff) sid(id int) string {
	if id < len(cffStandardStrings) {
		return cffStandardStrings[id]
	}
	if id -= len(cffStandardStrings); id < len(c.strings) {
		return string(c.strings[id])
	}
	return ""
}

// maxGlyphs bounds the glyphs of one font program read for names.
const maxGlyphs = 65_535

// glyphNames are the names of a CFF font's glyphs by glyph id; nil for
// a CID font or a predefined charset other than ISOAdobe.
func (c *cff) glyphNames() []string {
	if c.cid {
		return nil
	}
	cs, _, ok := cffIndex(c.data, c.charStrings)
	if !ok || len(cs) == 0 || len(cs) > maxGlyphs {
		return nil
	}
	n := len(cs)
	names := make([]string, n)
	names[0] = ".notdef"
	switch c.charset {
	case 0: // ISOAdobe: the standard strings in order
		for g := 1; g < n && g < 229; g++ {
			names[g] = cffStandardStrings[g]
		}
		return names
	case 1, 2: // the expert charsets
		return nil
	}
	d, off := c.data, c.charset
	if off < 0 || off >= len(d) {
		return nil
	}
	format, off := d[off], off+1
	g := 1
	for g < n {
		switch format {
		case 0:
			if off+2 > len(d) {
				return names
			}
			names[g] = c.sid(int(binary.BigEndian.Uint16(d[off:])))
			g, off = g+1, off+2
		case 1, 2:
			w := int(format) // the bytes of nLeft
			if off+2+w > len(d) {
				return names
			}
			first := int(binary.BigEndian.Uint16(d[off:]))
			left := int(d[off+2])
			if format == 2 {
				left = int(binary.BigEndian.Uint16(d[off+2:]))
			}
			for k := 0; k <= left && g < n; k++ {
				names[g] = c.sid(first + k)
				g++
			}
			off += 2 + w
		default:
			return nil
		}
	}
	return names
}

// cffNames reads the encoding of a bare CFF font (FontFile3 /Type1C):
// codes to glyph ids to the charset's names. nil for the standard and
// expert encodings and for CID fonts.
func cffNames(data []byte) *progNames {
	c, ok := parseCFF(data)
	if !ok || c.encoding <= 1 {
		return nil
	}
	names := c.glyphNames()
	if names == nil {
		return nil
	}
	d, off := c.data, c.encoding
	if off >= len(d) {
		return nil
	}
	pn := &progNames{builtin: true}
	format, off := d[off], off+1
	set := func(code, g int) {
		if code < 256 && g < len(names) && names[g] != ".notdef" {
			pn.names[code] = names[g]
		}
	}
	switch format & 0x7f {
	case 0:
		if off >= len(d) {
			return nil
		}
		k, off2 := int(d[off]), off+1
		for i := 0; i < k && off2+i < len(d); i++ {
			set(int(d[off2+i]), i+1)
		}
		off = off2 + k
	case 1:
		if off >= len(d) {
			return nil
		}
		k, off2, g := int(d[off]), off+1, 1
		for i := 0; i < k && off2+2*i+1 < len(d); i++ {
			first, left := int(d[off2+2*i]), int(d[off2+2*i+1])
			for j := 0; j <= left; j++ {
				set(first+j, g)
				g++
			}
		}
		off = off2 + 2*k
	default:
		return nil
	}
	if format&0x80 != 0 && off < len(d) {
		k := int(d[off])
		for i := 0; i < k && off+1+3*i+2 < len(d); i++ {
			e := d[off+1+3*i:]
			if name := c.sid(int(binary.BigEndian.Uint16(e[1:]))); name != "" && name != ".notdef" {
				pn.names[e[0]] = name
			}
		}
	}
	return pn
}

// sfnt is the table directory of a TrueType or OpenType font.
type sfnt map[string][]byte

// parseSfnt reads the tables of a TrueType or OpenType font.
func parseSfnt(data []byte) (sfnt, bool) {
	if len(data) < 12 {
		return nil, false
	}
	n := int(binary.BigEndian.Uint16(data[4:]))
	if 12+16*n > len(data) {
		return nil, false
	}
	t := sfnt{}
	for i := range n {
		r := data[12+16*i:]
		off, size := binary.BigEndian.Uint32(r[8:]), binary.BigEndian.Uint32(r[12:])
		if uint64(off)+uint64(size) > uint64(len(data)) {
			continue
		}
		t[string(r[:4])] = data[off : off+size]
	}
	return t, true
}

// postNames are the glyph names of a post table (format 2.0) by glyph
// id; nil for the formats without names.
func postNames(p []byte) []string {
	if len(p) < 34 || binary.BigEndian.Uint32(p) != 0x00020000 {
		return nil
	}
	// A table of no glyphs names none: the CFF table may (sfntNames).
	n := int(binary.BigEndian.Uint16(p[32:]))
	if n == 0 || 34+2*n > len(p) {
		return nil
	}
	var custom []string
	for off := 34 + 2*n; off < len(p) && len(custom) < maxGlyphs; {
		l := int(p[off])
		if off+1+l > len(p) {
			break
		}
		custom = append(custom, string(p[off+1:off+1+l]))
		off += 1 + l
	}
	names := make([]string, n)
	for g := range n {
		switch i := int(binary.BigEndian.Uint16(p[34+2*g:])); {
		case i < len(macGlyphNames):
			names[g] = macGlyphNames[i]
		case i-len(macGlyphNames) < len(custom):
			names[g] = custom[i-len(macGlyphNames)]
		}
	}
	return names
}

// cmapLookup maps a character code to a glyph id through one cmap
// subtable (formats 0, 4 and 6); 0 when it has none.
func cmapLookup(t []byte, c uint32) uint16 {
	if len(t) < 6 {
		return 0
	}
	switch binary.BigEndian.Uint16(t) {
	case 0:
		if c < 256 && 6+int(c) < len(t) {
			return uint16(t[6+c])
		}
	case 4:
		return cmap4(t, c)
	case 6:
		if len(t) < 10 {
			return 0
		}
		first, count := uint32(binary.BigEndian.Uint16(t[6:])), uint32(binary.BigEndian.Uint16(t[8:]))
		if c >= first && c-first < count && 10+2*int(c-first)+2 <= len(t) {
			return binary.BigEndian.Uint16(t[10+2*(c-first):])
		}
	}
	return 0
}

// cmap4 is a lookup in a format 4 (segment mapping) subtable.
func cmap4(t []byte, c uint32) uint16 {
	if c > 0xffff || len(t) < 14 {
		return 0
	}
	segs := int(binary.BigEndian.Uint16(t[6:])) / 2
	ends, starts := 14, 16+2*segs
	deltas, ranges := starts+2*segs, starts+4*segs
	if ranges+2*segs > len(t) {
		return 0
	}
	for i := range segs {
		end := uint32(binary.BigEndian.Uint16(t[ends+2*i:]))
		if c > end {
			continue
		}
		start := uint32(binary.BigEndian.Uint16(t[starts+2*i:]))
		if c < start {
			return 0
		}
		delta := binary.BigEndian.Uint16(t[deltas+2*i:])
		ro := int(binary.BigEndian.Uint16(t[ranges+2*i:]))
		if ro == 0 {
			return uint16(c) + delta // c is at most 0xffff; the sum wraps as the format says
		}
		at := ranges + 2*i + ro + 2*int(c-start)
		if at+2 > len(t) {
			return 0
		}
		if g := binary.BigEndian.Uint16(t[at:]); g != 0 {
			return g + delta
		}
		return 0
	}
	return 0
}

// cmapTables are a cmap table's subtables by platform and encoding
// ("3,1": Windows Unicode, "3,0": Windows symbol, "1,0": Mac Roman).
func cmapTables(t []byte) map[string][]byte {
	out := map[string][]byte{}
	if len(t) < 4 {
		return out
	}
	n := int(binary.BigEndian.Uint16(t[2:]))
	for i := 0; i < n && 4+8*i+8 <= len(t); i++ {
		r := t[4+8*i:]
		off := binary.BigEndian.Uint32(r[4:])
		if uint64(off) >= uint64(len(t)) {
			continue
		}
		key := strconv.Itoa(int(binary.BigEndian.Uint16(r))) + "," + strconv.Itoa(int(binary.BigEndian.Uint16(r[2:])))
		if _, have := out[key]; !have {
			out[key] = t[off:]
		}
	}
	return out
}

// sfntNames gives each code of a TrueType or OpenType font the name of
// the glyph it shows: the cmap maps the code (by the character enc
// gives it in the Unicode subtable, else by the code itself in the
// symbol or Mac subtable) to a glyph, the post table (or the CFF
// charset) names it. builtin is passed through: the names are the
// encoding of a symbolic font without its own.
func sfntNames(data []byte, enc *[256]rune, builtin bool) *progNames {
	t, ok := parseSfnt(data)
	if !ok {
		return nil
	}
	names := postNames(t["post"])
	if names == nil {
		if c, ok := parseCFF(t["CFF "]); ok {
			names = c.glyphNames()
		}
	}
	if names == nil {
		return nil
	}
	subs := cmapTables(t["cmap"])
	pn := &progNames{builtin: builtin}
	found := false
	for c := range uint32(256) {
		var g uint16
		if s, ok := subs["3,1"]; ok && enc != nil && enc[c] != 0 && !builtin {
			g = cmapLookup(s, uint32(enc[c])) //nolint:gosec // G115: an encoding holds characters, never negative.
		}
		if s, ok := subs["3,0"]; ok && g == 0 {
			if g = cmapLookup(s, c); g == 0 {
				g = cmapLookup(s, 0xf000+c)
			}
		}
		if s, ok := subs["1,0"]; ok && g == 0 {
			g = cmapLookup(s, c)
		}
		if g != 0 && int(g) < len(names) && names[g] != "" && names[g] != ".notdef" {
			pn.names[c], found = names[g], true
		}
	}
	if !found {
		return nil
	}
	return pn
}

// cffStandardStrings are the 391 standard strings of the CFF format.
var cffStandardStrings = strings.Fields(`.notdef space exclam quotedbl numbersign dollar percent ampersand quoteright
	parenleft parenright asterisk plus comma hyphen period slash zero one two three four five six seven eight nine colon
	semicolon less equal greater question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z bracketleft backslash
	bracketright asciicircum underscore quoteleft a b c d e f g h i j k l m n o p q r s t u v w x y z braceleft bar
	braceright asciitilde exclamdown cent sterling fraction yen florin section currency quotesingle quotedblleft
	guillemotleft guilsinglleft guilsinglright fi fl endash dagger daggerdbl periodcentered paragraph bullet
	quotesinglbase quotedblbase quotedblright guillemotright ellipsis perthousand questiondown grave acute circumflex
	tilde macron breve dotaccent dieresis ring cedilla hungarumlaut ogonek caron emdash AE ordfeminine Lslash Oslash OE
	ordmasculine ae dotlessi lslash oslash oe germandbls onesuperior logicalnot mu trademark Eth onehalf plusminus Thorn
	onequarter divide brokenbar degree thorn threequarters twosuperior registered minus eth multiply threesuperior
	copyright Aacute Acircumflex Adieresis Agrave Aring Atilde Ccedilla Eacute Ecircumflex Edieresis Egrave Iacute
	Icircumflex Idieresis Igrave Ntilde Oacute Ocircumflex Odieresis Ograve Otilde Scaron Uacute Ucircumflex Udieresis
	Ugrave Yacute Ydieresis Zcaron aacute acircumflex adieresis agrave aring atilde ccedilla eacute ecircumflex edieresis
	egrave iacute icircumflex idieresis igrave ntilde oacute ocircumflex odieresis ograve otilde scaron uacute
	ucircumflex udieresis ugrave yacute ydieresis zcaron exclamsmall Hungarumlautsmall dollaroldstyle dollarsuperior
	ampersandsmall Acutesmall parenleftsuperior parenrightsuperior twodotenleader onedotenleader zerooldstyle oneoldstyle
	twooldstyle threeoldstyle fouroldstyle fiveoldstyle sixoldstyle sevenoldstyle eightoldstyle nineoldstyle
	commasuperior threequartersemdash periodsuperior questionsmall asuperior bsuperior centsuperior dsuperior esuperior
	isuperior lsuperior msuperior nsuperior osuperior rsuperior ssuperior tsuperior ff ffi ffl parenleftinferior
	parenrightinferior Circumflexsmall hyphensuperior Gravesmall Asmall Bsmall Csmall Dsmall Esmall Fsmall Gsmall Hsmall
	Ismall Jsmall Ksmall Lsmall Msmall Nsmall Osmall Psmall Qsmall Rsmall Ssmall Tsmall Usmall Vsmall Wsmall Xsmall
	Ysmall Zsmall colonmonetary onefitted rupiah Tildesmall exclamdownsmall centoldstyle Lslashsmall Scaronsmall
	Zcaronsmall Dieresissmall Brevesmall Caronsmall Dotaccentsmall Macronsmall figuredash hypheninferior Ogoneksmall
	Ringsmall Cedillasmall questiondownsmall oneeighth threeeighths fiveeighths seveneighths onethird twothirds
	zerosuperior foursuperior fivesuperior sixsuperior sevensuperior eightsuperior ninesuperior zeroinferior oneinferior
	twoinferior threeinferior fourinferior fiveinferior sixinferior seveninferior eightinferior nineinferior
	centinferior dollarinferior periodinferior commainferior Agravesmall Aacutesmall Acircumflexsmall Atildesmall
	Adieresissmall Aringsmall AEsmall Ccedillasmall Egravesmall Eacutesmall Ecircumflexsmall Edieresissmall Igravesmall
	Iacutesmall Icircumflexsmall Idieresissmall Ethsmall Ntildesmall Ogravesmall Oacutesmall Ocircumflexsmall
	Otildesmall Odieresissmall OEsmall Oslashsmall Ugravesmall Uacutesmall Ucircumflexsmall Udieresissmall Yacutesmall
	Thornsmall Ydieresissmall 001.000 001.001 001.002 001.003 Black Bold Book Light Medium Regular Roman Semibold`)

// macGlyphNames are the 258 standard glyph names of TrueType's post
// table (the Macintosh glyph order).
var macGlyphNames = strings.Fields(`.notdef .null nonmarkingreturn space exclam quotedbl numbersign dollar percent
	ampersand quotesingle parenleft parenright asterisk plus comma hyphen period slash zero one two three four five six
	seven eight nine colon semicolon less equal greater question at A B C D E F G H I J K L M N O P Q R S T U V W X Y Z
	bracketleft backslash bracketright asciicircum underscore grave a b c d e f g h i j k l m n o p q r s t u v w x y z
	braceleft bar braceright asciitilde Adieresis Aring Ccedilla Eacute Ntilde Odieresis Udieresis aacute agrave
	acircumflex adieresis atilde aring ccedilla eacute egrave ecircumflex edieresis iacute igrave icircumflex idieresis
	ntilde oacute ograve ocircumflex odieresis otilde uacute ugrave ucircumflex udieresis dagger degree cent sterling
	section bullet paragraph germandbls registered copyright trademark acute dieresis notequal AE Oslash infinity
	plusminus lessequal greaterequal yen mu partialdiff summation product pi integral ordfeminine ordmasculine Omega ae
	oslash questiondown exclamdown logicalnot radical florin approxequal Delta guillemotleft guillemotright ellipsis
	nonbreakingspace Agrave Atilde Otilde OE oe endash emdash quotedblleft quotedblright quoteleft quoteright divide
	lozenge ydieresis Ydieresis fraction currency guilsinglleft guilsinglright fi fl daggerdbl periodcentered
	quotesinglbase quotedblbase perthousand Acircumflex Ecircumflex Aacute Edieresis Egrave Iacute Icircumflex
	Idieresis Igrave Oacute Ocircumflex apple Ograve Uacute Ucircumflex Ugrave dotlessi circumflex tilde macron breve
	dotaccent ring cedilla hungarumlaut ogonek caron Lslash lslash Scaron scaron Zcaron zcaron brokenbar Eth eth Yacute
	yacute Thorn thorn minus multiply onesuperior twosuperior threesuperior onehalf onequarter threequarters franc
	Gbreve gbreve Idotaccent Scedilla scedilla Cacute cacute Ccaron ccaron dcroat`)
