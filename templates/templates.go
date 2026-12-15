// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

// Package templates holds the document templates the server offers as MCP
// resources: a worked solution (moodlemcp://templates/solution.typ and
// solution.tex, for exercise_solve) and an exercise sheet with switches
// that show or hide its hints and solutions (sheet.typ and sheet.tex, for
// exercise_create). A worked solution is for learning and comparing: the
// hint ladder comes first on its own page, then the steps with their
// checkpoints, the final answer, the verification line, common mistakes,
// another way and a rubric whose points must add up (else the document
// does not compile), and an appendix with the check scripts and their
// executed output. The prompts have the client's model fill one in and
// compile it on the user's machine; the server only serves the text and
// writes nothing. Each template compiles as it is (its example has
// umlauts, math, a footnote and a code listing, and its check scripts
// print exactly the output shown), with Typst alone or with a basic TeX
// installation and no shell escape.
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
// without solutions typst compile --input solutions=false sheet.typ (add
// --input hints=true to keep the hint page).
func SheetTypst() string { return sheetTypst }

// SheetLaTeX is the LaTeX exercise sheet; without solutions add
// -usepretex="\def\hidesolutions{}" to the latexmk command (with
// \def\showhints{} in it too to keep the hint page).
func SheetLaTeX() string { return sheetLaTeX }

// LaTeXNoSolutions is the latexmk option that hides a sheet's solutions
// (with \def\showhints{} added, the hint page stays). Double quotes keep
// the backslashes in POSIX shells, PowerShell and cmd alike.
const LaTeXNoSolutions = `-usepretex="\def\hidesolutions{}"`

// LaTeXReadCheck is the pattern (grep -E, and .NET for PowerShell's
// Select-String) of the common ways a LaTeX document can read another
// file: \input, \include (and \includegraphics), listings and verbatim
// input, \openin and \read, the file tests, catchfile, pdfTeX's file
// primitives and \pdfobj file, expl3's file functions, Lua, ^^
// notation, and listings' inputencoding key (inputenc's \inputencoding
// reads value.def; the templates load no inputenc, and the package check
// keeps it out, which also stops a key built from macros). It is the first of two checks; the name check (LaTeXNames and
// LaTeXAllowed) is the one that holds, as a list of known reads can never
// be complete. TeX reads any file the user can read: openin_any does not
// stop absolute reads here (TeX Live 2026 made it a no-op, and before it
// absolute paths often passed too), so only these checks keep a file out
// of the PDF. A document from the templates needs none of these.
const LaTeXReadCheck = `\\(input|include|lstinputlisting|verbatiminput|openin|read|IfFileExists|InputIfFileExists|` +
	`CatchFile|pdffiledump|pdfmdfivesum|pdffilesize|pdfobj|pdfximage|embedfile|attachfile|file_|directlua|luaexec|` +
	`csname|catcode|scantokens)|\^\^|inputencoding`

// LaTeXPackageCheck finds the lines that load packages or a class; they
// must be exactly the template's own (a package can read files too).
const LaTeXPackageCheck = `\\(documentclass|usepackage|RequirePackage)`

// LaTeXReadCheckCommand is the read check as a POSIX shell command on
// file: it prints the reads it finds, and nothing for a document that may
// be compiled. -a reads the file as text even with a NUL (which TeX
// ignores) or a byte that is not UTF-8: without it grep takes the file for
// binary, says so on stderr and prints nothing. The checks of this
// package all use it.
func LaTeXReadCheckCommand(file string) string {
	return "grep -anE '" + LaTeXReadCheck + "' " + file
}

// LaTeXReadCheckPowerShell is the read check in PowerShell, case-sensitive.
func LaTeXReadCheckPowerShell(file string) string {
	return "Select-String -CaseSensitive -Pattern '" + LaTeXReadCheck + "' " + file
}

// LaTeXPackageCheckCommand is the package check as a POSIX shell command
// on file: it prints the package and class lines, which must be exactly
// the template's own.
func LaTeXPackageCheckCommand(file string) string {
	return "grep -anE '" + LaTeXPackageCheck + "' " + file
}
