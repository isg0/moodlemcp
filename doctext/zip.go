// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package doctext

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// archive is an opened zip with the limits of Extract.
type archive struct {
	z     *zip.Reader
	lim   Limits
	files map[string]*zip.File
	// used counts the bytes unpacked so far.
	used int64
}

func openArchive(data []byte, lim Limits) (*archive, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrBroken
	}
	if lim.MaxEntries > 0 && len(z.File) > lim.MaxEntries {
		return nil, ErrTooLarge
	}
	a := &archive{z: z, lim: lim, files: make(map[string]*zip.File, len(z.File))}
	for _, f := range z.File {
		a.files[strings.TrimPrefix(f.Name, "/")] = f
	}
	return a, nil
}

// errMissing: the archive lacks an entry.
var errMissing = errors.New("missing entry")

// read unpacks one entry within the limits: its size, the ratio to its
// packed size and the total.
func (a *archive) read(name string) ([]byte, error) {
	f, ok := a.files[name]
	if !ok {
		return nil, errMissing
	}
	limit := a.lim.MaxStream
	if a.lim.MaxUncompressed > 0 {
		limit = min(limit, a.lim.MaxUncompressed-a.used)
	}
	if limit <= 0 || f.UncompressedSize64 > uint64(limit) {
		return nil, ErrTooLarge
	}
	if a.lim.MaxRatio > 0 && f.UncompressedSize64 > 1<<20 && f.UncompressedSize64/max(f.CompressedSize64, 1) > uint64(a.lim.MaxRatio) {
		return nil, ErrTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, ErrBroken
	}
	defer func() { _ = rc.Close() }()
	// The sizes in the directory may lie: count what comes out.
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	a.used += int64(len(b))
	switch {
	case int64(len(b)) > limit:
		return nil, ErrTooLarge
	case a.lim.MaxRatio > 0 && len(b) > 1<<20 && uint64(len(b))/max(f.CompressedSize64, 1) > uint64(a.lim.MaxRatio):
		return nil, ErrTooLarge
	case err != nil:
		return nil, ErrBroken
	}
	return b, nil
}

// readZip reads the Office and OpenDocument formats.
func readZip(ctx context.Context, kind string, data []byte, lim Limits) (*Doc, error) {
	a, err := openArchive(data, lim)
	if err != nil {
		return nil, err
	}
	switch kind {
	case KindDocx:
		return readDocx(ctx, a, lim)
	case KindPptx:
		return readPptx(ctx, a, lim)
	case KindXlsx:
		return readXlsx(ctx, a, lim)
	case KindOdt:
		return readODF(ctx, a, lim, false)
	case KindOds:
		return readOds(ctx, a, lim)
	default:
		return readODF(ctx, a, lim, true)
	}
}

// xmlWalk calls fn for every element start, end and text of an XML
// document. encoding/xml resolves no external entities and fetches
// nothing.
func xmlWalk(data []byte, stop func() bool, fn func(t xml.Token)) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	for n := 0; ; n++ {
		if n%8192 == 0 && stop() {
			return nil
		}
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrBroken
		}
		fn(t)
	}
}

func attr(e xml.StartElement, local string) string {
	for _, a := range e.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// docx

var reHeadingStyle = regexp.MustCompile(`(?i)^(?:heading|berschrift|überschrift|titre|titolo|título|kop)\s*(\d)$`)

// docxStyles maps paragraph style ids to heading levels (styles.xml: the
// style's name "heading N" or "Title", or its outline level).
func docxStyles(a *archive, stop func() bool) map[string]int {
	out := map[string]int{}
	data, err := a.read("word/styles.xml")
	if err != nil {
		return out
	}
	id := ""
	_ = xmlWalk(data, stop, func(t xml.Token) {
		e, ok := t.(xml.StartElement)
		if !ok {
			return
		}
		switch e.Name.Local {
		case "style":
			id = attr(e, "styleId")
		case "name":
			n := strings.ToLower(attr(e, "val"))
			if m := reHeadingStyle.FindStringSubmatch(n); m != nil && id != "" {
				out[id], _ = strconv.Atoi(m[1])
			} else if (n == "title" || n == "titel") && id != "" {
				out[id] = 1
			}
		case "outlineLvl":
			if v, err := strconv.Atoi(attr(e, "val")); err == nil && id != "" && v < 9 {
				if _, have := out[id]; !have {
					out[id] = v + 1
				}
			}
		}
	})
	return out
}

// readDocx reads word/document.xml: paragraphs as lines, heading styles
// as headings, tables as compact Markdown rows, image alt texts, and the
// footnotes at the end.
func readDocx(ctx context.Context, a *archive, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindDocx, UnitLine, lim)
	data, err := a.read("word/document.xml")
	if err != nil {
		return nil, archiveErr(err)
	}
	styles := docxStyles(a, b.stop)
	if err := docxBody(b, data, styles, ""); err != nil {
		return nil, err
	}
	if notes, err := a.read("word/footnotes.xml"); err == nil {
		_ = docxBody(b, notes, styles, "Footnote: ")
	}
	return b.finish(), nil
}

// docxBody adds the paragraphs and tables of a document or footnotes
// part; prefix starts each paragraph (footnotes).
func docxBody(b *builder, data []byte, styles map[string]int, prefix string) error {
	var cur strings.Builder
	tb := docxTable{b: b}
	level, inText := 0, false
	var office officeXML
	return xmlWalk(data, b.stop, func(t xml.Token) {
		if text, taken := office.token(t); taken {
			cur.WriteString(text)
			return
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "tbl", "tr", "tc":
				tb.start(e.Name.Local)
			case "p":
				cur.Reset()
				level = 0
			case "pStyle":
				if lv, ok := styles[attr(e, "val")]; ok {
					level = lv
				} else if m := reHeadingStyle.FindStringSubmatch(attr(e, "val")); m != nil {
					level, _ = strconv.Atoi(m[1])
				}
			case "outlineLvl":
				if v, err := strconv.Atoi(attr(e, "val")); err == nil && v < 9 {
					level = v + 1
				}
			case "t":
				inText = true
			case "tab":
				cur.WriteByte('\t')
			case "br", "cr":
				cur.WriteByte('\n')
			case "docPr":
				if d := strings.TrimSpace(attr(e, "descr")); d != "" {
					cur.WriteString("[image: " + clip(d, 200) + "]")
				}
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inText = false
			case "p":
				text := strings.TrimSpace(cur.String())
				switch {
				case tb.depth > 0:
					tb.para(text)
				case text != "" || prefix == "":
					if text != "" {
						text = prefix + text
					}
					b.add(text, 0, level)
				}
				cur.Reset()
			case "tbl", "tr", "tc":
				tb.end(e.Name.Local)
			}
		case xml.CharData:
			if inText {
				cur.Write(e)
			}
		}
	})
}

// docxTable is the state of the tables of a Word part. depth counts the
// open tables, cells the open cells: only the outermost table makes rows
// and only its cells are cells; a table or a cell inside a cell (even
// one opened inside itself) adds its text to that cell, once.
type docxTable struct {
	b                  *builder
	row                []string
	cell               strings.Builder
	depth, cells, rows int
}

func (tb *docxTable) start(name string) {
	switch name {
	case "tbl":
		tb.depth++
		if tb.depth == 1 {
			tb.rows = 0
		}
	case "tr":
		if tb.depth == 1 && tb.cells == 0 {
			tb.row = tb.row[:0]
		}
	case "tc":
		if tb.cells++; tb.cells == 1 {
			tb.cell.Reset()
		}
	}
}

// para adds a paragraph's text to the open cell.
func (tb *docxTable) para(text string) {
	if tb.cell.Len() > 0 && text != "" {
		tb.cell.WriteString(" ")
	}
	tb.cell.WriteString(strings.Join(strings.Fields(text), " "))
}

func (tb *docxTable) end(name string) {
	switch name {
	case "tc":
		if tb.cells--; tb.cells != 0 {
			return
		}
		// Each cell is charged to the text budget as it is kept: the
		// row is joined only within it.
		if text := strings.ReplaceAll(tb.cell.String(), "|", "\\|"); tb.b.cells(len(text) + slotCost) {
			tb.row = append(tb.row, text)
		}
	case "tr":
		if tb.depth == 1 && tb.cells == 0 {
			tb.b.add("| "+strings.Join(tb.row, " | ")+" |", 0, 0)
			if tb.rows == 0 {
				tb.b.add("|"+strings.Repeat(" --- |", len(tb.row)), 0, 0)
			}
			tb.rows++
		}
	case "tbl":
		tb.depth--
	}
}

func archiveErr(err error) error {
	if errors.Is(err, ErrTooLarge) {
		return ErrTooLarge
	}
	return ErrBroken
}

// relTargets reads a relationships part: id -> target path, resolved
// against dir.
func relTargets(a *archive, rels, dir string, stop func() bool) map[string]string {
	out := map[string]string{}
	data, err := a.read(rels)
	if err != nil {
		return out
	}
	_ = xmlWalk(data, stop, func(t xml.Token) {
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == "Relationship" {
			target := attr(e, "Target")
			if strings.HasPrefix(target, "/") {
				target = strings.TrimPrefix(target, "/")
			} else {
				target = path.Clean(path.Join(dir, target))
			}
			out[attr(e, "Id")] = target
		}
	})
	return out
}

// pptx

// readPptx reads the slides in their order: each slide a unit, its title
// placeholder the heading, pictures counted.
func readPptx(ctx context.Context, a *archive, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindPptx, UnitSlide, lim)
	pres, err := a.read("ppt/presentation.xml")
	if err != nil {
		return nil, archiveErr(err)
	}
	rels := relTargets(a, "ppt/_rels/presentation.xml.rels", "ppt", b.stop)
	var order []string
	if err := xmlWalk(pres, b.stop, func(t xml.Token) {
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == "sldId" {
			for _, at := range e.Attr {
				if at.Name.Local == "id" && at.Name.Space != "" {
					order = append(order, rels[at.Value])
				}
			}
		}
	}); err != nil {
		return nil, err
	}
	for _, name := range order {
		if b.stop() || lim.MaxUnits > 0 && len(b.d.units) >= lim.MaxUnits {
			b.d.note(NoteCapped)
			break
		}
		data, err := a.read(name)
		if err != nil {
			if errors.Is(err, ErrTooLarge) {
				b.d.note(NoteCapped)
				break
			}
			b.d.note(NoteBroken)
			continue
		}
		var notes []byte
		dir, file := path.Split(name)
		for _, target := range relTargets(a, dir+"_rels/"+file+".rels", strings.TrimSuffix(dir, "/"), b.stop) {
			if strings.Contains(target, "notesSlide") {
				notes, _ = a.read(target)
			}
		}
		if err := pptxSlide(b, data, notes); err != nil {
			b.d.note(NoteBroken)
		}
	}
	return b.finish(), nil
}

// pptxPara is a paragraph of a slide or its notes.
type pptxPara struct {
	text  string
	title bool
}

// noisePlaceholders are the date, footer and number placeholders of
// slides and notes, left out; sldImg is the slide picture on a notes page.
var noisePlaceholders = map[string]bool{"dt": true, "ftr": true, "sldNum": true, "hdr": true, "sldImg": true}

// reGenericAlt matches the alt text that tools fill in by themselves: the
// shape names of Google Slides ("Google Shape;123;p4") and the numbered
// picture names of PowerPoint, in English and German ("Picture 3",
// "Grafik 2", "Bild 1", "Image 4"). They say nothing about the picture.
var reGenericAlt = regexp.MustCompile(`(?i)^(?:google shape;\d+;p\d+|(?:picture|image|grafik|bild|graphic)\s*\d+)$`)

// pptxText reads the paragraphs of a slide or notes part: placeholders
// of dates, footers and numbers left out (skipped reports them), the
// pictures counted, each with its alt text unless that is generic.
func pptxText(data []byte, stop func() bool) (paras []pptxPara, images int, skipped bool, err error) {
	var cur strings.Builder
	title, noise, inText := false, false, false
	// pic: inside a picture whose alt text is not read yet.
	pic := false
	var office officeXML
	// A table's rows: the cells of the outermost table (tables counts
	// the open ones, rows its rows), each row one paragraph "| a | b |",
	// the first followed by the separator row "| --- | --- |".
	var row []string
	var cell strings.Builder
	tables, rows := 0, 0
	err = xmlWalk(data, stop, func(t xml.Token) {
		if text, taken := office.token(t); taken {
			cur.WriteString(text)
			return
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "sp", "graphicFrame":
				// A shape or a table after the title is not the title.
				title, noise = false, false
			case "tbl":
				if tables++; tables == 1 {
					row, rows = row[:0], 0
				}
			case "tc":
				if tables == 1 {
					cell.Reset()
				}
			case "ph":
				ty := attr(e, "type")
				title = ty == "title" || ty == "ctrTitle"
				noise = noisePlaceholders[ty]
				skipped = skipped || noise && ty != "sldImg"
			case "t":
				inText = true
			case "br":
				cur.WriteByte(' ')
			case "pic":
				images++
				pic = true
			case "cNvPr":
				if !pic {
					break
				}
				pic = false
				if d := strings.TrimSpace(attr(e, "descr")); d != "" && !reGenericAlt.MatchString(d) {
					paras = append(paras, pptxPara{text: "[image: " + clip(d, 200) + "]"})
				}
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "pic":
				pic = false
			case "t":
				inText = false
			case "sp":
				title, noise = false, false
			case "p":
				switch {
				case tables > 0:
					if text := strings.Join(strings.Fields(cur.String()), " "); text != "" {
						if cell.Len() > 0 {
							cell.WriteByte(' ')
						}
						cell.WriteString(text)
					}
				case strings.TrimSpace(cur.String()) != "" && !noise:
					paras = append(paras, pptxPara{text: cur.String(), title: title})
				}
				cur.Reset()
			case "tc":
				if tables == 1 {
					row = append(row, strings.ReplaceAll(cell.String(), "|", "\\|"))
				}
			case "tr":
				if tables == 1 && len(row) > 0 {
					rows++
					paras, row = pptxRow(paras, row, rows == 1), row[:0]
				}
			case "tbl":
				tables = max(tables-1, 0)
			}
		case xml.CharData:
			if inText {
				cur.Write(e)
			}
		}
	})
	return paras, images, skipped, err
}

// pptxRow adds a table row "| a | b |" to paras; the first row of a
// table is followed by the separator row that makes it a Markdown table.
func pptxRow(paras []pptxPara, row []string, first bool) []pptxPara {
	paras = append(paras, pptxPara{text: "| " + strings.Join(row, " | ") + " |"})
	if first {
		paras = append(paras, pptxPara{text: "|" + strings.Repeat(" --- |", len(row))})
	}
	return paras
}

// pptxSlide adds one slide: its title first, its text, then its speaker
// notes (often the explanation of the slide).
func pptxSlide(b *builder, data, notes []byte) error {
	paras, images, skipped, err := pptxText(data, b.stop)
	if skipped {
		b.d.removed("slide dates, footers and numbers")
	}
	var titles []string
	for _, p := range paras {
		if p.title {
			titles = append(titles, strings.TrimSpace(p.text))
		}
	}
	u := b.unit(cleanLine(strings.Join(titles, " ")))
	b.d.units[u-1].images = images
	if len(titles) > 0 {
		// The title goes first, whatever its place in the slide.
		b.addOne(b.d.units[u-1].title, u, 1)
	}
	for _, p := range paras {
		if !p.title {
			b.add(p.text, u, 0)
		}
	}
	if notes != nil {
		np, _, _, _ := pptxText(notes, b.stop)
		for i, p := range np {
			if i == 0 {
				b.add("Notes: "+p.text, u, 0)
				continue
			}
			b.add(p.text, u, 0)
		}
	}
	return err
}

// xlsx

// readXlsx reads the sheets: each sheet a unit headed by its name and
// size, a row a line "R<row>: cell | cell" with the cached values (not
// the formulas).
func readXlsx(ctx context.Context, a *archive, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindXlsx, UnitSheet, lim)
	wb, err := a.read("xl/workbook.xml")
	if err != nil {
		return nil, archiveErr(err)
	}
	rels := relTargets(a, "xl/_rels/workbook.xml.rels", "xl", b.stop)
	shared := sharedStrings(a, b.stop)
	type sheet struct{ name, part string }
	var sheets []sheet
	if err := xmlWalk(wb, b.stop, func(t xml.Token) {
		if e, ok := t.(xml.StartElement); ok && e.Name.Local == "sheet" {
			for _, at := range e.Attr {
				if at.Name.Local == "id" && at.Name.Space != "" {
					sheets = append(sheets, sheet{name: attr(e, "name"), part: rels[at.Value]})
				}
			}
		}
	}); err != nil {
		return nil, err
	}
	for _, s := range sheets {
		if b.stop() {
			break
		}
		if lim.MaxUnits > 0 && len(b.d.units) >= lim.MaxUnits {
			b.d.note(NoteCapped)
			break
		}
		data, err := a.read(s.part)
		if errors.Is(err, ErrTooLarge) {
			b.d.note(NoteCapped)
			continue
		}
		if err != nil {
			b.d.note(NoteBroken)
			continue
		}
		g, err := xlsxGrid(data, shared, b.stop, b.cells)
		if err != nil {
			b.d.note(NoteBroken)
		}
		b.sheet(s.name, g)
	}
	return b.finish(), nil
}

// grid is the cells of a sheet: rows in order with their numbers.
type grid struct {
	rows  []int
	cells [][]string
	cols  int
	// formulas are the formula texts of cells that have one, by row
	// index (into rows) and column (1-based).
	formulas map[[2]int]string
}

// formula records the formula text of the cell at row index i, column
// col.
func (g *grid) formula(i, col int, f string) {
	if f == "" {
		return
	}
	if g.formulas == nil {
		g.formulas = map[[2]int]string{}
	}
	g.formulas[[2]int{i, col}] = f
}

// sheet adds a sheet as a unit: a heading with its size, then its rows
// while the budgets last.
func (b *builder) sheet(name string, g grid) {
	u := b.unit(name)
	title := name
	if len(g.rows) > 0 {
		title += " (" + itoa(len(g.rows)) + " rows × " + itoa(g.cols) + " columns, " + cellName(1, g.rows[0]) + ":" +
			cellName(g.cols, g.rows[len(g.rows)-1]) + ")"
	}
	b.addOne(cleanLine(title), u, 1)
	for i, r := range g.rows {
		if b.full || i%1024 == 0 && b.ctx.Err() != nil {
			break
		}
		b.add("R"+itoa(r)+": "+strings.Join(g.cells[i], " | "), u, 0)
	}
	b.d.sheets = append(b.d.sheets, g)
}

// xlsxGrid reads the cells of a sheet part; charge counts each cell
// against the text budget (builder.cells).
func xlsxGrid(data []byte, shared []string, stop func() bool, charge func(int) bool) (grid, error) {
	r := &xlsxReader{shared: shared, masters: map[string]string{}, charge: charge}
	err := xmlWalk(data, stop, func(t xml.Token) {
		switch e := t.(type) {
		case xml.StartElement:
			r.start(e)
		case xml.EndElement:
			r.end(e.Name.Local)
		case xml.CharData:
			switch {
			case r.inF:
				r.f.Write(e)
			case r.inV:
				r.cur.Write(e)
			}
		}
	})
	return r.g, err
}

// xlsxReader is the state of reading a sheet part.
type xlsxReader struct {
	shared   []string
	g        grid
	row      []string
	cur, f   strings.Builder
	typ, ref string
	inV, inF bool
	rowN     int
	// A shared formula's followers have no text: they name the cell
	// that holds it (by its si).
	shareOf     string
	masters     map[string]string
	rowFormulas map[int]string
	charge      func(int) bool
}

func (r *xlsxReader) start(e xml.StartElement) {
	switch e.Name.Local {
	case "row":
		r.row, r.rowFormulas = nil, nil
		r.rowN, _ = strconv.Atoi(attr(e, "r"))
		if r.rowN <= 0 {
			r.rowN = len(r.g.rows) + 1
		}
	case "c":
		r.typ, r.ref, r.shareOf = attr(e, "t"), attr(e, "r"), ""
		r.cur.Reset()
		r.f.Reset()
	case "v", "t":
		r.inV = true
	case "f":
		r.inF = true
		if attr(e, "t") == "shared" {
			r.shareOf = attr(e, "si")
		}
	}
}

func (r *xlsxReader) end(name string) {
	switch name {
	case "v", "t":
		r.inV = false
	case "f":
		r.inF = false
	case "c":
		r.cell()
	case "row":
		for len(r.row) > 0 && r.row[len(r.row)-1] == "" {
			r.row = r.row[:len(r.row)-1]
		}
		if len(r.row) > 0 {
			for col, ft := range r.rowFormulas {
				r.g.formula(len(r.g.rows), col, ft)
			}
			r.g.rows = append(r.g.rows, r.rowN)
			r.g.cells = append(r.g.cells, r.row)
			r.g.cols = max(r.g.cols, len(r.row))
		}
	}
}

// cell places a finished cell (its cached value, its formula) in the row.
func (r *xlsxReader) cell() {
	v := r.cur.String()
	if r.typ == "s" {
		if i, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && i >= 0 && i < len(r.shared) {
			v = r.shared[i]
		}
	}
	col := len(r.row) + 1
	if c, _, ok := parseCell(r.ref); ok && c >= col {
		col = c
	}
	// A shared string counts each time a cell names it; a cell far to
	// the right counts its padding.
	if col > maxSheetCols || !r.charge(len(v)+slotCost*(col-len(r.row))) {
		return
	}
	for len(r.row) < col-1 {
		r.row = append(r.row, "")
	}
	r.row = append(r.row, collapseSpace(v))
	ft := strings.TrimSpace(r.f.String())
	switch {
	case ft != "" && r.shareOf != "":
		r.masters[r.shareOf] = r.ref
	case ft == "" && r.shareOf != "" && r.masters[r.shareOf] != "":
		ft = "(shared formula of " + r.masters[r.shareOf] + ")"
	}
	if ft != "" {
		if r.rowFormulas == nil {
			r.rowFormulas = map[int]string{}
		}
		r.rowFormulas[col] = "=" + ft
	}
}

// parseCell reads a cell name ("C12": column 3, row 12).
func parseCell(s string) (col, row int, ok bool) {
	i := 0
	for i < len(s) && (s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
		col = col*26 + int(s[i]&^0x20-'A'+1)
		i++
		if col > 1<<20 {
			return 0, 0, false
		}
	}
	if i == 0 || i == len(s) {
		return 0, 0, false
	}
	row, err := strconv.Atoi(s[i:])
	return col, row, err == nil && row > 0
}

// cellName is the name of a cell (3, 12: "C12").
func cellName(col, row int) string {
	name := ""
	for col > 0 {
		col--
		name = string(rune('A'+col%26)) + name
		col /= 26
	}
	return name + itoa(row)
}

func sharedStrings(a *archive, stop func() bool) []string {
	data, err := a.read("xl/sharedStrings.xml")
	if err != nil {
		return nil
	}
	var out []string
	var cur strings.Builder
	inT := false
	_ = xmlWalk(data, stop, func(t xml.Token) {
		switch e := t.(type) {
		case xml.StartElement:
			if e.Name.Local == "si" {
				cur.Reset()
			}
			inT = e.Name.Local == "t"
		case xml.EndElement:
			if e.Name.Local == "si" {
				out = append(out, cur.String())
			}
			inT = false
		case xml.CharData:
			if inT {
				cur.Write(e)
			}
		}
	})
	return out
}

// OpenDocument

// readODF reads content.xml of a text (odt: lines, text:h headings) or a
// presentation (odp: draw:page slides, title frames, speaker notes).
func readODF(ctx context.Context, a *archive, lim Limits, slides bool) (*Doc, error) {
	kind, unit := KindOdt, UnitLine
	if slides {
		kind, unit = KindOdp, UnitSlide
	}
	b := newBuilder(ctx, kind, unit, lim)
	data, err := a.read("content.xml")
	if err != nil {
		return nil, archiveErr(err)
	}
	r := &odfReader{b: b, slides: slides}
	err = xmlWalk(data, b.stop, func(t xml.Token) {
		switch e := t.(type) {
		case xml.StartElement:
			r.start(e)
		case xml.EndElement:
			r.end(e.Name.Local)
		case xml.CharData:
			if r.depth > 0 {
				r.cur.Write(e)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return b.finish(), nil
}

// odfReader is the state of reading OpenDocument content.
type odfReader struct {
	b                       *builder
	slides                  bool
	cur                     strings.Builder
	depth, level, u         int
	title, notes, firstNote bool
}

func (r *odfReader) start(e xml.StartElement) {
	switch e.Name.Local {
	case "notes":
		r.notes, r.firstNote = true, true
	case "page":
		if r.slides {
			r.u = r.b.unit("")
		}
	case "frame":
		r.title = attr(e, "class") == "title"
	case "image":
		if r.slides && r.u > 0 {
			r.b.d.units[r.u-1].images++
		}
	case "h", "p":
		if r.depth == 0 {
			r.cur.Reset()
			r.level = 0
			if e.Name.Local == "h" {
				r.level, _ = strconv.Atoi(attr(e, "outline-level"))
				r.level = max(r.level, 1)
			}
		}
		r.depth++
	case "s":
		n, _ := strconv.Atoi(attr(e, "c"))
		r.cur.WriteString(strings.Repeat(" ", min(max(n, 1), 80)))
	case "tab":
		r.cur.WriteByte('\t')
	case "line-break":
		r.cur.WriteByte('\n')
	}
}

func (r *odfReader) end(name string) {
	switch name {
	case "h", "p":
		r.depth--
		if r.depth == 0 {
			r.paragraph()
		}
	case "frame":
		r.title = false
	case "notes":
		r.notes = false
	}
}

// paragraph adds a finished paragraph: a slide title, a note or text.
func (r *odfReader) paragraph() {
	b, lv, text := r.b, r.level, r.cur.String()
	if r.slides && r.title {
		lv = 1
		if r.u > 0 && b.d.units[r.u-1].title == "" {
			b.d.units[r.u-1].title = strings.TrimSpace(text)
		}
	}
	if r.notes && strings.TrimSpace(text) != "" {
		lv = 0
		if r.firstNote {
			text, r.firstNote = "Notes: "+text, false
		}
	}
	if !r.slides || r.u > 0 {
		b.add(text, r.u, lv)
	}
}

// readOds reads the sheets of an OpenDocument spreadsheet as readXlsx
// does: repeated rows and columns are spread out (empty ones only
// counted), a cell's text is its paragraphs, else its value; formulas are
// kept for Formulas. Annotations (comments) are left out.
func readOds(ctx context.Context, a *archive, lim Limits) (*Doc, error) {
	b := newBuilder(ctx, KindOds, UnitSheet, lim)
	data, err := a.read("content.xml")
	if err != nil {
		return nil, archiveErr(err)
	}
	r := &odsReader{b: b, lim: lim}
	if err := xmlWalk(data, b.stop, r.token); err != nil {
		return nil, err
	}
	return b.finish(), nil
}

// Caps of a sheet: the copies of a repeated row or column (OpenDocument)
// that holds something, the columns of a row (16384, column XFD, as in
// Excel) and any repeat count (1048576, the rows of an Excel sheet), so
// counts that add up cannot overflow.
const (
	maxOdsRepeat = 1000
	maxSheetCols = 16384
	maxRepeat    = 1 << 20
)

// odsReader is the state of reading an OpenDocument spreadsheet.
type odsReader struct {
	b    *builder
	lim  Limits
	name string
	g    grid
	// row: the cells of the current row; rowN its number, rowRep its
	// repeat count; rowFormulas its formulas by column.
	row         []string
	rowFormulas map[int]string
	rowN        int
	rowRep      int
	// col is the next column (1-based); colRep, value and formula are
	// of the current cell, cur its text, paras its paragraphs so far.
	col            int
	colRep         int
	value, formula string
	cur            strings.Builder
	inCell, inP    bool
	paras, annot   int
	sheets         int
}

func repeat(e xml.StartElement, local string) int {
	n, err := strconv.Atoi(attr(e, local))
	if err != nil || n < 1 {
		return 1
	}
	return min(n, maxRepeat)
}

func (r *odsReader) token(t xml.Token) {
	switch e := t.(type) {
	case xml.StartElement:
		r.start(e)
	case xml.EndElement:
		r.end(e.Name.Local)
	case xml.CharData:
		if r.inP && r.annot == 0 {
			r.cur.Write(e)
		}
	}
}

func (r *odsReader) start(e xml.StartElement) {
	switch e.Name.Local {
	case "table":
		r.name, r.g, r.rowN = attr(e, "name"), grid{}, 1
	case "table-row":
		r.row, r.rowFormulas, r.col, r.rowRep = nil, nil, 1, repeat(e, "number-rows-repeated")
	case "table-cell", "covered-table-cell":
		r.inCell, r.paras, r.colRep = true, 0, repeat(e, "number-columns-repeated")
		r.cur.Reset()
		r.value = cmpOr(attr(e, "value"), attr(e, "date-value"), attr(e, "time-value"), attr(e, "boolean-value"), attr(e, "string-value"))
		r.formula = strings.TrimSpace(attr(e, "formula"))
	case "annotation":
		r.annot++
	case "p", "h":
		if r.inCell && r.annot == 0 {
			if r.paras > 0 {
				r.cur.WriteByte(' ')
			}
			r.paras++
			r.inP = true
		}
	case "s":
		if r.inP {
			r.cur.WriteByte(' ')
		}
	case "tab", "line-break":
		if r.inP {
			r.cur.WriteByte(' ')
		}
	}
}

func (r *odsReader) end(name string) {
	switch name {
	case "annotation":
		r.annot--
	case "p", "h":
		r.inP = false
	case "table-cell", "covered-table-cell":
		r.inCell = false
		r.cell()
	case "table-row":
		r.endRow()
	case "table":
		r.sheets++
		if r.lim.MaxUnits <= 0 || r.sheets <= r.lim.MaxUnits {
			r.b.sheet(r.name, r.g)
		} else {
			r.b.d.note(NoteCapped)
		}
	}
}

// cell places a finished cell (repeated) in the row; an empty one only
// moves the column.
func (r *odsReader) cell() {
	text := collapseSpace(r.cur.String())
	if text == "" {
		text = strings.TrimSpace(r.value)
	}
	if text == "" && r.formula == "" {
		r.col += r.colRep
		return
	}
	for range min(r.colRep, maxOdsRepeat) {
		if r.col > maxSheetCols || !r.b.cells(len(text)+slotCost*(r.col-len(r.row))) {
			return
		}
		for len(r.row) < r.col-1 {
			r.row = append(r.row, "")
		}
		r.row = append(r.row, text)
		if r.formula != "" {
			if r.rowFormulas == nil {
				r.rowFormulas = map[int]string{}
			}
			// OpenFormula names its namespace first ("of:=SUM(...)").
			f := r.formula
			if i := strings.Index(f, ":="); i > 0 && i <= 8 && !strings.ContainsAny(f[:i], "[(.") {
				f = f[i+1:]
			}
			r.rowFormulas[r.col] = f
		}
		r.col++
	}
	r.col += r.colRep - min(r.colRep, maxOdsRepeat)
}

// endRow adds a finished row (repeated) to the sheet; an empty one only
// moves the row number.
func (r *odsReader) endRow() {
	if len(r.row) == 0 {
		r.rowN += r.rowRep
		return
	}
	// Each copy of the row is spread out in the text, so each counts.
	cost := 0
	for _, c := range r.row {
		cost += len(c) + slotCost
	}
	for k := range min(r.rowRep, maxOdsRepeat) {
		if k > 0 && !r.b.cells(cost) {
			return
		}
		for col, f := range r.rowFormulas {
			r.g.formula(len(r.g.rows), col, f)
		}
		r.g.rows = append(r.g.rows, r.rowN)
		r.g.cells = append(r.g.cells, r.row)
		r.g.cols = max(r.g.cols, len(r.row))
		r.rowN++
	}
	r.rowN += r.rowRep - min(r.rowRep, maxOdsRepeat)
}

// cmpOr is the first non-empty string.
func cmpOr(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}
