// moodlemcp exercise sheet template (Typst).
// Compile with solutions:    typst compile sheet.typ sheet-solutions.pdf
// Compile without solutions: typst compile --input solutions=false sheet.typ sheet.pdf
// Without solutions but with the hint page: add --input hints=true
// Fill in the fields below, replace the example in the four parts (tasks,
// hints, worked solutions, appendix) with the real ones, and keep the rest.
// No package is imported: the file compiles offline with Typst alone.
//
// Order: the tasks; then the hint ladders on their own page, so a learner
// can try before reading on; then the worked solutions on a new page; then
// the check scripts and their executed output. Numbers shown in checkpoints
// and answers are copied from that output, never retyped. A compact
// solution uses #solution and #verification and leaves out hints,
// mistakes and rubric.

#let course = "Analysis I" // the course name as Moodle shows it
#let sheet = "Übungsblatt 4 (Übung zur Klausur)" // the sheet's title
#let lang = "de" // the course's language: "de", "en", ...
// Solutions are shown unless the input says otherwise (or set false here).
#let show-solutions = sys.inputs.at("solutions", default: "true") != "false"
// Hints are shown with the solutions, or alone with --input hints=true.
#let show-hints = sys.inputs.at("hints", default: if show-solutions { "true" } else { "false" }) != "false"

// Labels in the course's language (German, else English).
#let L = if lang == "de" {
  (with: "mit Lösungen", hints: "Hinweise", hint: "Hinweis", try: "Erst selbst versuchen: jeder Hinweis verrät etwas mehr.",
   solutions: "Ausführliche Lösungen", solution: "Lösung", step: "Schritt", checkpoint: "Zwischenergebnis",
   answer: "Ergebnis", verification: "Prüfung", mistakes: "Typische Fehler", alternative: "Anderer Weg",
   rubric: "Bewertung", criterion: "Kriterium", points: "P.", minutes: "min", total: "Summe",
   appendix: "Anhang: Prüfskripte")
} else {
  (with: "with solutions", hints: "Hints", hint: "Hint", try: "Try it yourself first: each hint gives away a little more.",
   solutions: "Worked solutions", solution: "Solution", step: "Step", checkpoint: "Checkpoint",
   answer: "Final answer", verification: "Verification", mistakes: "Common mistakes", alternative: "Another way",
   rubric: "Rubric", criterion: "Criterion", points: "pts", minutes: "min", total: "Total",
   appendix: "Appendix: check scripts")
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

// One task: #exercise("Aufgabe 1 (Title)", points: 6, minutes: 15)[statement]
#let exercise(title, points: none, minutes: none, body) = {
  let meta = ()
  if points != none { meta.push([#points #L.points]) }
  if minutes != none { meta.push([ca. #minutes #L.minutes]) }
  heading(level: 2)[#title #h(1fr) #text(weight: "regular", size: 10pt, meta.join[, ])]
  body
}
// One subtask, its points in the text: #task[(a)][statement (2 P.)]
#let task(label, body) = block(below: 0.8em)[*#label* #body]
// Where the course teaches the method, as a footnote.
#let source(body) = footnote(body)

// The parts after the tasks: each shown or hidden by the switches.
#let hints-part(body) = if show-hints [#pagebreak(weak: true) #heading(level: 1, L.hints) _#L.try _ #body]
#let solutions-part(body) = if show-solutions [#pagebreak(weak: true) #heading(level: 1, L.solutions) #body]
#let appendix(body) = if show-solutions [#pagebreak(weak: true) #heading(level: 1, L.appendix) #body]

// The hint ladder of one task, from a nudge to the method:
// #hints[Aufgabe 1][nudge][idea][method]
#let hints(title, ..levels) = {
  heading(level: 3, title)
  for (i, h) in levels.pos().enumerate() [
    #block(below: 0.6em)[*#L.hint #(i + 1).* #h]
  ]
}
// The worked solution of one task or subtask; the steps count from 1 again.
#let worked(title) = { step-no.update(0); heading(level: 2, title) }
// One step: what is done and why (the method, cited with #source).
#let step(title, body) = {
  step-no.step()
  block(above: 1em, below: 0.6em)[*#L.step #context step-no.display(): #title* \ #body]
}
// The intermediate result of a step, for the learner to compare with.
#let checkpoint(body) = block(inset: (left: 8pt, y: 4pt), stroke: (left: 2pt + rgb("#4a6fa5")))[
  #text(9pt, weight: "bold")[#L.checkpoint:] #body]
// The final answer, boxed.
#let answer(body) = block(stroke: 1pt, inset: 8pt, radius: 2pt, width: 100%)[*#L.answer:* #body]
// A short solution (compact style); hidden when solutions are off.
#let solution(body) = if show-solutions {
  block(width: 100%, inset: 8pt, fill: rgb("#eef5ee"), stroke: (left: 2pt + rgb("#4a8a4a")))[*#L.solution.* #body]
}
// How the task was verified (method, tool and version, command, output, status); shown with the solutions.
#let verification(body) = if show-solutions {
  block(width: 100%, inset: 6pt, stroke: 0.5pt + luma(170))[#text(9pt)[*#L.verification:* #body]]
}
// Common mistakes and how to spot them.
#let mistakes(body) = block(inset: (left: 8pt), stroke: (left: 2pt + rgb("#b5523b")))[*#L.mistakes* #body]
// Another method the course teaches, in brief.
#let alternative(body) = block(inset: (left: 8pt), stroke: (left: 1.5pt + luma(200)))[*#L.alternative:* #body]
// Points per step for grading one's own attempt; they must add up to the
// task's points (to 0.001, as decimals are floats), else the document does
// not compile:
// #rubric(points: 6, ([Ansatz], 1), ([Grenzwert], 1.5), ...)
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
  #if show-solutions [_#L.with _]
]

// Everything below is an example: replace it.

#exercise("Aufgabe 1 (Grenzwerte)", points: 6, minutes: 15)[
  Bestimmen Sie die Grenzwerte.#source[Methode: Skript.pdf, Abschnitt 2.3, S. 14]

  #task[(a)][$lim_(n -> oo) (3n^2 + 1) / (n^2 - n)$ #h(1fr) (3 P.)]
  #task[(b)][$lim_(n -> oo) (1 + 2/n)^n$ #h(1fr) (3 P.)]
]

#exercise("Aufgabe 2 (Programmieren)", points: 4, minutes: 10)[
  Schreiben Sie eine Funktion `mittel(xs)`, die das arithmetische Mittel einer nicht leeren Liste liefert.
]

#hints-part[
  #hints[Aufgabe 1][
    Welcher Term wächst in Zähler und Nenner am schnellsten?
  ][
    (a): durch die höchste Potenz kürzen; (b): an die Folge $(1 + x/n)^n$ aus der Vorlesung denken.
  ][
    Grenzwertsätze und $(1 + x/n)^n -> e^x$ (Skript.pdf, Abschnitt 2.3, S. 14).
  ]
  #hints[Aufgabe 2][Was ist das Mittel als Formel?][Summe und Größe der Liste: `sum` und `len`.]
]

#solutions-part[
  #worked[Aufgabe 1 (a)]
  #step[Kürzen][
    Zähler und Nenner durch die höchste Potenz $n^2$ teilen#source[Methode aus: Skript.pdf, Abschnitt 2.3, S. 14].
    #checkpoint[$(3 + 1/n^2) / (1 - 1/n)$]
  ]
  #step[Grenzwertsätze][$1/n^2 -> 0$ und $1/n -> 0$; Quotient der Grenzwerte, da der Nenner gegen $1 != 0$ geht.]
  #answer[$3$]

  #worked[Aufgabe 1 (b)]
  #step[Bekannte Folge erkennen][Mit $x = 2$ ist das die Folge $(1 + x/n)^n$ mit Grenzwert $e^x$.]
  #answer[$e^2 approx 7.389056$]
  #verification[SymPy 1.14 und numerisch bei $n = 10^6$: `python3 check.py` → `(a): 3`, `(b): exp(2)`,
    `e^2 = 7.389056` (Anhang); status: verified.]
  #mistakes[
    - In (a) nur durch $n$ gekürzt: dann bleibt $n$ im Zähler stehen. Zeichen: der Ausdruck scheint zu divergieren.
    - In (b) $1^oo = 1$ gefolgert: der Ausdruck ist ein unbestimmter Ausdruck.
  ]
  #rubric(points: 6, ([(a) durch $n^2$ gekürzt], 1.5), ([(a) Grenzwertsätze begründet, Ergebnis $3$], 1.5),
    ([(b) Folge $(1 + x/n)^n$ mit $x = 2$ erkannt], 1.5), ([(b) Ergebnis $e^2$], 1.5))

  #worked[Aufgabe 2]
  #solution[
    ```python
    def mittel(xs):
        # Größe der Liste ist > 0 nach Aufgabe
        return sum(xs) / len(xs)
    ```
  ]
  #verification[`python3 test_mittel.py` → `3 tests OK` (Anhang); status: verified.]
  #rubric(points: 4, ([Summe der Elemente], 1.5), ([Division durch die Größe], 1.5), ([läuft für eine Liste mit einem Element], 1))
]

#appendix[
  ```python
  # check.py: Aufgabe 1, Grenzwerte; zweite Prüfung numerisch bei großem n
  from sympy import exp, limit, oo, symbols

  n = symbols("n", positive=True)
  print("(a):", limit((3 * n**2 + 1) / (n**2 - n), n, oo))
  print("(b):", limit((1 + 2 / n) ** n, n, oo))
  print(f"e^2 = {float(exp(2)):.6f}")
  k = 10**6
  print(f"(a) bei n = 10^6: {(3 * k**2 + 1) / (k**2 - k):.6f}")
  print(f"(b) bei n = 10^6: {(1 + 2 / k) ** k:.6f}")
  ```
  ```text
  (a): 3
  (b): exp(2)
  e^2 = 7.389056
  (a) bei n = 10^6: 3.000003
  (b) bei n = 10^6: 7.389041
  ```
  ```python
  # test_mittel.py: Referenzlösung und Tests zu Aufgabe 2 (Größe der Liste > 0)
  from fractions import Fraction

  def mittel(xs):
      return sum(xs) / len(xs)

  assert mittel([1, 2, 3]) == 2
  assert mittel([Fraction(1, 3), Fraction(2, 3)]) == Fraction(1, 2)
  assert mittel([5]) == 5
  print("3 tests OK")
  ```
  ```text
  3 tests OK
  ```
]
