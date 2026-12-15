// moodlemcp solution template (Typst): a worked solution for learning and comparing.
// Compile: typst compile solution.typ
// Fill in the fields below, replace the example in the three parts (hints,
// worked solutions, appendix) with the real ones, and keep the rest. No
// package is imported: the file compiles offline with Typst alone.
//
// Order: the hint ladder comes first (its own part), so a learner can try
// before reading on; the worked solutions start on a new page; the check
// scripts and their executed output close the document. Numbers shown in
// checkpoints and answers are copied from that output, never retyped.
// A compact solution leaves out the hints, mistakes and rubric.

#let course = "Analysis I" // the course name as Moodle shows it
#let sheet = "Übungsblatt 3" // the sheet's name or number
#let author = "" // empty unless the user gives a name
#let lang = "de" // the sheet's language: "de", "en", ...

// Labels in the sheet's language (German, else English).
#let L = if lang == "de" {
  (hints: "Hinweise", hint: "Hinweis", try: "Erst selbst versuchen: jeder Hinweis verrät etwas mehr.",
   solutions: "Ausführliche Lösungen", step: "Schritt", checkpoint: "Zwischenergebnis", answer: "Ergebnis",
   verification: "Prüfung", mistakes: "Typische Fehler", alternative: "Anderer Weg", rubric: "Bewertung",
   criterion: "Kriterium", points: "P.", total: "Summe", assumption: "Annahme", appendix: "Anhang: Prüfskripte")
} else {
  (hints: "Hints", hint: "Hint", try: "Try it yourself first: each hint gives away a little more.",
   solutions: "Worked solutions", step: "Step", checkpoint: "Checkpoint", answer: "Final answer",
   verification: "Verification", mistakes: "Common mistakes", alternative: "Another way", rubric: "Rubric",
   criterion: "Criterion", points: "pts", total: "Total", assumption: "Assumption", appendix: "Appendix: check scripts")
}

#set document(title: course + " – " + sheet)
#set text(lang: lang, size: 11pt)
#set page(
  paper: "a4",
  margin: 2.5cm,
  numbering: "1 / 1",
  header: context if counter(page).get().first() > 1 [
    #set text(9pt)
    #course #h(1fr) #sheet
  ],
)
#set par(justify: true)
#set heading(numbering: none)
#show raw.where(block: true): block.with(fill: luma(245), inset: 8pt, radius: 3pt, width: 100%)

#let step-no = counter("step")

// The three parts: hints first, worked solutions on a new page, appendix.
#let hints-part(body) = [#heading(level: 1, L.hints) _#L.try _ #body]
#let solutions-part(body) = [#pagebreak(weak: true) #heading(level: 1, L.solutions) #body]
#let appendix(body) = [#pagebreak(weak: true) #heading(level: 1, L.appendix) #body]

// The hint ladder of one exercise, from a nudge to the method:
// #hints[Aufgabe 1][nudge][idea][method]
#let hints(title, ..levels) = {
  heading(level: 3, title)
  for (i, h) in levels.pos().enumerate() [
    #block(below: 0.6em)[*#L.hint #(i + 1).* #h]
  ]
}
// One exercise of the sheet, quoted title included: Aufgabe 1 (Title).
#let exercise(title) = heading(level: 2, title)
// One subtask: (a), (b), ...; the steps count from 1 again.
#let task(label) = { step-no.update(0); heading(level: 3, label) }
// One step: what is done and why (the method, cited with #source).
#let step(title, body) = {
  step-no.step()
  block(above: 1em, below: 0.6em)[*#L.step #context step-no.display(): #title* \ #body]
}
// The intermediate result of a step, for the learner to compare with.
#let checkpoint(body) = block(inset: (left: 8pt, y: 4pt), stroke: (left: 2pt + rgb("#4a6fa5")))[
  #text(9pt, weight: "bold")[#L.checkpoint:] #body]
// Where the method comes from, as a footnote:
// #source[Method from: Skript.pdf, Section 2.3, p. 14]
#let source(body) = footnote(body)
// An open assumption, set apart from the solution.
#let assumption(body) = block(inset: (left: 8pt), stroke: (left: 1.5pt + luma(150)))[_#L.assumption:_ #body]
// The final answer of a subtask, boxed.
#let answer(body) = block(stroke: 1pt, inset: 8pt, radius: 2pt, width: 100%)[*#L.answer:* #body]
// How the result was checked: method, tool and version, command, output, status.
#let verification(body) = block(width: 100%, inset: 6pt, stroke: 0.5pt + luma(170))[
  #text(9pt)[*#L.verification:* #body]]
// Common mistakes and how to spot them.
#let mistakes(body) = block(inset: (left: 8pt), stroke: (left: 2pt + rgb("#b5523b")))[*#L.mistakes* #body]
// Another method the course teaches, in brief.
#let alternative(body) = block(inset: (left: 8pt), stroke: (left: 1.5pt + luma(200)))[*#L.alternative:* #body]
// Points per step for grading one's own attempt; they must add up to the
// task's points (to 0.001, as decimals are floats), else the document does
// not compile:
// #rubric(points: 4, ([Ansatz], 1), ([Randterm], 1.5), ...)
#let rubric(points: none, ..rows) = {
  let sum = rows.pos().map(r => r.at(1)).sum(default: 0)
  assert(calc.abs(sum - points) < 0.001, message: "rubric: the points of the steps do not add up to the task's points")
  block(above: 0.8em)[*#L.rubric*]
  table(
    columns: (1fr, auto),
    stroke: 0.4pt + luma(160),
    table.header([*#L.criterion*], [*#L.points*]),
    ..rows.pos().map(r => (r.at(0), [#r.at(1)])).flatten(),
    [*#L.total*], [*#points*],
  )
}

#align(center)[
  #text(16pt, weight: "bold")[#course] \
  #text(13pt)[#sheet] \
  #if author != "" [#author \ ]
  #datetime.today().display("[year]-[month]-[day]")
]

// Everything below is an example: replace it.

#hints-part[
  #hints[Aufgabe 1 (Partielle Integration)][
    Der Integrand ist ein Produkt aus einem Polynom und einer Funktion, deren Stammfunktion man kennt.
  ][
    Welche Regel macht aus $integral u v' dif x$ ein Integral, in dem der Faktor $x$ verschwindet?
  ][
    Partielle Integration mit $u = x$ und $v' = e^x$ (Skript.pdf, Satz 5.4).
  ]
]

#solutions-part[
  #exercise[Aufgabe 1 (Partielle Integration)]
  #task[(a) Berechnen Sie $I = integral_0^1 x e^x dif x$. (4 P.)]

  #step[Methode wählen][
    Der Faktor $x$ wird beim Ableiten konstant, $e^x$ bleibt beim Integrieren gleich: also partielle
    Integration#source[Methode aus: Skript.pdf, Satz 5.4, S. 61] mit $u = x$, $v' = e^x$, also
    $u' = 1$, $v = e^x$.
    #checkpoint[$I = [x e^x]_0^1 - integral_0^1 e^x dif x$]
  ]
  #step[Randterm][
    Obere minus untere Grenze einsetzen: $1 dot e^1 - 0 dot e^0$.
    #checkpoint[$[x e^x]_0^1 = e$]
  ]
  #step[Restintegral][
    Eine Stammfunktion von $e^x$ ist $e^x$, also $e^1 - e^0$.
    #checkpoint[$integral_0^1 e^x dif x = e - 1$]
  ]
  #answer[$I = e - (e - 1) = 1$]
  #verification[SymPy 1.14 und Simpson-Regel (Python-Standardbibliothek): `python3 check.py` →
    `Integral: 1`, `Simpson: 1.000000` (Anhang); status: verified.]
  #mistakes[
    - $u$ und $v'$ vertauscht: das neue Integral $integral x^2 / 2 dot e^x dif x$ ist schwerer. Zeichen: der Grad des Polynoms steigt.
    - Vorzeichen vor dem Restintegral vergessen: dann kommt $2e - 1$ heraus statt $1$.
  ]
  #alternative[Ansatz $F(x) = (a x + b) e^x$, ableiten und Koeffizienten vergleichen: $F(x) = (x - 1) e^x$.]
  #rubric(points: 4, ([Partielle Integration mit $u = x$, $v' = e^x$ angesetzt], 1),
    ([Randterm $e$], 1), ([Restintegral $e - 1$], 1), ([Ergebnis $1$ mit Begründung], 1))
]

#appendix[
  ```python
  # check.py: Aufgabe 1, Größe des Integrals von x*e^x auf [0, 1]
  from sympy import exp, integrate, symbols

  x = symbols("x")
  print("Stammfunktion:", integrate(x * exp(x), x))
  print("Randterm:", (x * exp(x)).subs(x, 1) - (x * exp(x)).subs(x, 0))
  print("Restintegral:", integrate(exp(x), (x, 0, 1)))
  print("Integral:", integrate(x * exp(x), (x, 0, 1)))

  # Zweite, unabhängige Prüfung: Simpson-Regel mit 1000 Teilintervallen
  import math
  n, h = 1000, 1 / 1000
  f = lambda t: t * math.exp(t)
  s = f(0) + f(1) + sum((4 if k % 2 else 2) * f(k * h) for k in range(1, n))
  print(f"Simpson: {s * h / 3:.6f}")
  ```
  ```text
  Stammfunktion: (x - 1)*exp(x)
  Randterm: E
  Restintegral: -1 + E
  Integral: 1
  Simpson: 1.000000
  ```
]
