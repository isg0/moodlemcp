// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package templates holds the solution templates the server offers as MCP
// resources (moodlemcp://templates/solution.typ and solution.tex, for
// exercise_solve). The prompt has the client's model fill one in and
// compile it on the user's machine; the server only serves the text and
// writes nothing. Each template compiles as it is (its example body has
// umlauts, math, a footnote and a code listing), with Typst alone or with
// a basic TeX installation and no shell escape.
package templates

import _ "embed" // the templates are embedded

//go:embed solution.typ
var typst string

//go:embed solution.tex
var latex string

// Typst is the Typst template: typst compile solution.typ.
func Typst() string { return typst }

// LaTeX is the LaTeX template:
// latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error solution.tex.
func LaTeX() string { return latex }

