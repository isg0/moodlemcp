// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package templates holds the document templates the server offers as MCP
// resources: a worked solution (moodlemcp://templates/solution.typ and
// solution.tex, for exercise_solve) and an exercise sheet with a switch
// that shows or hides its solutions (sheet.typ and sheet.tex, for
// exercise_create). The prompts have the client's model fill one in and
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

//go:embed sheet.typ
var sheetTypst string

//go:embed sheet.tex
var sheetLaTeX string

// SheetTypst is the Typst exercise sheet: typst compile sheet.typ, and
// without solutions typst compile --input solutions=false sheet.typ.
func SheetTypst() string { return sheetTypst }

// SheetLaTeX is the LaTeX exercise sheet; without solutions add
// -usepretex='\def\hidesolutions{}' to the latexmk command.
func SheetLaTeX() string { return sheetLaTeX }
