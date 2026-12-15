// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package templates

import (
	"regexp"
	"slices"
	"strings"
)

// LaTeXNames is the pattern (grep -oE, and .NET for PowerShell's
// Select-String -AllMatches) of the names a LaTeX document uses: each
// \begin{name} and \end{name} as a whole, and each command name. The
// name check lists them with this pattern and keeps those LaTeXAllowed
// does not match; it must keep none.
//
// The check is an allowlist because a list of known reads misses the
// ways to build a name: \UseName{input}, \begin{input} (an environment
// runs the command of its name), \@nameuse and \@@input after
// \makeatletter, \use:c and \tex_input:D after \ExplSyntaxOn. None of
// those names is allowed, and a bare \begin or \end (whose argument could
// be a macro that expands to "input") never is either.
//
// A command name is letters, as TeX reads it with the usual category
// codes; @ is taken in too, so that an internal name (\@input,
// \lst@InputListing) is refused as a whole. _ and : are left out: under
// the usual codes they end a name (\sum_ is \sum and a subscript), and
// \makeatletter, \ExplSyntaxOn and \catcode, the ways to change that, are
// refused. ^^ notation is the read check's part (LaTeXReadCheck).
const LaTeXNames = `\\(begin|end) *\{[^}]*\}|\\[A-Za-z@]+`

// names finds the names of LaTeXNames in Go (RE2 picks the first
// alternative that matches, as .NET does; grep's longest match finds the
// same here, as an environment's match is the longer one).
var names = regexp.MustCompile(LaTeXNames)

// environment takes the name out of a \begin{name} or \end{name} match.
var environment = regexp.MustCompile(`^\\(?:begin|end) *\{([^}]*)\}$`)

// commonCommands are the math and text commands a filled-in template may
// use besides the template's own: none reads a file, builds a name from
// text or changes category codes.
var commonCommands = strings.Fields(`
	textbf textit texttt textsf textrm textsc textup textmd emph underline textsuperscript textsubscript
	textbackslash textasciitilde textasciicircum textbar textless textgreater textquotedbl textendash textemdash
	textdegree textbullet textellipsis ldots dots dotsc dotsb dotsi dotsm cdots vdots ddots
	item section subsection subsubsection paragraph label ref eqref pageref footnote url href
	newline linebreak pagebreak newpage clearpage hfill vfill vspace hspace smallskip medskip bigskip
	noindent par centering raggedright raggedleft tiny scriptsize footnotesize small normalsize large Large
	LARGE huge Huge bfseries itshape ttfamily sffamily rmfamily mdseries upshape normalfont today LaTeX TeX
	ss aa AA ae AE oe OE dag ddag copyright quad qquad enspace thinspace negthinspace
	hline cline multicolumn tabularnewline toprule midrule bottomrule
	frac dfrac tfrac cfrac binom dbinom tbinom sqrt sum prod coprod int iint iiint oint lim limsup liminf sup
	inf max min log ln lg exp sin cos tan cot sec csc arcsin arccos arctan sinh cosh tanh coth det dim ker deg
	gcd arg Pr mod bmod pmod
	alpha beta gamma delta epsilon varepsilon zeta eta theta vartheta iota kappa lambda mu nu xi pi varpi rho
	varrho sigma varsigma tau upsilon phi varphi chi psi omega Gamma Delta Theta Lambda Xi Pi Sigma Upsilon Phi
	Psi Omega
	infty partial nabla cdot times div pm mp leq le geq ge neq ne approx equiv sim simeq cong propto ll gg
	leqslant geqslant subset subseteq supset supseteq subsetneq in notin ni cup cap bigcup bigcap setminus
	emptyset varnothing forall exists nexists neg lnot land lor wedge vee implies impliedby iff to gets mapsto
	rightarrow leftarrow Rightarrow Leftarrow Leftrightarrow leftrightarrow longrightarrow longleftarrow
	Longrightarrow Longleftarrow longmapsto uparrow downarrow
	left right middle big Big bigg Bigg bigl bigr Bigl Bigr biggl biggr Biggl Biggr langle rangle lfloor rfloor
	lceil rceil lvert rvert lVert rVert vert Vert mid nmid parallel perp angle triangle circ bullet star ast
	oplus otimes odot dagger prime hbar ell Re Im aleph top bot models vdash colon lbrace rbrace backslash
	mathbb mathbf mathrm mathit mathcal mathsf mathtt mathfrak boldsymbol operatorname text
	hat bar vec dot ddot tilde widehat widetilde overline underbrace overbrace overset underset stackrel
	xrightarrow xleftarrow displaystyle textstyle scriptstyle limits nolimits substack tag notag nonumber
	phantom hphantom vphantom not
`)

// commonEnvironments are the environments a filled-in template may use
// besides the template's own.
var commonEnvironments = strings.Fields(`
	itemize enumerate description center flushleft flushright quote quotation tabular array
	equation equation* align align* aligned gather gather* multline multline* split cases
	matrix pmatrix bmatrix Bmatrix vmatrix Vmatrix lstlisting verbatim minipage
`)

// neverAllowed are names the allowed pattern never holds, even where a
// template has them (a test keeps the templates free of them): a bare
// \begin or \end, the reads, the ways to build a name from text and the
// ways to change category codes. \usepackage and \documentclass stay
// allowed: the package check (LaTeXPackageCheck) holds their lines to
// the template's own.
var neverAllowed = strings.Fields(`
	begin end input include InputIfFileExists IfFileExists lstinputlisting verbatiminput openin read readline
	csname ifcsname expandafter string scantokens lowercase uppercase romannumeral catcode
	makeatletter makeatother ExplSyntaxOn ExplSyntaxOff UseName use RequirePackage
	directlua luaexec pdffiledump pdfobj pdfximage CatchFileDef everyeof endinput
`)

// LaTeXAllowed is the pattern (grep -xE, and .NET anchored with ^( )$) of
// the names a document filled in from the template tex may use: the
// template's own commands and environments, the common math and text ones
// above, and every one-letter command (the accents \c, \v, \u, and \n or
// \t in a code listing). Any other name the name check lists, the
// document must lose (or go to Typst).
func LaTeXAllowed(tex string) string {
	cmds := slices.Clone(commonCommands)
	envs := slices.Clone(commonEnvironments)
	for _, m := range names.FindAllString(tex, -1) {
		if e := environment.FindStringSubmatch(m); e != nil {
			envs = append(envs, e[1])
			continue
		}
		if name := m[1:]; len(name) > 1 && !strings.Contains(name, "@") && !slices.Contains(neverAllowed, name) {
			cmds = append(cmds, name)
		}
	}
	slices.Sort(cmds)
	slices.Sort(envs)
	quoted := make([]string, 0, len(envs))
	for _, e := range slices.Compact(envs) {
		quoted = append(quoted, regexp.QuoteMeta(e))
	}
	return `\\(` + strings.Join(slices.Compact(cmds), "|") + `)|\\[A-Za-z]|\\(begin|end) *\{(` + strings.Join(quoted, "|") + `)\}`
}

// LaTeXNameCheck is the name check as a POSIX shell command on file with
// the allowed pattern: it prints the names the document must lose, and
// nothing for a document that may be compiled.
func LaTeXNameCheck(allowed, file string) string {
	return "grep -aoE '" + LaTeXNames + "' " + file + " | grep -avxE '" + allowed + "'"
}

// LaTeXNameCheckPowerShell is the name check in PowerShell: the same
// patterns, case-sensitive, through .NET's regular expressions.
func LaTeXNameCheckPowerShell(allowed, file string) string {
	return "(Select-String -CaseSensitive -AllMatches -Pattern '" + LaTeXNames + "' " + file + ").Matches.Value | " +
		"Where-Object { $_ -cnotmatch '^(" + allowed + ")$' }"
}
