// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/templates"
)

// The templates are static resources: the exercise_solve and
// exercise_create prompts attach one, and a client may also list and read them. The server
// only serves their text; the client's model fills one in and compiles
// it on the user's machine. Nothing is written here.

// Template URIs and their media types (Typst and TeX have no registered
// type; these are the common ones).
const (
	uriTypst      = "moodlemcp://templates/solution.typ"
	uriLaTeX      = "moodlemcp://templates/solution.tex"
	uriSheetTypst = "moodlemcp://templates/sheet.typ"
	uriSheetLaTeX = "moodlemcp://templates/sheet.tex"
	mimeTypst     = "text/x-typst"
	mimeLaTeX     = "text/x-tex"
)

// Template kinds: a worked solution (exercise_solve) and an exercise
// sheet (exercise_create).
const (
	kindSolution = "solution"
	kindSheet    = "sheet"
)

// errResourceNotFound is the fixed text for a URI the server does not
// offer; unlike the SDK's own error it does not echo the URI.
const errResourceNotFound = "resource not found"

// docTemplate is one template resource.
type docTemplate struct {
	kind, format                       string
	uri, name, title, desc, mime, text string
}

// helpers names the blocks every template has: a worked solution for
// learning and comparing, its numbers backed by the check scripts.
const helpers = " (hint ladder first, then steps with checkpoints, final answer, verification line, common mistakes, " +
	"rubric with points per step, check scripts and their output in an appendix; source footnotes, code listings)"

// docTemplates are the templates the server offers.
func docTemplates() []docTemplate {
	return []docTemplate{
		{kind: kindSolution, format: formatTypst, uri: uriTypst, name: "solution.typ", title: "Solution template (Typst)", mime: mimeTypst,
			desc: "Typst template for a worked exercise solution" + helpers + ". Compile with: typst compile solution.typ",
			text: templates.Typst()},
		{kind: kindSolution, format: formatLaTeX, uri: uriLaTeX, name: "solution.tex", title: "Solution template (LaTeX)", mime: mimeLaTeX,
			desc: "LaTeX template for a worked exercise solution" + helpers + ". Compile with: " + cmdLaTeX + " solution.tex. " + latexResourceSafety("solution.tex"),
			text: templates.LaTeX()},
		{kind: kindSheet, format: formatTypst, uri: uriSheetTypst, name: "sheet.typ", title: "Exercise sheet template (Typst)", mime: mimeTypst,
			desc: "Typst template for an exercise sheet with points and time per task and its worked solutions" + helpers +
				"; a switch shows or hides hints and solutions. Compile with: typst compile sheet.typ; without solutions: " + cmdTypstNoSolutions,
			text: templates.SheetTypst()},
		{kind: kindSheet, format: formatLaTeX, uri: uriSheetLaTeX, name: "sheet.tex", title: "Exercise sheet template (LaTeX)", mime: mimeLaTeX,
			desc: "LaTeX template for an exercise sheet with points and time per task and its worked solutions" + helpers +
				"; a switch shows or hides hints and solutions. Compile with: " + cmdLaTeX + " sheet.tex; without solutions add " +
				preLaTeXNoSolutions + ". " + latexResourceSafety("sheet.tex"),
			text: templates.SheetLaTeX()},
	}
}

// latexResourceSafety is the safety line of a LaTeX template's
// description: a client that reads the template file without a prompt
// learns that the checks come before every compile, with the read and
// package checks as commands (the name check's allowed pattern is too
// long for a listed description; the prompts give it).
func latexResourceSafety(file string) string {
	return "Safety: TeX reads any file the user can read into the PDF and no TeX setting stops it; before " +
		"every compile run the read check and the name check that the exercise_solve and exercise_create prompts give " +
		"(format latex); each must print nothing. The read check: " + templates.LaTeXReadCheckCommand(file) +
		". The package lines (" + templates.LaTeXPackageCheckCommand(file) + ") must be exactly the template's own. " +
		"Put Moodle text in escaped, never as LaTeX."
}

// Compile commands the templates and prompts give. LaTeX runs without
// shell escape; Typst has none.
const (
	cmdLaTeX            = "latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error"
	cmdTypstNoSolutions = "typst compile --input solutions=false sheet.typ sheet.pdf"
	preLaTeXNoSolutions = templates.LaTeXNoSolutions
)

// templateFor is the template of a kind in a format.
func templateFor(kind, format string) (docTemplate, bool) {
	for _, t := range docTemplates() {
		if t.kind == kind && t.format == format {
			return t, true
		}
	}
	return docTemplate{}, false
}

// contents is the template as resource contents.
func (st docTemplate) contents() *mcp.ResourceContents {
	return &mcp.ResourceContents{URI: st.uri, MIMEType: st.mime, Text: st.text}
}

// addResources registers the templates on srv, and a check that refuses
// any other URI with a fixed text.
func addResources(srv *mcp.Server) {
	known := map[string]bool{}
	for _, st := range docTemplates() {
		known[st.uri] = true
		srv.AddResource(&mcp.Resource{
			URI: st.uri, Name: st.name, Title: st.title, Description: st.desc, MIMEType: st.mime, Size: int64(len(st.text)),
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{st.contents()}}, nil
		})
	}
	srv.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if p, ok := req.GetParams().(*mcp.ReadResourceParams); ok && method == "resources/read" && !known[p.URI] {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: errResourceNotFound}
			}
			return next(ctx, method, req)
		}
	})
}
