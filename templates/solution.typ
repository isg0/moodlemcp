// moodlemcp solution template (Typst).
// Compile: typst compile solution.typ
// Fill in the fields below, replace the example after "Solutions" with the
// real solution, and keep the rest. No package is imported: the file
// compiles offline with Typst alone.

#let course = "Analysis I" // the course name as Moodle shows it
#let sheet = "Übungsblatt 3" // the sheet's name or number
#let author = "" // empty unless the user gives a name
#let lang = "de" // the sheet's language: "de", "en", ...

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

// One exercise of the sheet, quoted title included: = Aufgabe 1 (Title).
#let exercise(title) = heading(level: 1, title)
// One subtask: (a), (b), ...
#let task(label) = heading(level: 2, label)
// Where the method comes from, as a footnote:
// #source[Method from: Skript.pdf, Section 2.3, p. 14]
#let source(body) = footnote(body)
// An open assumption, set apart from the solution.
#let assumption(body) = block(inset: (left: 8pt), stroke: (left: 1.5pt + luma(150)))[_Assumption:_ #body]
// A check of the result (units, plausibility, a numeric test).
#let verify(body) = block(inset: (left: 8pt), stroke: (left: 1.5pt + luma(200)))[_Check:_ #body]
// The final result of a subtask, boxed.
#let result(body) = block(stroke: 0.6pt, inset: 6pt, radius: 2pt, body)

#align(center)[
  #text(16pt, weight: "bold")[#course] \
  #text(13pt)[#sheet] \
  #if author != "" [#author \ ]
  #datetime.today().display("[year]-[month]-[day]")
]

// Solutions. Everything below is an example: replace it.

#exercise[Aufgabe 1 (Grenzwert einer Folge)]

#task[(a)]
Zu zeigen ist $lim_(n -> oo) (1 + 1/n)^n = e$. Für alle $n >= 1$ gilt nach dem
binomischen Lehrsatz#source[Methode aus: Skript.pdf, Abschnitt 2.3, S. 14]
$ (1 + 1/n)^n = sum_(k=0)^n binom(n, k) 1/n^k <= sum_(k=0)^n 1/k! < e. $

#result[Die Folge ist monoton wachsend und durch $e$ beschränkt, also konvergent.]

#task[(b)]
#assumption[Die Folge $(a_n)$ ist reell; die Aufgabe sagt nichts anderes.]
Numerische Prüfung der ersten Glieder:

```python
# Näherungen für (1 + 1/n)^n, Größe der Abweichung von e
import math
for n in (1, 10, 100, 1000):
    print(n, (1 + 1 / n) ** n, math.e - (1 + 1 / n) ** n)
```

#verify[Für $n = 1000$ ist die Abweichung kleiner als $0.002$; das passt zu (a).]
