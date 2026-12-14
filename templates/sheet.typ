// moodlemcp exercise sheet template (Typst).
// Compile with solutions:    typst compile sheet.typ sheet-solutions.pdf
// Compile without solutions: typst compile --input solutions=false sheet.typ sheet.pdf
// Fill in the fields below, replace the example after "Exercises" with the
// real tasks, and keep the rest. No package is imported: the file compiles
// offline with Typst alone.

#let course = "Analysis I" // the course name as Moodle shows it
#let sheet = "Übungsblatt 4 (Übung zur Klausur)" // the sheet's title
#let lang = "de" // the course's language: "de", "en", ...
// Solutions are shown unless the input says otherwise (or set false here).
#let show-solutions = sys.inputs.at("solutions", default: "true") != "false"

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

// One task: #exercise("Aufgabe 1 (Title)", points: 6, minutes: 15)[statement]
#let exercise(title, points: none, minutes: none, body) = {
  let meta = ()
  if points != none { meta.push([#points P.]) }
  if minutes != none { meta.push([ca. #minutes min]) }
  heading(level: 1)[#title #h(1fr) #text(weight: "regular", size: 10pt, meta.join[, ])]
  body
}
// One subtask, its points in the text: #task[(a)][statement (2 P.)]
#let task(label, body) = block(below: 0.8em)[*#label* #body]
// Where the course teaches the method, as a footnote.
#let source(body) = footnote(body)
// The solution of a task or subtask; hidden when solutions are off.
#let solution(body) = if show-solutions {
  block(width: 100%, inset: 8pt, fill: rgb("#eef5ee"), stroke: (left: 2pt + rgb("#4a8a4a")))[*Lösung / Solution.* #body]
}
// How the task was verified (method, command, result, status); shown with the solutions.
#let verification(body) = if show-solutions {
  block(width: 100%, inset: 6pt, stroke: 0.5pt + luma(170))[#text(9pt)[*Verification:* #body]]
}

#align(center)[
  #text(16pt, weight: "bold")[#course] \
  #text(13pt)[#sheet] \
  #if show-solutions [_mit Lösungen / with solutions_]
]

// Exercises. Everything below is an example: replace it.

#exercise("Aufgabe 1 (Grenzwerte)", points: 6, minutes: 15)[
  Bestimmen Sie die Grenzwerte.#source[Methode: Skript.pdf, Abschnitt 2.3, S. 14]

  #task[(a)][$lim_(n -> oo) (3n^2 + 1) / (n^2 - n)$ #h(1fr) (3 P.)]
  #solution[Kürzen durch $n^2$: $(3 + 1/n^2) / (1 - 1/n) -> 3$.]

  #task[(b)][$lim_(n -> oo) (1 + 2/n)^n$ #h(1fr) (3 P.)]
  #solution[Mit $(1 + x/n)^n -> e^x$ folgt der Grenzwert $e^2 approx 7.389$.]
  #verification[Python: `python3 check.py` → `7.389056`; status: verified.]
]

#exercise("Aufgabe 2 (Programmieren)", points: 4, minutes: 10)[
  Schreiben Sie eine Funktion `mittel(xs)`, die das arithmetische Mittel einer nicht leeren Liste liefert.
  #solution[
    ```python
    def mittel(xs):
        # Größe der Liste ist > 0 nach Aufgabe
        return sum(xs) / len(xs)
    ```
  ]
  #verification[`python3 -m unittest test_mittel` → 3 tests OK; status: verified.]
]
