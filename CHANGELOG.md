# Changelog

All notable changes to moodlemcp are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.1.0] - 2026-12-31

### Added

- `moodle_save_submission_files` puts files from the data folder into
  your submission of an assignment. The preview shows the files the
  submission will hold and names any that are replaced or leave; saved
  files and online text stay. It checks the assignment's limits first,
  because Moodle drops files over them without saying so. It needs writes
  allowed and a data folder.
- `moodle_choices` lists choices and group choices (tutorial groups) with
  their free places and your answer, and `moodle_choose` picks an option
  or joins a group after a preview.
- `moodle_entries` reads the entries of a glossary and the pages of a
  wiki, and `moodle_search` finds them too (kind `entry`). Until now only
  their names and descriptions were found.
- `moodle_quiz_review` goes through a finished quiz attempt question by
  question: your answer, whether it was right, the marks, and the feedback
  and right answer, as far as the quiz shows them.
- moodlemcp notices when an update of the site changes its web service.
  When a function is gone, or a field moodlemcp reads is no longer sent or
  has another type, the tools that need it say so in `drift`, and
  `moodlemcp check` and `moodle_list_functions` name the update and all it
  changed. For this moodlemcp now keeps a small file next to the config
  file, `config.drift.json`, with the site's address and versions and the
  names and types of fields, never their contents.
- `moodlemcp check --releases` compares the site's Moodle with the newest
  releases. Only this flag asks GitHub.

## [1.0.7] - 2026-12-29

### Security

- A token could be sent to another Moodle site. 1.0.6 saved the site of
  every start in the config file, over a `site` that was there. With two
  sites under one account, a client that passes only `MOODLE_TOKEN`, or a
  token file without a site line, then sent its token to the site another
  client had used last. Now moodlemcp never changes `site` in the config
  file: it keeps the last site in a file of its own (`config.last-site`),
  and sends only tokens stored for a site there. A client that brings a
  token without a site gets "no Moodle site" until `MOODLE_URL` or `site`
  in the config file names it. `login` and `token set` follow the same
  rule; in 1.0.5 they added a missing `site` to the config file, which
  such a client then used.
- The config file's `tokenFile`, when it names no site, is used only for
  the config file's `site`. Before, a run with another `MOODLE_URL` and no
  token of its own sent it there. This was so in 1.0.5 too.

If you use more than one Moodle site and ran 1.0.6, check `site` in the
config file. If a client passed a token without a site, reset that token
in Moodle (Preferences, Security keys).

### Changed

- `login` and `token set` for another site than the config file's `site`
  no longer replace it; they say that it stays.

## [1.0.6] - 2026-12-29

### Added

- Several logins side by side: `--account NAME`, `MOODLEMCP_ACCOUNT` or
  the plugin's Account setting (lowercase letters, digits, `-` and `_`)
  gives a login its own config file, default
  token file and keyring entries (service `moodlemcp/NAME`), for a second
  account on the same Moodle or another Moodle. `moodle_login` signs in
  the server's own account, and the server instructions and the
  `moodle_login` answers name it so the agent can tell the servers apart.
  The login guide explains the setup with each client's own add command.

### Changed

- The server, serving over stdio, saves the site and the data folder (as
  an absolute path) it started with in the account's config file, without
  a sign-in. A site is saved only once it answered like a Moodle (its
  public app configuration came back and names the same host), so a
  typing error is never saved; the start asks in the background. A site
  the agent passes to `moodle_login` is saved only after the sign-in
  worked, since text in Moodle content could steer the agent. A saved
  value that differs is replaced, so the file holds the value set last;
  settings still come first. A start whose settings arrive empty keeps
  working.
- A config file with a `tokenFile` keeps its site unless the token file
  names the new one, so a token never goes to another site.
- A data folder from the config file that is gone no longer stops the
  server: it warns and starts without the folder.
- `login` and `token set` replace a different site in the config file
  instead of keeping the first one; `token set` saves it only when it
  answered like a Moodle.

### Fixed

- A PDF whose time ran out during the first scan read as "the file is
  damaged", and one whose time ran out inside a page returned that page
  empty without marking the text partial. Now the first is a timeout and
  the second carries the timeout note.
- `moodle_login` on a site that turned the Moodle app off, or over a
  token file of another site, answered "Moodle could not be reached; try
  again later". It now answers `failed` with the real reason, so the
  agent does not ask the user to retry what cannot work.
- A PDF font with an empty glyph name table hid the names its embedded
  CFF font gives, so its letters could read as nothing.
- A root sign of pdflatex's large sizes (a root over a fraction) read
  as a ring operator, "∘", in PDFs without a text map. It now reads as
  "√".
- LaTeX's capital ß (`\MakeUppercase{Straße}` in the T1 encoding)
  read as nothing in PDFs without a text map, so "STRASSE" read
  "STRAE". It now reads "SS".
- A fraction in an exponent in running text (`$e^{\frac{n}{m}}$`) read
  as a power of a power, "e^{n}^{m}", or with a bar marker,
  "x^{1}^{⟨bar?⟩2}". It now reads "e^{n/m}".
- A root over a fraction in running text (`$\sqrt{\frac{a}{b}}$`) read
  as a subscript of the text before it, "y = _{√(a/b)}". It now reads
  "y = √(a/b)".
- PDFs written by cairo (`pdftocairo`, many plots and Linux programs)
  with Type 3 fonts read with a space after every letter, "D i j k s t
  r a", so a search never found their words. They now read "Dijkstra".
- Markdown files and outlines made before these fixes are made again by
  the next download or sync.

## [1.0.5] - 2026-12-19

### Added

- moodlemcp installs as a plugin in Codex and GitHub Copilot CLI (the
  Agent Plugins format: `plugin.json` and `mcp.json`, listed by the
  existing marketplace) and as a Gemini CLI extension
  (`gemini-extension.json`, with the site, token and data folder as
  optional settings). All run the same launcher, which downloads and
  checks the release binary; under Codex and Copilot it caches it in the
  plugin's data folder.
- `moodle_login` takes the site: a server started without one (Codex and
  Copilot plugins have no settings) answers `needs_site`, and "log me in to
  Moodle at <address>" signs in and saves the site.

### Changed

- Serving over stdio, the server starts without a site too; the tools and
  the start log say to sign in with the site's address.
- The README and the agent setup page lead with the plugin installs for
  Codex, Copilot CLI and Gemini CLI.

## [1.0.4] - 2026-12-19

### Fixed

- With the Claude Code plugin and an installed binary, signing in works
  both ways: a `moodlemcp://` link handler another moodlemcp registered
  stays as long as its program is there, since any moodlemcp hands the
  link to whichever login waits. Before, each binary rewrote the handler
  for itself, and `moodle_login` gave up where it could not.
- `moodle_login` says why the link cannot come back (for example a
  read-only applications directory) instead of blaming macOS, and a
  handler that cannot be written is named as such instead of "no
  applications directory".

### Added

- The README names the plugin's own binary as a manual sign-in fallback.

## [1.0.3] - 2026-12-19

### Added

- `moodle_login` signs in from the chat: it opens Moodle's sign-in page in
  the browser, single sign-on included, and takes the token from the link
  Moodle hands back, like `moodlemcp login --browser`. The token is stored
  as `login` stores it and used at once, without a restart. It never asks
  for a password, token or link in the chat; on macOS it names the
  terminal command instead. Over stdio only.
- With no site setting, moodlemcp takes the one site a stored login is for
  (a token file's site line, or the keyring entries on Linux and the BSDs)
  and saves it in the config file. Tokens for several sites are an error
  that lists them.

### Changed

- Serving over stdio, the server starts without a token: the tools say to
  sign in with `moodle_login` instead of the server failing to start.
- The plugin's two token settings are marked optional; the quick start and
  the setup prompt sign in with "log me in to Moodle".

## [1.0.2] - 2026-12-19

### Added

- The plugin has a **Data folder** setting (`MOODLEMCP_DATA_DIR`), so
  `moodle_download` and the course graph work in the plugin too. Empty, it
  takes `dataDir` from the config file.
- `moodlemcp login` and `moodlemcp token set` save the site in the config
  file when it names none, so later runs need no `--site` or `MOODLE_URL`.

### Changed

- Every plugin setting is optional, the site URL too: left empty, the
  plugin uses what moodlemcp is already set up with (the saved site and
  token, the config file), so after a `moodlemcp login` it needs no
  setting at all. Without a site anywhere, the error names the setting
  and `moodlemcp login --site URL`.

## [1.0.1] - 2026-12-19

The first public release. Version 1.0.0 was never published: its
release job stopped before the upload, and GitHub keeps the tag name of
a release attempt.

### Added

- An MCP server for your own Moodle through the Moodle web service, over
  stdio or HTTP, for Moodle 4.5 (LTS) and 5.3.
- Read tools for courses, contents, assignments, grades, deadlines,
  forums, notifications, quizzes, recordings and participants, each with
  `detail` (concise or full) and a term filter.
- Tools that answer common questions in one call: `moodle_overview`,
  `moodle_due`, `moodle_grade_summary`, `moodle_admission_progress`,
  `moodle_whats_new`, and for teachers `moodle_grading_queue`.
- `moodle_search` across your courses, and `moodle_read_file` for course
  files as text (PDF, Word, slides, spreadsheets and more).
- `moodle_download` saves course files into a data folder or a folder you
  approve; a file you changed is never overwritten.
- `moodle_download` writes the text of each PDF, pptx and docx it keeps
  as `<file>.md` beside it, with a `<!-- page N -->` marker per page, the
  outline as headings and a hint to fetch figure pages as PDF; it is
  rewritten only when the file changes, and `markdown: false` or
  `--no-markdown` turns it off.
- A course knowledge graph in SQLite (`moodle_graph_*`).
- MCP prompts for study work: exam rules and preparation, lecture
  preparation and review, exercise help, solutions and new exercises
  (Typst or LaTeX), attempt review, forum digest and week plan.
- Prompts `exercise_patterns` and `exam_patterns` group a course's tasks
  by method across sheets, exams and semesters: a method card per task
  type, a practice plan, the gaps between exams and sheets, a mock exam
  and a study plan up to the exam. Open graded work gets the method, never
  a finished solution.
- Task types in the course graph: `moodle_graph_write` adds task types
  and the tasks of a sheet or exam (`of_type` links, sheet → task → type
  → topic), `moodle_graph_query` with `ask: "task_types"` counts them per
  course, and the exports show them (Obsidian folder `task_type/`).
  A task has one type: writing it again with another type moves it.
  `op: "remove"` takes back a topic, task type or task the agent added,
  with its links, in the local file only. A task records its document
  (`doc`: sheet, exam, mock, practice), `graded` and `pointsSource`, and
  `task_types` answers sheet and exam figures apart (tasks, documents,
  points, share of a document's points) with `gaps`, so a mock exam no
  longer counts as a sheet and exam points no longer add to sheet points.
  Shares and gaps are per course, so courses on different point scales
  never pool their points; several courses are combined by averaging the
  shares of the courses with both sheets and exams with points
  (`averagedOver`, a note when there are none), so a course without
  exams no longer changes the comparison; a type of no averaged course
  has no combined shares (absent, not 0). Shares come from recorded
  points only: ungraded tasks and tasks of unknown points have none, and
  no task count stands in.
  The answer is concise by default (shares, counts and gaps per course);
  `detail: "full"` adds topics and examples with each task's
  `pointsSource`, which node answers show too. A task's id follows its
  file and label, not the heading it is anchored on: written on the file
  once and on a heading once, it is one task that moves to the new
  anchor, and copies older versions made are merged. Removing a node a
  sync derived says so instead of calling it read from Moodle.
  The pattern prompts reuse recorded type names, record sheets per task
  and exams per subtask, take points from assignments when a sheet has
  none, and check a formula's PDF page before quoting it.
- Writes (mark done, save and submit an assignment, forum post) are off
  by default, go through an allowlist and need your confirmation.
- `moodlemcp login` (password or single sign-on with `--browser`) and
  token storage in the system keyring or a token file.
- A Claude Code plugin whose launcher downloads a release from GitHub
  Releases and checks it, plus release binaries for Linux, macOS and
  Windows with `SHA256SUMS`. `SHA256SUMS` is signed with an SLH-DSA key
  (a post-quantum signature); the launcher checks the signature where
  minisign 2.0 or later is installed, and otherwise says why and checks
  `SHA256SUMS` alone, so the plugin installs without extra tools.
- `moodle_read_file` with `as: "original"` and `pages` (`"7"`, `"3-5"`,
  `"4,9,12-14"`, at most 10) sends only those pages of a PDF, as a new
  small PDF without links, forms, bookmarks, JavaScript or embedded
  files, so a client can show slides whose content is a diagram. It works
  for a PDF over 5 MB when the chosen pages fit into 5 MB, and the notes
  of a PDF name the pages with little text or mostly images.
- Saved figure descriptions: after the model looked at a page,
  `moodle_graph_write` op `figure` keeps its description of a figure or
  formula (file, page, kind, Markdown text of at most 8 KB) as a `figure`
  node, so later sessions reuse it instead of looking again. Writing the
  same file, page and kind again replaces it (`replaced: true`); when the
  file changes, the figure is marked stale, never deleted.
  `moodle_read_file` answers carry the figures of the pages they cover
  (`figures`, source `assistant`), the Markdown sidecar quotes them after
  the page's marker (Markdown version 8), the search finds their text and
  the Obsidian export shows them on the file's note. The pattern prompts
  check saved figures first and save a figure once they looked at a page.
  The text is shown verbatim (plain text in exports, Mermaid included).
  A page beyond the file's page count is refused when the count is known
  (the sidecar's header or a downloaded PDF's page tree), else the figure
  is saved with a note. A new figure answers `created: true`, and every
  figure write answers `sidecar`. With a figure saved, the sidecar's hint
  for that page says to check the description instead of to save one; a
  figure of a page without a marker (docx) goes into a "Figures" section
  at the end. A figure saved before any download or read takes the
  version of the next one, so a later change marks it stale. A `node`
  answer for a figure carries its page, kind, full text and stale mark,
  and its Obsidian note is named by file, page and kind.

### Changed

- Answers remove meeting passcodes (`pwd=` and similar link parameters,
  "Passcode: ..." in text) by default; `moodle_course_resources` and
  `moodle_recordings` keep them with `includePasscode: true`.
- E-mail addresses: address fields of people are always removed; in
  Moodle's free text (descriptions, pages, labels, forum posts,
  `moodle_call_readonly`) an address is removed only when it is a
  participant's of that course or a person field's of the same answer,
  so example addresses of exercises and lectures stay. Without a readable
  participant list the text keeps its addresses and `emailNote` says so;
  file contents are never changed. `moodle_course_participants` takes
  `includeContacts: true` to answer the participants' addresses.
- `moodle_download`: a `/` in a Moodle name becomes `-` instead of being
  dropped (`WiSe 2026-27`), a file without an extension gets the one of
  its MIME type, `limits` uses camelCase keys, and a plan over many files
  lists at most 30 files and 20 links (`linksOmitted` counts the rest).
  Folders and files whose names change this way are fetched again.
  No-break and other Unicode spaces in Moodle names become plain single
  spaces and invisible characters are dropped, so a folder from a short
  name such as "Algebra\u00a0I" can be typed as the answer shows
  it; a tree saved under the old names stays in use: new files of the
  course go into it, and the answer and manifest name its folders as
  they are on disk.
- Course graph: derived topics skip code, sentences, subtask lines, point
  labels and slide titles; an alias never takes another topic's name;
  deadlines are times in your Moodle time zone; empty answers carry a
  note; `material` names the other matches `otherMatches`, and `unlink`
  answers `removed`.
- The Obsidian export makes note names and links Obsidian resolves (no
  `[ ] # ^ |`, suffix ` (id)`) and writes labels as text, never HTML.
- `moodle_graph_sync` counts as `added` only the nodes it created.
- Course graph topics also skip slide structure: tables of contents,
  slide-number placeholders ("Foliennummer 1"), continuation slides
  ("Example continued"), bare task and example labels ("Task 1",
  "Übungsaufgabe") and a dangling "&", "und", "and", ":" or "-" at the
  end. Task type names pass the same filter.
- `moodle_graph_sync` cleans a graph made under older topic rules once,
  though its files did not change, and counts it in `recleaned`; the
  agent's topics, task types and links stay. Names that carry a
  number keep it ("Java SE 17", "Windows 10"): only a heading that is
  just a measurement or a number range is dropped, and table of contents
  page numbers and slide counters are found from a file's headings
  together (rising numbers after different names; one word with three
  or more numbers), in any language. It also reads a file's
  outline again when it was read under older rules or by an older text
  reader (`outlines.reread`),
  so headings follow the current outline; a task anchored on a heading
  that is gone moves to its file.
- `moodle_list_functions` names enrollment and messaging reads as areas
  that are never reached, not as writes.
- Calendar events link to their activity: `moodle_calendar_events` and
  the timeline activities of `moodle_due` and `moodle_overview` carry the
  activity's `cmid` (none for a course or group event).
- `moodle_list_functions` answers small by default: counts and the names
  of the functions you can use; `detail: "full"`, `filter` or `access`
  list every function with its access and reason. Each count has one
  name: `byAccess` counts by access (`read`, `write`, `curated`,
  `denied`), `counts` by use (`usedByTools`, `callReadonly`, `other`,
  `total`), with the names in `usedByTools` and `callReadonly`.

### Fixed

- `moodle_graph_query` with `ask: "search"` keeps to `courseId` and
  `courseIds` when they are set (with the topics and task types those
  courses link to); before, it searched every course.
- Calligraphic capitals with a subscript or superscript (`𝒢_{n}`,
  `|ℋ_{n}|`) read as script letters, not as plain G and H: a font named
  by its PostScript name (Latin Modern's `LMMathSymbols10-Regular`) is
  read as a TeX math font even when its subset holds no glyph name only
  TeX uses, so its glyph names win over a ToUnicode of plain letters.
- `moodle_graph_query` node links follow the document: a file's headings
  by page and outline order (`#2` before `#10`, which a string sort cut
  off), tasks by label with numbers by value.

- Group submissions: when an assignment takes group submissions, the
  group's record decides in `moodle_assignments`, `moodle_due` and the
  write checks, as in `moodle_admission_progress`; the empty individual
  record Moodle creates on grading no longer shows as a draft.
- `moodle_grade_summary` adds up points on a site that hides the range
  column: an assignment's or quiz's maximum comes from the activity.
  `leftOut` names each item with its reason, and a course total that is
  no number (such as "No") moves to `totalText`. Without the range
  column, a grade shown as words ("not ok") counts as a scale: reason
  `scale` and no `points`, since its raw value is a position on the
  scale.
- `moodle_whats_new` counts a new grade once, not once per Moodle area;
  an empty submission record Moodle created on an old sheet is no longer
  "your submission", and attachment areas read as files.
- `moodle_list_functions` and `moodle_describe_function` mark a function
  that a curated tool or the server itself calls as `curated`, naming the
  tools, instead of `denied` with a reason that does not apply.
- `termFrom` and `termTo` are days of your Moodle time zone: a summer term
  ending 30 September no longer takes in a course that starts on 1
  October at midnight. Only without a known zone does a date cover its
  day in every time zone.
- `moodle_due` counts a quiz open now that closes after the window in
  `openLater` only, as `moodle_overview` does, so the two agree on
  `needsAction`.
- `moodle_admission_progress` marks a sheet closed without a submission
  `not_handed_in`, not `fail`, when no per-sheet minimum exists.
- An assignment graded on a scale says `scale: true` instead of a
  negative `maxGrade`, and a quiz without an attempts limit says
  `unlimitedAttempts: true` instead of `attemptsAllowed: 0`.
- `moodle_my_courses` and `moodle_my_groups` take `term`, `termFrom` and
  `termTo` like the other tools, current by default; concise
  `moodle_my_courses` leaves out the course summaries.
  `moodle_course_resources` takes them too: without a course it lists
  this semester's activities, not those of every course ever taken.
- `moodle_notifications` leaves out a text that only repeats the subject
  and cuts off the mail footer glued to it, also from the stripped text
  of a content change, where only the words of the preferences link are
  left.
- Removing a meeting passcode from HTML keeps the markup after it: the
  value ends at a tag, quote or entity, and a second pass leaves
  `[redacted]` alone instead of adding a stray `]`.
- A label's name keeps its paragraphs apart ("Hinweise zur Klausur
  Beachten Sie", not "KlausurBeachten"): Moodle strips the tags, so the
  space comes back where the label's text has a block break.
- `moodle_read_file` reads the "ti" and "ft" ligatures of slide titles
  ("Initialisierung", not "Ini>alisierung"): a title font that names them
  as a sign or capital, and a kerned title that splits a word at the
  ligature. A Wingdings arrow in a composite font reads "→", not "•".
- Slide titles from real office exports read their ligatures too
  ("Selective", "Eigenschaften", not "Selec:ve", "EigenschaJen"): a
  simple font's glyph that the encoding or ToUnicode reads as ">", ":" or
  "J" counts as "ti" or "ft" when its width fits the ligature and not the
  sign (by the font's own widths, else Calibri's or Arial's); real signs
  and capitals stay. Markdown sidecars and graphs are made again.
- PDF sub- and superscripts need short text right after its base and
  within the line: a caption under a table cell no longer turns a whole
  row into one subscript (`CWR_{...}`).
- Long manuals: a part of over about 4,000 tokens before the next
  heading gets entries per run of pages instead of one giant entry, a
  book's running header and a roman page number no longer title pages,
  and `removed` names a header without words as such instead of `...`.
- Long manuals without bookmarks get a real outline: numbered chapters
  and sections ("3 Operation", "3.2 Setup") set in a larger or bold font
  or named in the table of contents, and appendices ("Appendix A",
  "Anhang B", "A.1", "A.1.2"), become headings at their levels instead of
  one entry per page. Numbered steps, table rows, dates and equations
  stay text. A table of contents (dot leaders, spaced or not, and numbers
  glued to their titles) names headings too, and places the chapters it
  lists on their printed pages. Stored graphs are cleaned once and
  Markdown sidecars written again.
- Long manuals: entries split from the front matter take the level of
  the first heading and no longer reach over the rest of the document; a
  cut outline keeps the parts of an entry too large to read at once; a
  page without a heading-like first line (a sentence going on, a figure
  caption, a contents line) is named by its pages ("pp. 2–4") and a
  contents page "Contents".
- Course graph topics: stacked prefixes are all stripped ("Folie 4: Task
  1" names no topic, "Folie 7: Task 3 (Central Limit Theorem)" names
  "Central Limit Theorem"); table of contents page numbers ("Message
  Definitions 129"), slide codes ("07-01"), animation step labels ("Byte
  50 ms", "Bytes 876 bis 885"), cut sentences ("ein Prädikat add/3, so
  dass"), dated sentences and labels made only of generic words
  ("Exercise Sessions") no longer become topics. Stored graphs are
  cleaned once.
- Task types: `moodle_graph_query` `task_types` counts a task anchored
  on a heading by its file, so two headings of one sheet are one sheet,
  and an example's `in` names the file. `moodle_graph_write` op `task`
  takes `type` and `topics` (ids or names) and writes the task, its type
  and the links in one change; the pattern prompts record a course in one
  call. The graph search matches any of the words, those with all first.
- Markdown sidecars: a slide's table gets its separator row
  (`| --- | --- |`), so it is a Markdown table; a PDF slide's title,
  which the export puts last, is no longer written again under its
  heading. A symbol glyph (a lightning bolt on a diagram) never carries a
  sub- or superscript, and a script keeps no spaces inside its braces
  (`RTT_{EST}`). Sidecars are written again.
- A ligature glyph that a font names as a lower-case letter reads as its
  ligature ("Multimedia", not "Mulhmedia") when the font proves it: the
  letter has another code at its own, different width, and the glyph's
  width is the ligature's. A normal letter never changes.
- An image in a description, label, page or post leaves a mark with its
  alt text or file name (`[image: image (1).png]`) instead of vanishing,
  so a schedule set as a picture is not taken for missing text.
- `moodle_download`, `moodle_graph_sync`, `moodle_graph_export` and the
  setup of `moodle_list_functions` name the data folder's absolute path
  as `dataFolder`; the pattern prompts point to it for the sidecars.
- PDFs from LaTeX in Type 1 math fonts without a ToUnicode map keep
  their symbols ("0 ≤ n ≤ 6", "P ∈ ℝ^{n}", "x ∉ {0}", Greek letters, "∑"),
  not "0 n 6" or "P 2 R": a simple font without its own encoding reads
  its codes through the encoding of its embedded font program (Type 1,
  CFF or TrueType) by glyph name, with Adobe's glyph list and the names
  of TeX's math fonts; blackboard and Fraktur fonts give "ℝ" and "𝔤", a
  slash set over a relation (TeX's negation slash, LaTeX's "\notin")
  negates it, and a glyph the program names as a ligature ("f_t",
  "uniFB01") reads as its letters. Markdown sidecars and graphs are made
  again.
- Ligature stand-ins in slide titles are found in any font, not only by
  widths measured in Calibri: the glyph names of the embedded font
  program decide ("t_i", "f_t", "uniFB01" read as their letters, a glyph
  named as the character it reads as stays it), and without names the
  width is compared with the font's own letters (or Calibri's and Arial's
  published letter widths), taking a ligature only when its letters are
  at least as wide as the glyph ("Eigenschaften", not "Eigenschaffen").
- Fractions and overlines drawn as lines no longer vanish from PDF text:
  text above and below a short drawn bar reads "n/m" ("(a + b)/2" for
  more than one token, joined back into its line), and text under a short
  bar with no numerator above it (a line of text at the usual leading is
  none) reads "‾A" ("‾(A ∪ B)"). Table and box edges, a rule under one
  table cell (it reaches past the text by the cell's padding), long
  rules, underlines, strikes and lines set flush left stay as they were.
- A table of contents whose chapter numbers lost their gap to the title
  ("10Configuring Simulations 221") places those chapters again: on a
  contents line a number of one to three digits glued to a capitalized
  word is read as number and title; elsewhere "3D" or "10Gbit" stay.
- Appendices numbered only by their letter ("A Glossary", "B. Tables")
  get outline entries in any language: after the numbered chapters,
  headings whose letters run A, B, ... (or a single one with parts such
  as "A.1") are appendices; a word before the letter ("Appendix A") is
  still enough on its own.
- An appendix set as "Appendix A" over its title gets that title ("A
  Glossary"), from the next line when it stands out or the table of
  contents names it. Stored graphs are cleaned once.
- Drawn fraction bars and overlines are placed in one structural pass,
  innermost first and at any font size: an inline fraction with words of
  the next line under it reads "n/m", nested bars read "‾(‾M)", "(a/b)/c",
  "‾(a/b)" and "‾a/‾b", and an overline right under a line that has one
  too is kept. A bar over text that is neither leaves `⟨bar?⟩` there, and
  the Markdown sidecar says on which page, instead of the bar vanishing.
  A root's bar reads "√(x + 1)". Sidecars are written again.
- A TeX math font whose ToUnicode map writes each code as its own ASCII
  character reads by its glyph names: AMS "⊊" no longer comes out as "&",
  nor "ℕ" as "N". Markdown sidecars are written again.
- The glyph names of TeX's math fonts (cmsy, cmmi, cmex, msam, msbm) come
  from a table generated from published TeX Live files (the fonts' AFM
  files, LaTeX's symbol declarations, unicode-math's command table)
  instead of a hand-made list, so every AMS name is known: msbm
  "subsetornoteql" reads "⫋", not "&". Names that mean different
  symbols in different fonts read by their font (AMS "triangle" is "▵",
  cmsy's "△"), a ToUnicode entry that is a control character or space
  gives way to the glyph name too, and `go generate ./doctext` rebuilds
  the table.
- In a TeX math font a glyph name the generated table reads wins over any
  ToUnicode entry: pdfTeX writes its ToUnicode maps from one list for
  every font, so \succapprox, \varkappa and \vartriangle read "⪸", "ϰ",
  "▵" instead of "≿", "κ", "△". Outside TeX's math fonts the ToUnicode
  map still wins.
- Capital letters of TeX's symbol fonts (cmsy, lmsy, rsfs), which is how
  `\mathcal` sets them, read as script capitals ("𝒢_n", "ℋ"). Markdown
  sidecars are written again.
- Scripts in PDF text nest to any depth, each level with its own
  baseline and size: "2^{n^{2}}", "e^{x_{i}}", "a_{i_{j}}", a subscript
  and a superscript of one base read "x_{i}^{2}", and primes read "f'",
  "g''(t)". A footnote mark, an ordinal ("2^{nd}"), a chemical formula
  and a drop cap stay what they were.
- Big operators read with their limits: a sum, product, integral, union
  or a named operator ("lim", "max") takes the small text centered over
  and under it as "∑_{i=1}^{n}", "⋃_{n} 𝒢_{n}", "lim_{n→∞}", limits in
  rows as "∑_{i<m \\ 0<j<n}", and an integral its limits beside it as
  "∫_{a}^{b}". TeX's extension fonts are known by name and glyph names,
  other fonts' operators by their size against the text; all distances
  are measured in the operator's size. Big delimiters and radical signs
  of those fonts stay in the line of the formula. Operators side by side
  each take the limits centered on them ("∑_{k=2}^{4} ∏_{ℓ=1}^{3} kℓ"),
  and an operator of a text font set up to three times larger than its
  text keeps the text after it, not as a limit. Markdown sidecars and
  the graph's file headings are read again.
- A bar over part of one string (a root's vinculum over "3" of "3i") is
  placed: the string splits where a glyph ends at the bar's end, and a
  part that closes up with the text after it is set off: "√(3)i",
  "‾(A)B". A bar that ends inside a glyph is still marked.
- LaTeXiT payloads that figure programs write into a formula's label
  (`<latexit sha1_base64="...">AAAB...</latexit>`) and other base64 runs
  of 120 characters or more leave PDF text; invisible text, such as the
  recognized text of a scanned page, stays.
- `moodle_graph_query` `node` answers its links in groups by direction,
  edge and kind of linked node, each with its total and a cap of its own
  (`limit`, default 10; `more` counts the rest), so a file's tasks are no
  longer hidden behind 30 headings.
- Outline entries that repeat the one before them (the same title at the
  same level or below, such as the parts of a long table of contents,
  each titled "Contents") are one entry over all their pages. Markdown
  sidecars and stored graphs are made again.

### Upgrading from a development build

- A default token file now names its site on a second line, and its token
  goes to that site only. An older file without that line is skipped.
  Store the token again:
  `moodlemcp token set --store file --site https://moodle.example.org`.
- `denyTools` in the config file, `MOODLEMCP_DENY_TOOLS` and
  `--deny-tools` now add up: a later setting no longer brings back a tool
  an earlier one denies.
