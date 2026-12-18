// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package tools

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/isg0/moodlemcp/doctext"
	"github.com/isg0/moodlemcp/moodle"
)

// maxSentPages caps the pages of a PDF sent at once (as original with
// pages): a client renders each page as an image.
const maxSentPages = 10

// Errors of a page subset (fixed texts).
var (
	errPageList    = inputError("with as \"original\", pages must look like 3, 3-5 or 4,9,12-14")
	errPagesNotPDF = inputError("pages with as \"original\" work only for PDFs; other files come whole")
	errManyPages   = inputError("at most " + strconv.Itoa(maxSentPages) + " pages are sent at once; choose fewer")
	errPagesLarge  = inputError("the chosen pages make a PDF larger than 5 MB, the most sent at once; choose fewer pages")
)

// pagesAnswer sends chosen pages of a PDF as a new PDF that holds only
// them (doctext.PDFPages leaves actions, forms, annotations, embedded
// files and the outline behind); the file may be larger than what is
// sent whole, as long as the pages fit.
func (c *call) pagesAnswer(out readFileOut, f moodle.FileData, kind, pages string) (any, error) {
	if kind != doctext.KindPDF {
		return nil, errPagesNotPDF
	}
	ranges, err := parsePageList(pages)
	if err != nil {
		return nil, err
	}
	ps, err := doctext.PDFPages(c.ctx, f.Data, ranges, maxSentPages, MaxAttachmentBytes, doctext.DefaultLimits())
	switch {
	case errors.Is(err, doctext.ErrManyPages):
		return nil, errManyPages
	case errors.Is(err, doctext.ErrPagesTooLarge):
		return nil, errPagesLarge
	case err != nil:
		return nil, docError(err)
	}
	list := pageList(ps.Pages)
	out.Kind, out.Mode, out.Unit, out.Units = doctext.KindPDF, "pages", doctext.UnitPage, ps.Total
	out.SentPages, out.SentBytes = ps.Pages, len(ps.Data)
	out.Original = pdfEstimate(len(ps.Pages))
	out.Notes = append(out.Notes, "sent pages "+list+" ("+strconv.Itoa(len(ps.Pages))+" of "+strconv.Itoa(ps.Total)+
		") as a PDF of "+sizeText(int64(len(ps.Data)))+"; links, forms, bookmarks and attachments of the file are left out")
	name := strings.TrimSuffix(f.Name, ".pdf")
	name = strings.TrimSuffix(name, ".PDF") + " (pages " + list + ").pdf"
	return fileAnswer{out: out, attachments: []Attachment{{MIME: "application/pdf", Data: ps.Data, Name: name}}}, nil
}

// parsePageList reads pages for a subset: "3", "3-5", "3-" (to the
// end) or a list of them, "4,9,12-14".
func parsePageList(s string) ([]doctext.PageRange, error) {
	var out []doctext.PageRange
	for part := range strings.SplitSeq(s, ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		from, to, err := parsePages(part)
		if err != nil {
			return nil, errPageList
		}
		out = append(out, doctext.PageRange{From: from, To: to})
	}
	if len(out) == 0 {
		return nil, errPageList
	}
	return out, nil
}

// pageList writes pages compactly: 2, 5-7, 9.
func pageList(pages []int) string {
	var parts []string
	for i := 0; i < len(pages); {
		j := i
		for j+1 < len(pages) && pages[j+1] == pages[j]+1 {
			j++
		}
		part := strconv.Itoa(pages[i])
		if j > i {
			part += "-" + strconv.Itoa(pages[j])
		}
		parts = append(parts, part)
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// visualPages is the hint for a PDF's pages with little text or mostly
// images (at most maxSentPages of them named), or "".
func visualPages(out readFileOut) string {
	if out.Kind != doctext.KindPDF {
		return ""
	}
	pages := slices.Concat(out.ImageHeavy, out.LittleText)
	slices.Sort(pages)
	pages = slices.Compact(pages)
	if len(pages) == 0 {
		return ""
	}
	list := pageList(pages[:min(len(pages), maxSentPages)])
	if len(pages) > maxSentPages {
		list += " and " + strconv.Itoa(len(pages)-maxSentPages) + " more"
	}
	return "pages " + list + " are mostly images or have little text (diagrams, formulas, scans): as \"original\" with pages " +
		"(at most " + strconv.Itoa(maxSentPages) + ") sends just those pages as a PDF to look at"
}
