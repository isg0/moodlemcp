// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"encoding/xml"
	"strings"
	"unicode/utf8"
)

// mathNS is the namespace of Office math (OMML) in docx and pptx.
const mathNS = "http://schemas.openxmlformats.org/officeDocument/2006/math"

// maxMathNodes bounds the elements of one formula.
const maxMathNodes = 20_000

// mnode is an element of a formula.
type mnode struct {
	name string
	val  string
	text strings.Builder
	kids []*mnode
}

// officeXML handles what the docx and pptx readers share: a formula
// (m:oMath) is collected and given back as linear LaTeX-like text
// (\frac{1}{16}, x_i, K^{N×N}, ∑_{i=1}^{16}), and the fallback copy of
// alternate content (mc:Fallback, which repeats the text of the choice
// before it) is skipped.
type officeXML struct {
	stack    []*mnode
	nodes    int
	fallback int
}

// token takes a token the reader should not see itself: it returns
// true then, with the text of a formula that ends at it.
func (o *officeXML) token(t xml.Token) (text string, taken bool) {
	if o.fallback > 0 {
		switch e := t.(type) {
		case xml.StartElement:
			if e.Name.Local == "Fallback" {
				o.fallback++
			}
		case xml.EndElement:
			if e.Name.Local == "Fallback" {
				o.fallback--
			}
		}
		return "", true
	}
	if len(o.stack) == 0 {
		e, ok := t.(xml.StartElement)
		switch {
		case !ok:
			return "", false
		case e.Name.Local == "Fallback":
			o.fallback = 1
			return "", true
		case e.Name.Local == "oMath" && isMathName(e.Name):
			o.nodes = 0
			o.stack = append(o.stack, &mnode{name: "oMath"})
			return "", true
		}
		return "", false
	}
	top := o.stack[len(o.stack)-1]
	switch e := t.(type) {
	case xml.StartElement:
		n := &mnode{name: e.Name.Local, val: attr(e, "val")}
		if o.nodes++; o.nodes <= maxMathNodes {
			top.kids = append(top.kids, n)
		}
		o.stack = append(o.stack, n)
	case xml.EndElement:
		o.stack = o.stack[:len(o.stack)-1]
		if len(o.stack) == 0 {
			return renderMath(top), true
		}
	case xml.CharData:
		if top.name == "t" && top.text.Len() < 4096 {
			top.text.Write(e)
		}
	}
	return "", true
}

func isMathName(n xml.Name) bool { return n.Space == mathNS || n.Space == "m" }

// kid is the first child of a name.
func (n *mnode) kid(name string) *mnode {
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

// prop is the val of a property (naryPr/chr) of n, or def.
func (n *mnode) prop(pr, name, def string) string {
	if p := n.kid(pr); p != nil {
		if k := p.kid(name); k != nil {
			return k.val
		}
	}
	return def
}

// renderMath writes a formula as linear text.
func renderMath(n *mnode) string {
	var b strings.Builder
	renderInto(&b, n, 0)
	return b.String()
}

func renderInto(b *strings.Builder, n *mnode, depth int) {
	if n == nil || depth > 64 {
		return
	}
	part := func(name string) string {
		var p strings.Builder
		renderInto(&p, n.kid(name), depth+1)
		return p.String()
	}
	switch n.name {
	case "t":
		b.WriteString(n.text.String())
	case "f":
		b.WriteString(`\frac{` + part("num") + "}{" + part("den") + "}")
	case "sSub":
		b.WriteString(part("e") + script("_", part("sub")))
	case "sSup":
		b.WriteString(part("e") + script("^", part("sup")))
	case "sSubSup":
		b.WriteString(part("e") + script("_", part("sub")) + script("^", part("sup")))
	case "sPre":
		b.WriteString(script("_", part("sub")) + script("^", part("sup")) + part("e"))
	case "nary":
		b.WriteString(n.prop("naryPr", "chr", "∫") + script("_", part("sub")) + script("^", part("sup")) + part("e"))
	case "rad":
		if deg := part("deg"); deg != "" && n.prop("radPr", "degHide", "0") != "1" {
			b.WriteString(`\sqrt[` + deg + "]{" + part("e") + "}")
		} else {
			b.WriteString(`\sqrt{` + part("e") + "}")
		}
	case "d":
		var es []string
		for _, k := range n.kids {
			if k.name == "e" {
				var p strings.Builder
				renderInto(&p, k, depth+1)
				es = append(es, p.String())
			}
		}
		b.WriteString(n.prop("dPr", "begChr", "(") + strings.Join(es, n.prop("dPr", "sepChr", ",")) + n.prop("dPr", "endChr", ")"))
	case "bar":
		b.WriteString(`\overline{` + part("e") + "}")
	case "limLow":
		b.WriteString(part("e") + script("_", part("lim")))
	case "limUpp":
		b.WriteString(part("e") + script("^", part("lim")))
	case "func":
		b.WriteString(part("fName") + " " + part("e"))
	case "m", "eqArr":
		var rows []string
		for _, k := range n.kids {
			if k.name == "mr" || k.name == "e" {
				var cells []string
				for _, c := range k.kids {
					if c.name == "e" {
						var p strings.Builder
						renderInto(&p, c, depth+1)
						cells = append(cells, p.String())
					}
				}
				if k.name == "e" {
					var p strings.Builder
					renderInto(&p, k, depth+1)
					cells = []string{p.String()}
				}
				rows = append(rows, strings.Join(cells, ", "))
			}
		}
		b.WriteString("[" + strings.Join(rows, "; ") + "]")
	default:
		if strings.HasSuffix(n.name, "Pr") {
			return
		}
		for _, k := range n.kids {
			renderInto(b, k, depth+1)
		}
	}
}

// script is a subscript or superscript: braces unless it is one
// character, nothing when empty.
func script(mark, s string) string {
	switch utf8.RuneCountInString(s) {
	case 0:
		return ""
	case 1:
		return mark + s
	}
	return mark + "{" + s + "}"
}
