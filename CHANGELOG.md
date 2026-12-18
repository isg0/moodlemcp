# Changelog

All notable changes to moodlemcp are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [0.2.0] - Unreleased

The first public release.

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
- A course knowledge graph in SQLite (`moodle_graph_*`).
- MCP prompts for study work: exam rules and preparation, lecture
  preparation and review, exercise help, solutions and new exercises
  (Typst or LaTeX), attempt review, forum digest and week plan.
- Writes (mark done, save and submit an assignment, forum post) are off
  by default, go through an allowlist and need your confirmation.
- `moodlemcp login` (password or single sign-on with `--browser`) and
  token storage in the system keyring or a token file.
- A Claude Code plugin whose launcher downloads a release from GitHub
  Releases and checks it, plus release binaries for Linux, macOS and
  Windows with `SHA256SUMS`.

### Fixed

- Group submissions: when an assignment takes group submissions, the
  group's record decides in `moodle_assignments`, `moodle_due` and the
  write checks, as in `moodle_admission_progress`; the empty individual
  record Moodle creates on grading no longer shows as a draft.
- `moodle_grade_summary` adds up points on a site that hides the range
  column: an assignment's or quiz's maximum comes from the activity.
  `leftOut` names each item with its reason, and a course total that is
  no number (such as "No") moves to `totalText`.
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
- `moodle_notifications` leaves out a text that only repeats the subject
  and cuts off the mail footer glued to it.

### Upgrading from a development build

- A default token file now names its site on a second line, and its token
  goes to that site only. An older file without that line is skipped.
  Store the token again:
  `moodlemcp token set --store file --site https://moodle.example.org`.
- `denyTools` in the config file, `MOODLEMCP_DENY_TOOLS` and
  `--deny-tools` now add up: a later setting no longer brings back a tool
  an earlier one denies.
