// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/isg0/moodlemcp/templates"
)

// The solution templates are static resources: the exercise_solve prompt
// attaches one, and a client may also list and read them. The server
// only serves their text; the client's model fills one in and compiles
// it on the user's machine. Nothing is written here.

// Template URIs and their media types (Typst and TeX have no registered
// type; these are the common ones).
const (
	uriTypst  = "moodlemcp://templates/solution.typ"
	uriLaTeX  = "moodlemcp://templates/solution.tex"
	mimeTypst = "text/x-typst"
	mimeLaTeX = "text/x-tex"
)

// errResourceNotFound is the fixed text for a URI the server does not
// offer; unlike the SDK's own error it does not echo the URI.
const errResourceNotFound = "resource not found"

// solutionTemplate is one template resource.
type solutionTemplate struct {
	uri, name, title, desc, mime, text string
}

// solutionTemplates are the templates, by output format of exercise_solve.
func solutionTemplates() map[string]solutionTemplate {
	return map[string]solutionTemplate{
		formatTypst: {uri: uriTypst, name: "solution.typ", title: "Solution template (Typst)", mime: mimeTypst,
			desc: "Typst template for a worked exercise solution (exercise, task, source footnotes, assumptions, " +
				"checks, boxed results, code listings). Compile with: typst compile solution.typ",
			text: templates.Typst()},
		formatLaTeX: {uri: uriLaTeX, name: "solution.tex", title: "Solution template (LaTeX)", mime: mimeLaTeX,
			desc: "LaTeX template for a worked exercise solution (exercise, task, source footnotes, assumptions, " +
				"checks, boxed results, code listings). Compile with: " +
				"latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error solution.tex",
			text: templates.LaTeX()},
	}
}

// contents is the template as resource contents.
func (st solutionTemplate) contents() *mcp.ResourceContents {
	return &mcp.ResourceContents{URI: st.uri, MIMEType: st.mime, Text: st.text}
}

// addResources registers the templates on srv, and a check that refuses
// any other URI with a fixed text.
func addResources(srv *mcp.Server) {
	known := map[string]bool{}
	for _, st := range solutionTemplates() {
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
