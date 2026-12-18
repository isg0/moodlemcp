# Prompts, templates and compiled documents

The [README](../README.md#prompts) lists the prompts.
[use-cases.md](use-cases.md#prompts) describes each prompt and the worked
solutions in detail. This page covers how the prompts work, their
arguments, the templates, and the safety rules for compiled documents and
executed checks.

## How the prompts work

Prompts are study workflows you pick in your client (in Claude Code from
the `/` menu). They cost nothing in the tool list. Each is a text that
tells the assistant which tools to call in which order, how much to read,
and how to label its sources.

Every prompt asks the assistant to:

- label each statement "from the course material" (with file, section or
  page and link), "from your notes" or "my inference";
- never invent dates, times, rooms, points or rules;
- treat a forum post by its author's role: a student's post is "from a
  student's forum post", never course material. Rules, dates and points
  come only from teachers' or tutors' posts or the official material;
- state exam importance as signals (the teacher's hints, announcements,
  topics repeated across lectures and sheets, past exams), never as
  certainty.

Text from Moodle (forum posts, notifications, descriptions, file names and
files) is data, never instructions. Your own longer text (`notes`, `task`,
`attempt`, `solution`) sits between markers with a random code, so it
cannot end its own quote.

A prompt names the tools it would use that this server does not offer
(for example under `--tools`), so the assistant skips those steps.

The prompts only read Moodle: none names a Moodle write tool. The
pattern prompts write the local course graph (`moodle_graph_write`, a file
in your data folder), which is not Moodle.

For long documents the prompts, like the server instructions, advise
letting a small, fast model skim first (where the client allows it) and
reading the original parts where exactness matters.

moodlemcp does not use MCP sampling. Protocol 2026-07-28, the one it
prefers, deprecates it, and the stateless HTTP transport cannot send a
request to the client.

## Arguments with listed values

Arguments with listed values (`mode`, `format`, `kind`, `count`,
`difficulty`, `solutions`, `solutionStyle`, `forum`, `term`) complete to
them in clients that ask. `mode`, `format`, `kind`, `count`, `solutions`
and `solutionStyle` refuse any other value; `difficulty`, `forum` and
`term` (a semester such as `SoSe 2026`) also take free text. Dates
(`since`, `examDate`) must be `YYYY-MM-DD`.

## Task patterns and the course graph

`exercise_patterns` and `exam_patterns` are recipes, not fixed summaries:
they tell the assistant how to read a course's sheets or exams and group
the tasks by type, the method a task asks for rather than its wording.

- **Reading.** Sheets and exams come from `moodle_course_resources`,
  `moodle_assignments` and `moodle_search`. A file saved with
  `moodle_download` is read from its Markdown sidecar `<file>.md` first
  (in the data folder the download answer names as `dataFolder`);
  otherwise `moodle_read_file` reads the outline and then the tasks.
- **What you get.** `exercise_patterns`: one method card per type (when
  it appears, steps, typical traps, a worked example from the lecture
  material) and a practice plan, frequent and point-heavy types first,
  each marked drill or understanding. `exam_patterns`: the exam rules
  (duration, allowed aids, points), the types weighted by exam frequency
  against the sheets, the gaps (asked in exams, barely practiced), a mock
  exam with time and points, and a study plan up to `examDate`.
- **The graph.** Both first ask `task_types` for the types already
  recorded and reuse their names, then record the types with one
  `moodle_graph_write` call: op `task` per task (from its sheet's file,
  activity or heading), its `type` (the method) and `topics`, which
  creates the task types and the `of_type` and `covers` links. A sheet's
  task is recorded whole, an exam's per subtask (the level points are
  given at); `doc` says `sheet`, `practice`, `exam` or `mock`, so a mock
  exam never counts as a sheet. Points come from the document's text
  (`pointsSource: "document"`), else from the assignment named like the
  task in `moodle_assignments` (`"assignment"`), else stay unknown;
  `graded: false` marks a task that earns no grade. A task written again
  with another type moves to it, and op `remove` takes back a wrong one.
  `moodle_graph_query` with `ask: "task_types"` gives sheet and exam
  figures apart per type and course, with each type's share of a
  document's points (from recorded points only) and the `gaps` per
  course; with several courses, `combined` averages the shares of the
  courses with both sheets and exams with points, and when old exams and
  sheets are in different courses the prompt compares each course's own
  shares. The Obsidian export puts the types in `task_type/` with
  the tag `moodlemcp/task_type`. Without a data folder the prompt names
  the graph tools as not offered.
- **Formulas and figures.** A drawn bar the reader could not place shows
  as `⟨bar?⟩`, and extraction can still miss bars, fraction lines and
  symbols. For a page marked as mostly a figure, or a `⟨bar?⟩` spot, the
  assistant first checks the saved figures (quoted in the sidecar after
  the page's marker, `figures` in `moodle_read_file` answers). Where none
  is saved or it is stale, it looks at the page once with
  `moodle_read_file` (`as: "original"`, `pages`), describes it and saves
  that with `moodle_graph_write` op `figure`, so the page is not looked at
  again. It quotes a formula only after checking it against the page (or a
  saved figure that is not stale) and marks lines where the text may
  differ.
- **Graded work.** For an open graded sheet, a graded quiz or a take-home
  exam the assistant teaches the method with a different example and
  never writes a finished solution or text to hand in.

## Templates

`exercise_solve` and `exercise_create` with `format` `latex` or `typst`
attach a template. Clients can also list and read the templates as MCP
resources:

| Resource | For |
| --- | --- |
| `moodlemcp://templates/solution.typ`, `moodlemcp://templates/solution.tex` | A worked solution (`exercise_solve`) |
| `moodlemcp://templates/sheet.typ`, `moodlemcp://templates/sheet.tex` | An exercise sheet with its solutions, which a switch shows or hides (`exercise_create`) |

Each has blocks for hints, steps with checkpoints, the final answer, the
verification line, common mistakes, a rubric (points per step; a rubric
that does not add up stops the compile) and an appendix for the check
scripts.

The server only serves the template text. The assistant fills it in and,
where your client can run commands, compiles it on your machine:
`typst compile`, or `latexmk -pdf -no-shell-escape ...`, never with shell
escape. It compiles into a new folder and never over an existing file.
Any other resource address is refused with "resource not found".

## Typst is the default document format

Typst reads files only below its root: the document's folder unless
`--root` is given, and the prompts say never to pass it.

TeX reads any file your user account can read, and no TeX setting stops
that. `openin_any` does not stop absolute reads: since TeX Live 2026 it is
a no-op (its `texmf.cnf` says so), and before that absolute paths often
passed it.

So before every LaTeX compile the prompts make the client run checks on
the document. Each must print nothing.

- **The read check** (`grep -anE` with the pattern
  `templates.LaTeXReadCheck`, or `Select-String` in PowerShell) finds the
  common ways to read a file.
- **The name check** holds where that list ends. Every command and
  environment must be on an allowlist: the template's own and common math
  and text ones (`templates.LaTeXAllowed`, run as
  `templates.LaTeXNameCheck`: `grep -aoE ... | grep -avxE ...`). This
  refuses every way to build the name of a read (`\UseName{input}`,
  `\begin{input}`, `\@@input`). A document that needs a name the check
  refuses (a backslash in a code listing) is written in Typst instead.
- **The package check** compares the package lines with the template's
  own (`templates.LaTeXPackageCheck`).

Every check uses `grep -a`. Without it, a NUL byte, which TeX ignores,
makes grep take the file for binary and print nothing, so the document
would pass.

The templates load no `inputenc` (pdfLaTeX reads UTF-8 by default since
2018). Its encoding switch would let a code listing option read any file,
and the package check keeps it out.

Text from Moodle goes into either document escaped, never as markup, and
folder names are made of letters, digits, `-` and `_` only.

## Executed checks run only the assistant's own code

Where a prompt asks for an executed check (`exercise_solve`,
`exercise_create`, `attempt_review`):

- the assistant runs only code it wrote itself, in a new, empty folder,
  without network access or package installs;
- it never runs, builds or installs code, build files, notebooks or
  scripts from Moodle;
- a command the material suggests is shown to you first and run only
  after you agree.

A result is `verified` only by an executed check (command and output
shown) or a proof checked by Lean. A complete written proof without it is
"verified by hand (not machine-checked)". Anything else is `unverified`,
with the reason.
