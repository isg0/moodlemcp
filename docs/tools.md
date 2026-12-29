# Tools reference

The [README](../README.md#what-it-can-do) gives a short list of the tools.
This page has the details: how courses are filtered, what each tool
returns, the fields every answer can carry, and every tool's arguments.
[use-cases.md](use-cases.md) maps typical student, tutor and teacher
questions to the tools.

`moodlemcp tools` lists the tools with their groups.

## Picking courses

### Term

The task tools (`moodle_overview`, `moodle_due`, `moodle_grade_summary`,
`moodle_admission_progress`, `moodle_whats_new`) read everything they need
in two to five Moodle requests, batched (a few more with many courses).
They filter by term:

- "This semester" (the default) is worked out from the course dates.
- `term` takes `past`, `future` or `all`.
- `termFrom` and `termTo` take dates (`YYYY-MM-DD`): the courses that
  start between them, both days included, as days of your Moodle time
  zone. A summer term `2026-04-01` to `2026-09-30` leaves out a course
  that starts on 1 October at midnight. When no zone is known, a date
  covers its day in every time zone.
- `semester` takes a label as people write it (see below).

Give only one of `semester`, `term` or `termFrom`/`termTo`.

### Semester labels

`semester` takes labels such as `WiSe 2026/27`, `WS26`,
`Wintersemester 2026`, `SoSe 2026`, `SS26`, `Fall 2026` or `Spring 2027`.
A hyphen or an underscore may join the season and the year, as in
`WS-2025` or `SS_26`. A winter semester is named by the year it starts in
(`WS26` is 2026/27).

A semester is matched against, in this order:

1. the course's full name, short name, id number and category name;
2. the names of the category's parents ("Faculty / WiSe 2026/27 /
   Computer Science", read with `core_course_get_categories` only when
   needed);
3. only for a course that names no semester: its start date. The winter
   semester starts October 1, the summer semester April 1. This is an
   approximation.

`semesterMatch` in the answer says which matched: `name`, `dates` or
`name and dates`.

A course name that names two semesters (`WS25/SS26`) matches both. In a
course's name, a year pair that is not two years in a row
(`INF-WS25-01`) keeps its first year.

### Semester windows and time zones

Each semester window starts at the earliest moment its first day begins
anywhere (midnight at UTC+14) and ends where the next one starts, whatever
your time zone. Moodle stores a course's start at midnight of the course's
own zone. So a course that starts on October 1 in Berlin is in the winter
semester for a user in New York too, and a start belongs to one semester
only.

The trade-off: a course that starts at midnight of September 30 in a zone
10 or more hours behind UTC (Hawaii) counts as winter semester as well.

### Teacher

`teacher` keeps the courses where one of the Moodle course contacts (the
teachers, as the site lists them on the course) has that name.

- Every word you give must start a word of the name, in any order:
  `Müller, Ada` finds Ada Müller, `Ott` does not find Scott.
- Umlauts match with or without being written out.
- Titles such as `Prof.` or `Dr.` are left out on both sides. A query of
  titles alone matches nobody.

`semester` and `teacher` work on `moodle_overview`, `moodle_due`,
`moodle_whats_new`, `moodle_my_courses` and `moodle_search`.

When no course matches, `moodle_overview`, `moodle_due` and
`moodle_my_courses` say so in a `note`, never quoting the name. Unless the
term is `all`, the first two add that term `all` searches every course.

### Course by short name

Every read tool that takes a `courseId` also takes `course`, the course's
short name (`"ALGO"`, any case, one of your own courses). This costs one
extra request. `moodle_read_file` and `moodle_search` take `courseId`
only.

## Task tools

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with your role, due and open counts, grade, the next deadlines; with `detail: "full"` each course's teachers |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state (not submitted, draft, submitted, graded), overdue work, quizzes open now, the maximum points (`maxPoints`); every item with an activity carries its `cmid` |
| `moodle_grade_summary` | My points per course so far against the maximum, course total and rank; with `detail: "full"` every grade item with range, letter, weight, average, rank, feedback and graded date. When the course hides the range column, an assignment's or quiz's maximum comes from the activity; items whose points do not add up are in `leftOut` with a reason (a grade shown as words, such as "not ok", is a scale without points), and a total that is no number is `totalText` |
| `moodle_admission_progress` | How many points I still need for the exam admission, under the rule you state (or the host app's saved rule; never an invented one). A sheet closed without a submission is `not_handed_in`; it is `fail` only under a per-sheet minimum or allowed fails |
| `moodle_whats_new` | What changed since yesterday (or any time): files, settings, my new grades, my (or my group's) submissions, new forum discussions; each change counted once per activity. An empty submission record Moodle created itself (on grading an old sheet) is left out |

Quizzes that close after the window: in `moodle_overview`, a quiz open now
that closes after the window (or never) is listed with `afterWindow` and
counted in `counts.openLater`, not as due. A `note` names the `days` of
`moodle_due` that reach it. `moodle_due` lists them too and counts them
the same way: in `counts.openLater` only, not in `total` or
`needsAction`, so both tools agree on what needs action in the window.

## Teacher and tutor tools

These are group `teach`. They only work where Moodle gives your account
the grading capability, and they show other people by name only, live,
never stored.

| Tool | Answers |
| --- | --- |
| `moodle_grading_queue` | Ungraded submissions across my courses, most urgent first; a participation overview per assignment with `detail: "full"` |
| `moodle_assignment_submissions` | Who has (not) submitted sheet 5, drafts, extensions, needs grading; per group |

`moodle_grading_queue`:

- Moodle's own capability filter decides which assignments you may grade,
  also through a role above the course.
- A course where every role you have is `student` and Moodle lists nothing
  is counted in `skipped`. With `detail: "full"` it is named, with a note,
  in `skippedCourses`.
- With `group`, `truncated` says when a group's participant list reached
  Moodle's cap.

`moodle_assignment_submissions`:

- Pick a group with `groupId`, or `group`: the group's name, matched
  exactly, then as a whole word, then as a part, and passed to Moodle as
  the group's id.
- In a course where every role you have is `student`, it answers with a
  `note` and lists nobody.

## Detail tools

These are always on.

| Tool | What it returns |
| --- | --- |
| `moodle_my_courses` | Your courses of the term (default current) with your role, progress and dates; with `detail: "full"` also summary, id number, category, completion, last access and teachers |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions. See below |
| `moodle_assignments` | Assignments with your submission and grading status (this semester's courses, or one course); one graded on a scale says `scale` instead of a maximum |
| `moodle_calendar_events` | Course, group and activity events around today; an activity's event carries its `cmid` (with `detail: "full"` also its `url`), so a deadline leads straight to the sheet |
| `moodle_forum_discussions` | Forums of a course, or the discussions of one forum. See below |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles; e-mail addresses only with `includeContacts`. See below |
| `moodle_quizzes` | Quizzes with your best grade; `unlimitedAttempts` where the quiz sets no limit |
| `moodle_choices` | Choices and group choices with their options, places and your answer. See below |
| `moodle_entries` | The entries of a glossary or the pages of a wiki. See below |
| `moodle_quiz_review` | One finished attempt, question by question. See below |
| `moodle_course_resources` | Pages, files, links and folders as activities (one course, or this semester's courses by default), without the files' links (`moodle_course_contents` answers those); a kind the site does not offer says so in `pageError`, `resourceError`, `urlError` or `folderError`; `includePasscode: true` keeps meeting passcodes in links and descriptions |
| `moodle_my_groups` | Your groups per course of the term (default current) |
| `moodle_recordings` | BigBlueButton recordings; `includePasscode: true` keeps meeting passcodes in the links (see [Meeting passcodes](#meeting-passcodes)) |
| `moodle_notifications` | Your own Moodle notifications (the bell). See below |

### `moodle_course_contents`

With `detail: "full"` it adds each section's dates and which section is
the current and which the highlighted one. This answers "what is this
week" and "when is the next lecture".

Section dates come from the weekly course format, else from dates in the
section's name: `12.11.`, `12.11.-18.11.`, `2026-11-12`, `12. November`,
`November 12`, or a calendar week `KW 45` (Monday to Sunday).
`Kapitel 2.10.` and `1.2.` are chapter numbers, not dates. A subsection of
a weekly course gets dates from its name only.

With `moduleId` it answers only the section that holds that activity.

### `moodle_forum_discussions`

- With a course it lists the course's forums, with the unread posts where
  Moodle tracks the forum for you.
- With one forum it lists the discussions, newest first, with their unread
  posts. `forum: "announcements"` reads the course's announcements forum.
- `unread` keeps only discussions with unread posts.
- `since` keeps only those changed since a date. The list of forums itself
  is not filtered by `since`, and a `note` says so.
- Moodle counts posts older than its read-tracking limit
  (`forum_oldpostdays`, 14 days by default) as read, so `unread` never
  lists them. A `note` says so, and `since` finds them.
- A full page of discussions names `nextPage`. With `since`, it does so
  only while the page's last discussion is not older than `since`.

### `moodle_choices`

The choice activities of a course (or of this semester's courses), and the
group choices of the plugin many sites use for tutorial groups
(`mod_choicegroup`). Each one names its `state` (`open`, `not_yet_open`,
`closed` or `restricted`), whether you have `answered`, and its options with
`taken`, `places`, `free` and `mine`. Without `places` there is no limit.

For a choice, `canChange` and `severalAllowed` give its rules. The group
choice plugin tells neither these nor its opening times, so for a
`group_choice` they are missing, and `open` means only that the activity
is visible to you. Moodle lists no options of a choice that is closed.

`moodle_choose` picks one; see [Choose an option or
group](#choose-an-option-or-group).

### `moodle_entries`

The text of a glossary's entries (sorted by term) or a wiki's pages (the
start page first). `query` keeps those that hold any of the words, best
first; `from` and `limit` page through a long list, and `total` counts all.
A long text is cut and says `truncated`; `detail: "full"` gives up to
12,000 characters of each.

A glossary shows approved entries and your own that still wait for
approval (`notApproved`). Of a wiki with groups you get the pages of every
group you may see, each with its `groupId`. Where each person has a wiki
of their own you get only yours, and a `note` counts the others.

### `moodle_quiz_review`

Your latest finished attempt at a quiz (`attempt` picks another one): the
grade, the overall feedback, and per question its text with your answer,
the `result` (`right`, `partial`, `wrong`, `not_answered` or `ungraded`),
the marks, and the feedback and right answer. `only: "mistakes"` leaves out
what was right or is not graded yet, and `omitted` counts those.

In a question's text `(x)` and `[x]` mark what you picked, `( )` and `[ ]`
what you did not, and `[answer: ...]` is what you typed. Pictures appear
as `[image: name]`; questions that live in a picture or a script
(drag and drop) are not readable this way.

The teacher decides what a review shows and when, often only once the quiz
is closed. What is hidden is missing from the answer: without a result the
`note` says so, and a review that is not open at all is an error that says
that. Reading a review does not count as viewing it in Moodle.

### `moodle_course_participants`

`roles` picks roles. The concise answer lists everyone but the students
and counts them in `studentCount`; `detail: "full"` lists all.
`includeContacts: true`, for when you ask how to reach a tutor or
teacher, adds each participant's `email` as Moodle shows it; without it
no address is answered.

Moodle answers at most 1000 members per read. With `roles` the tool reads
further pages up to 5000 and filters them. Without `roles`, a `note` says
only the first 1000 (in Moodle's order) were read.

### `moodle_notifications`

Subject, text, link, time and read state, newest first, with Moodle's
unread count. `unread`, `since` and `limit` (default 20, at most 50)
filter. The text leaves out the mail footer (the link to the notification
preferences, or its words "Change your notification preferences" at the
end of a stripped text) and is missing when it only repeats the subject. Reading
marks nothing read. The tool is not offered under a course
limit (`--courses`), since notifications span every course.

## Course files and search

These are always on.

| Tool | What it returns |
| --- | --- |
| `moodle_read_file` | One course file as text. See below and [reading-files.md](reading-files.md) |
| `moodle_search` | Words in your courses. See below |

### `moodle_read_file`

It reads PDF, Word, slides with speaker notes, spreadsheets,
OpenDocument, RTF, HTML, Markdown, text, code, LaTeX, notebooks, JSON and
YAML, SVG, and the entries of zip and tar archives. Give `courseId` and a
file link from a moodlemcp answer.

- Small files come whole. Larger ones answer an outline with ranges and
  token estimates. Then ask for a `section`, `pages`, `cells` or the hits
  of `mode: "find"`, with `continue` for the rest.
- An outline of one entry per page joins pages of the same title; a
  book's running header or a page number never titles a page. A part
  of over about 4,000 tokens before the next heading (front matter, a
  long appendix) gets entries per run of pages. An
  outline whose first level has more than 120 entries goes on with
  `continue`. `mode: "outline"` takes `pages` too.
- `as` sends something other than text:
  - `original`: the file itself. Image content only for PNG, JPEG, GIF and
    WebP, judged by their bytes; every other file as an embedded resource.
    With `pages` (`"7"`, `"3-5"`, `"4,9,12-14"`, at most 10), only those
    pages of a PDF, as a new PDF without links, forms, bookmarks,
    JavaScript or embedded files; the answer names the pages and the size
    (`sentPages`, `sentBytes`). It works for a PDF over 5 MB when the pages
    fit into 5 MB. Notes name the pages with little text or mostly
    images, the ones worth looking at.
  - `image`: an image scaled to 1024 pixels.
  - `source`: an SVG's markup or a sheet's formulas.
- A file linked from the course's contents is read only when the link
  stays in that course.
- An answer that covers pages with saved figure descriptions
  (`moodle_graph_write` op `figure`) carries them as `figures`: `page`,
  `kind`, `text`, `source: "assistant"` and `stale: true` when the file
  changed since. A text read of a range covers its pages, `as:
  "original"` with `pages` the pages sent, the whole file every page; at
  most 10, a note counts the rest. The field is absent when there are
  none, and the text is a model's description, not the file's.

### `moodle_search`

What it searches:

- the course summary;
- the course's text blocks and custom fields, where exam rules and rooms
  are often written (blocks Moodle fills itself, such as lists of events
  or people, are left out);
- section names and summaries, activity names and descriptions, pages and
  labels;
- the newest discussions of up to 20 forums, 25 each. The newest course's
  forums come first, and in each course its announcements first. A `note`
  counts the forums left out;
- the entries of glossaries and the pages of wikis (`entry`), of up to 20
  of these activities, the newest course's first; of a wiki with groups
  the pages of your own group (`moodle_entries` reads the others);
- file names.

Ranking: a hit matches any of the words. A hit with more of them, or with
them in its name, ranks first (`sort: "relevance"`). With
`sort: "newest"` the latest change comes first.

How words match:

- A word matches at the start of a word, with at most a short ending:
  `exam` finds "exams" but not "Example", `Termin` not "determine", `Test`
  not "contest".
- A word of six letters or more matches fully only with a known ending:
  `Termin` finds "Termine" and "Terminen", not "Terminal".
- A word of six letters or more also matches inside a compound after at
  least three letters (`Klausur` finds "Abschlussklausur"). A shorter word
  matches at the start of a compound (`Bonus` finds "Bonuspunkte"). Both
  kinds of hit are weighted half.
- Case and accents do not matter, and an umlaut matches written out too
  (`Prüfung`, `Pruefung`).
- A "quoted phrase" matches only as those words in that order, inside
  files too.

Each hit names its course, section, kind, link and dates. A discussion hit
also names its `discussionId` and `forumId` for `moodle_forum_posts`.

`includeFiles` also searches inside course files (outline titles and
text, by the same rules):

- within a budget of 8 files and 40 MB per call (a failed download counts
  too);
- files that name a word, or look like scripts, slides, tutorials,
  solutions or sheets, come first;
- a file hit names the outline entry and the page for `moodle_read_file`;
- it needs `moodle_read_file`. Where that tool is not offered, or the
  host's check of it fails, `includeFiles` is ignored and the files are
  left out, with a note.

`kinds` and `limit` (default 20, at most 50) narrow the search. A search
without hits says what to try in a `note`: term `all`, other words or the
course's language, `includeFiles`, where they apply.

## Fields in every answer

Every tool answers concisely unless you ask for `detail: "full"`, and
declares an output schema (structured content, with the same JSON as
text). A few fields can appear in any answer:

| Field | Meaning |
| --- | --- |
| `timezone`, `timezoneNote` | The zone the answer's times are in. See [Times](#times) |
| `errors`, `incomplete` | A part could not be read (Moodle refused it, a function the site lists failed, time ran out). The answer lists what is missing instead of looking empty |
| `completeUntil` | `moodle_due` and `moodle_overview` read two timeline pages (100 events) in the batch they send anyway. When both are full, everything before this time is complete (events at exactly this time may be missing) |
| `course` | Calendar events, quizzes, assignments, groups and recordings name the course by its short name next to `courseId` (write previews name it in their summary) |
| `truncated`, `omitted` | A list hit a cap (for example 60 assignments or 60 courses) and counts what it left out |
| `term.excluded`, `term.note` | How many of your courses the term left out (names with `detail: "full"`), and how to reach the others |
| `emailNote` | People's addresses in the text were kept because the course's participant list could not be read. See [E-mail addresses](#e-mail-addresses) |
| `[image: …]` | In a description, label, page or post, an image's alt text or file name stands where the image was |
| `rolesOmitted`, `note` | `moodle_my_courses` reads the roles of at most 60 courses, the ones that started last; the others show role `unknown`, counted in `rolesOmitted` and explained in `note` |

More on some of them:

- **`errors` when time runs out.** `moodle_due`, `moodle_overview`,
  `moodle_grade_summary`, `moodle_admission_progress` and
  `moodle_whats_new` answer what they read so far, with "Moodle did not
  answer in time; the answer is incomplete" in `errors`, and each read it
  cut short followed by "Moodle did not answer in time". They fail only if
  nothing was read yet.
- **`completeUntil` note.** A `note` says to ask with a shorter `days`
  window, or, when the time lies before now, with fewer `overdueDays` or a
  `courseId`.
- **What caps keep.** Assignments and quizzes keep what is due closest to
  now, courses the ones that started last. An answer above the output cap
  loses list entries and is marked `truncated` instead of failing.
- **`term.note`.** It appears when the current term is empty, or when the
  course cap kept only the 60 courses that started last.
  `moodle_my_groups` has the same cap and puts the `note` at the top.

## Times

Times are in the zone Moodle shows you your own dates in, worked out the
way Moodle does it:

1. the site's forced zone, if the admin set one;
2. else the zone of your Moodle profile;
3. else (for "default") the site's zone.

So a student abroad, or in an online course of another country, sees
deadlines in their own time.

Every answer with times names the zone in `timezone`, an IANA name such as
`Europe/Berlin`. Each time is to the minute with its offset
(`2026-12-15T00:00+01:00`); UTC ends in `Z`.

When your own zone could not be read, `timezoneNote` says why (hidden by
the site, not a zone name, an old offset Moodle maps to no zone). Then the
site's zone is used, else UTC. UTC is also used when the site keeps the
server's own zone, which Moodle does not show. Old numeric profile offsets
("2", "-5.0") map to a zone as Moodle maps them.

The zone comes with the tool's first requests, in the same batch, so it
costs no extra round trip: `core_user_get_users_by_field` for your own
profile only, and `tool_mobile_get_config` for the site's zone settings.

"Today", the `days` windows of `moodle_due` and `moodle_overview`, and a
`since` date of `moodle_whats_new` and the `termFrom`/`termTo` dates are
whole days of that zone. Where
summer time starts at midnight, a day starts at its first valid local
time.

A host app that knows the zone can name it instead (`tools.ZoneSession`);
then nothing is read. The zone database is built into the binary (Go's
`time/tzdata`, about 420 KB), so zones resolve on Windows and minimal
systems too.

## Your role per course

`moodle_overview` and `moodle_my_courses` show `role` for each course:

| Role | Meaning |
| --- | --- |
| `student` | Every role you have in the course is student |
| `tutor` | Non-editing teacher |
| `teacher` | Editing teacher, manager or course creator |
| `unknown` | No role, a role the site made itself, or the role could not be read (as for a course hidden from students) |

- Several roles give the highest standard teaching role. So a student
  assistant with a role the site made itself reads `unknown`.
- Roles given above the course (in a category or the whole site) are not
  seen.
- The role comes from your own course profile
  (`core_user_get_course_user_profiles`, asked only for your own user id),
  read in a batch the tool sends anyway.
- On a site without that function, the overview shows `tutor` for a
  course where Moodle's grading summary shows you grade, and `unknown`
  elsewhere.
- `moodle_my_courses` reads the roles of at most 60 courses (the ones that
  started last); the others show `unknown`.

The teacher tools leave the decision to Moodle's own capability checks.
Only `moodle_assignment_submissions` answers a course where every role you
have is `student` with a note instead of asking Moodle.

## Sign-in

`moodle_login` (stdio only) signs in the way `moodlemcp login --browser`
does. Its one argument, `site`, is the Moodle's address, needed only when
the server has no site (status `needs_site`). It opens Moodle's sign-in
page in the browser and waits in the background for the `moodlemcp://`
link Moodle hands back. Its answer:

| Field | Meaning |
| --- | --- |
| `status` | `waiting` (the page is open), `signed_in`, `failed`, `needs_site` (call again with `site`), or `use_terminal` (the link cannot come back here, with the reason) |
| `site` | The site's host |
| `address` | The sign-in page, while it waits, to open by hand when no browser opened |
| `browserOpened` | Whether a browser was started |
| `message` | What to tell the user; after a sign-in, where the token and the site were saved |
| `command` | With `use_terminal`: the command to run in a terminal |

A call while it waits opens nothing new; the first call after the wait
reports how it ended, and a call after that starts a new sign-in. Details:
[login.md](login.md#from-the-chat-moodle_login).

## Discovery

`moodle_list_functions` starts with:

- the site: name, address, Moodle release and whether moodlemcp supports
  it (`support`);
- you: name and user id;
- how many functions the token may call, and whether batching is on;
- the setup (`setup`): your time zone, whether writes are on, how many
  tools are offered, the data folder's absolute path as `dataFolder`
  (when there is one), and where the token came from as `credentialSource`
  (never the token).

After an update of the site it also has `update` (`from`, the release
before it, and `firstSeen`), and `drift` when the update took away a
function or field the tools read. Any other tool that needs one of these
has a `drift` note too; tell the user that the answer may be incomplete
([moodle-versions.md](moodle-versions.md#when-the-site-is-updated)).

Every answer has `byAccess`: the functions counted by their access
(`read`, `write`, `curated`, `denied`, the values each function shows
with `detail: "full"`). By default it then answers small: `counts` of
how you can use them (`usedByTools`, `callReadonly`, `other`, adding up
to `total`) and the names in `usedByTools` (called by the curated tools
offered to you) and `callReadonly` (the other read functions
`moodle_call_readonly` may run; none when the generic call is off). The
two blocks count differently: a read function a curated tool calls is
`read` in `byAccess` and `usedByTools` in `counts`.

With `detail: "full"`, a `filter` (part of the name) or an `access` it
lists the functions instead, each marked `read`, `write`, `curated` or
`denied` (`read (curated tools only)` when this connection has the
generic call off, as with `--courses`). `curated` is a function the
generic call may not run but a curated tool calls, such as
`message_popup_get_popup_notifications` for `moodle_notifications`, or
the server itself for batching and the time zone; its reason names the
tools.

`moodle_describe_function` explains one function. `moodle_call_readonly`
runs any allowlisted read-only function. Its answer counts dropped
credential fields in `redactedKeys`. An answer above the output cap is
cut, with the bytes left out in `omittedBytes` and a `note`.

## Write tools

Only with writes allowed:

- `moodle_mark_activity_done`
- `moodle_choose` (an option or a group; see [Choose an option or
  group](#choose-an-option-or-group))
- `moodle_save_submission` (online text)
- `moodle_save_submission_files` (files from the data folder; see
  [Hand in files](#hand-in-files))
- `moodle_submit_assignment`
- `moodle_forum_post` (a reply or a new discussion; never in the
  announcements forum)

The preview warns when you posted the same text in the same place in the
last 24 hours (a send with an unknown outcome may have gone through). It
also warns when saving a submission hands it in at once (an assignment
without a separate hand-in step). A sent write answers Moodle's ids and
status only. How confirmation works:
[security-model.md](security-model.md#writes).

### Hand in files

`moodle_save_submission_files` needs writes allowed and a data folder
(`--data-dir`). It takes only files inside that folder, by their path in
it (`algo/sheet5.pdf`), never a hidden file or a symbolic link; at most 20
files of up to 250 MB each.

The preview lists every file the submission will hold after saving
(`filesAfterSaving`), each marked `new`, `replaces` (a saved file of that
name) or `kept`. Moodle replaces the whole set on every save, so
moodlemcp sends the files that stay again. What leaves the submission is
named in the warning:

- the files you name in `remove`;
- the one saved file, where the assignment takes only one.

With more files than the assignment takes, nothing is chosen for you: the
answer lists the saved files, and you name those to remove.

Number, size and file types are checked against the assignment's
settings before anything is sent, because Moodle drops files over its
limits without saying so. Type groups (such as `document`) are only named
in the warning. After saving, the submission is read again; `savedFiles`
lists what Moodle holds, with a `note` when that is not what was sent.

Online text stays as it is. A submission whose text has images inside is
refused, since saving from an app would lose them. A file that changed
after the preview is refused too. If an upload fails, the submission is
not changed.

Saving is not always handing in: with a separate hand-in step the files
stay a draft until `moodle_submit_assignment`; without one, the preview
warns that saving hands them in.

### Choose an option or group

`moodle_choose` takes the `cmid` of an activity from `moodle_choices` and
the `optionIds` you want. They are your whole answer: an option you had and
do not name is given up, and the preview says so, because someone else may
take that place at once. It refuses a full option, a closed choice and a
second answer where the choice takes none. Places are first come, first
served, so an option can fill up between the preview and your yes; then
nothing changes and you are told.

In a group choice this changes your group in the course. Whether you can
switch again later is up to the course, and Moodle does not tell
beforehand. Afterwards the tool reads the options again and reports
`yourAnswer`.

## Removed tools

| Removed | Use instead |
| --- | --- |
| `moodle_upcoming_deadlines` | `moodle_due` |
| `moodle_course_grades` | `moodle_grade_summary` |
| `moodle_grade_items` | `moodle_grade_summary` with `courseId` and `detail: "full"` |
| `moodle_site_info` | `moodle_list_functions` |

See the [ADR](adr/0001-moodlemcp.md).

## Arguments

Every tool's arguments, as its input schema declares them. None is
required unless marked; `detail` is `concise` or `full`.

| Tool | Arguments |
| --- | --- |
| `moodle_overview` | `days` (1 to 60, default 7), `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_due` | `courseId` or `course`, `days`, `overdueDays`, `only`, `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_grade_summary` | `courseId` or `course`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_admission_progress` | `courseId` or `course`, `rule`, `sheets`, `includeQuizzes`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_whats_new` | `courseId` or `course`, `hours`, `since`, `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_my_courses` | `includeHidden`, `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_my_groups` | `courseId` or `course`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_course_contents` | `courseId` or `course`, `moduleId`, `includeText`, `detail` |
| `moodle_assignments` | `courseId` or `course`, `withStatus`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_calendar_events` | `courseId` or `course`, `pastDays`, `futureDays`, `detail` |
| `moodle_forum_discussions` | `courseId` or `course` (its forums), or `forumId` or `forum: "announcements"` (with the course) for discussions; `page`, `perPage` (default 20, at most 50), `unread`, `since`, `detail` |
| `moodle_forum_posts` | `discussionId`, `detail` |
| `moodle_course_participants` | `courseId` or `course`, `roles`, `detail`, `includeContacts` |
| `moodle_quizzes`, `moodle_recordings`, `moodle_choices` | `courseId` or `course`, `detail` |
| `moodle_entries` | `cmid` (required), `query`, `from`, `limit`, `detail` |
| `moodle_quiz_review` | `quizId` (required), `attempt`, `only` (`mistakes`), `detail` |
| `moodle_course_resources` | `courseId` or `course`, `kinds`, `includePasscode`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_notifications` | `unread`, `since`, `limit`, `detail` |
| `moodle_grading_queue` | `courseId` or `course`, `groupId` or `group`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_assignment_submissions` | `courseId` or `course`, `assignmentId` or `assignment`, `groupId` or `group`, `only`, `detail` |
| `moodle_read_file` | `courseId` and `fileUrl` (required), `mode` (`outline`, `find`, `read`), `query`, `section`, `pages`, `cells`, `entry`, `continue`, `as` (`original`, `image`, `source`; `original` with `pages` sends only those PDF pages), `detail` |
| `moodle_search` | `query` (required), `courseId`, `term`, `semester`, `teacher`, `kinds` (`course`, `section`, `activity`, `label`, `page`, `discussion`, `entry`, `file`), `sort` (`relevance`, `newest`), `includeFiles`, `limit`, `detail` |
| `moodle_list_functions` | `filter`, `access` (`all`, `read`, `write`, `curated`, `denied`), `detail` |
| `moodle_describe_function` | `function` |
| `moodle_call_readonly` | `function`, `arguments` |
| `moodle_mark_activity_done` | `cmid`, `done`, `confirm` |
| `moodle_choose` | `cmid` and `optionIds` (required), `confirm` |
| `moodle_save_submission` | `assignmentId`, `text`, `confirm` |
| `moodle_save_submission_files` | `assignmentId`, `files`, `remove`, `confirm` |
| `moodle_submit_assignment` | `assignmentId`, `confirm` |
| `moodle_forum_post` | `message`; a reply: `discussionId`, optionally `replyToPostId` (default the first post) and `subject`; a new discussion: `forumId`, `courseId` and `subject`; `confirm` |
| `moodle_download` | See [Download course files](#download-course-files) |
| `moodle_graph_sync`, `moodle_graph_query`, `moodle_graph_write`, `moodle_graph_export` | See [Course graph](#course-graph) |

## Download course files

Over stdio the server offers `moodle_download` (group `local`). It is
never offered in HTTP mode, and `--deny-tools local` takes it away. It is
separate from `--allow-write`: it writes to your disk, never to Moodle.

### Where it saves

It saves into one of two places.

**The data folder** (`--data-dir`, `MOODLEMCP_DATA_DIR` or `dataDir` in
the config file; the folder must exist), without asking. Downloads go into
its `downloads` folder. The data folder is meant for everything moodlemcp
keeps on your disk: the course graph goes into its `graph` folder
([Course graph](#course-graph)), and files to hand in are read from
anywhere in it ([Hand in files](#hand-in-files)).

**A folder you approve.** `to` names an absolute folder. Without `to` and
without a data folder, the first root folder your client offers over MCP
roots (such as the project folder) is proposed.

- Before anything is written there, you are asked once. The question
  names the exact folder and the number and size of the files.
- Clients with MCP elicitation (Claude Code, Codex CLI, opencode, Cursor)
  show it as a prompt. Others (Gemini CLI) get a preview with a confirm
  token, as the write tools do; the assistant must ask you and call again
  with the token only after you agreed.
- A yes holds for that folder until the server stops; nothing about it is
  stored. No or cancel saves nothing.
- The folder must exist and be named by its real path, with no symbolic
  link on the way. It must not be the file system's root, your home folder
  or a folder above it, or a system folder (`/etc`, `/usr`, `C:\Windows`
  and the like).
- The manifest lives in that folder.

### What it saves

Files land as `downloads/<course>/<NN section>/<activity>/<file>`. A
resource with one file has no activity level; a folder's subfolders are
kept.

Selection:

- **Courses** like the other tools: `courseId`, `term`, `termFrom`,
  `termTo`, `semester`, `teacher`.
- **`subject`** matches course names first, else file, activity and
  section names. `courses[].subject` says which.
- **`kinds`**: `sheet`, `solution`, `script`, `slides`, `other`, judged by
  file, activity and section names. The most specific rule comes first:
  code, data and archives by their extension; solutions; exam practice
  (other); exam information (script); organization slides; sheets; slides;
  papers and books (other); scripts; then weak hints such as "Tutorium" or
  "Vorlesung".
- **`sections`**: numbers or parts of names.
- **`due: "week"`**: the sections of assignments due in the next 7 days.
- **`since`**: files changed since a date.

Other arguments: `into` is a subfolder (never absolute, never `..`); `to`
an absolute folder you approve; `dryRun` plans only; `markdown: false`
writes no Markdown files.

URL activities and files of other sites are listed in `links`, never
fetched.

The answer lists each file with its path relative to the data folder
(`dataFolder` gives that folder's absolute path, so a client can open a
file or its sidecar there), its status and why, the totals and the bytes. The status is one of `new`,
`updated`, `unchanged`, `kept-local-edit`, `too-large`, `not-fetched` or
`failed`. Unchanged files are listed only with `detail: "full"`. The
answer stays short over many files: it lists at most 30 files and 20
links (150 each with `detail: "full"`), and `totals`, `filesOmitted` and
`linksOmitted` count the rest. Over a limit, `limits` names them
(`fileBytes`, `files`, `totalBytes`). `markdown` counts the Markdown
files (`written`, `unchanged`, `skipped`), and `markdownSkipped` lists
the files without one and why (10, 150 with `detail: "full"`).

### Markdown files

Beside each PDF, pptx and docx file it keeps, the download writes the
file's text as `<file>.md` (`Blatt03.pdf` gets `Blatt03.pdf.md`), so a
client can search and read the text without parsing the file again. It
is made by the same reader as `moodle_read_file`:

- A header names the file, its SHA-256, its page or slide count, its
  `courseId` and `fileUrl`, and says that it was generated from the file
  and that the file is the source.
- Each page or slide starts with a marker line, `<!-- page 4 -->` or
  `<!-- slide 4 -->` (also for a page without text), so
  `grep -n "<!-- page 4 -->"` finds it. The file's outline (bookmarks,
  headings, slide titles, exercises) becomes Markdown headings.
- A page that is mostly a figure gets a line under its marker that says
  how to see it: `moodle_read_file` with `as: "original"` and `pages:
  "4"` (for a pptx or docx, the file itself), and how to save what it
  shows (`moodle_graph_write` op `figure`); once a figure of that page is
  saved, the line says to check the saved description against the page
  instead.
- A saved figure description follows its page's marker as a quote: `>
  Figure (graph), page 4, described by the assistant; the page is the
  source:`, then the text. One made from an earlier version of the file
  says so (stale). A figure of a page without a marker (a docx has none)
  goes into a section "Figures" at the end. Saving or removing a figure
  writes the Markdown file again at once (when moodlemcp wrote it and
  nobody changed it since), and every new Markdown file of the file
  carries its figures.

The manifest records each Markdown file with the SHA-256 of the file it
was made from. It is written again only when that file changed, when a
newer moodlemcp makes Markdown differently, or when it is missing. It is
never written over a file moodlemcp did not write (a `.md` you made or
changed, a file from Moodle of that name, a symbolic link), and never
from a file you changed. A file that cannot be read as text (damaged,
encrypted, over the reader's 10 MB, or slower than 30 seconds) is listed
in `markdownSkipped`; the download itself goes on. A dry run and a plan
over the limits write none.

### How it decides

- **Only what changed.** A manifest in the download folder
  (`.moodlemcp-download.json`) keeps, for each file it wrote, the Moodle
  file, its `timemodified` and size, and the SHA-256 of the bytes written.
  A file whose time and size are unchanged is not fetched again.
- **Changed files are never overwritten.** When Moodle has a new version
  of a file you changed (its SHA-256 differs from the manifest's), or of a
  file moodlemcp did not write, the new version is saved next to it as
  `name (moodle 2026-12-15).pdf` (`kept-local-edit`, `savedAs`). A file
  with the same bytes is taken over silently.
- **Limits, without asking.** At most 100 MB per file (checked on the
  stream too, whatever size Moodle names), 200 files and 500 MB per call.
  Over a limit the answer is the plan (`planOnly`, `limits`) and nothing
  is fetched; narrow the selection or use the command line. Files stream
  to disk, two at a time per server, within 10 minutes per call. Files
  left when the time runs out are `not-fetched`, and the next call goes on
  from there.
- **Safe names and paths.** Names are cleaned for Windows, macOS and Linux
  (no reserved characters or device names such as `CON`, at most 120
  bytes per part and 240 characters per path). A `/` or `\` in a Moodle
  name becomes `-` (`WiSe 2026/27` is saved as `WiSe 2026-27`); the other
  reserved characters (`<>:"|?*`) are dropped. Every Unicode space
  (no-break, narrow, em space) is a plain space, runs of spaces become
  one, and invisible characters (zero-width spaces, byte order marks,
  soft hyphens) are dropped, so a path reads as it is typed. Files saved
  under the old names by an earlier version stay where they are and are
  not fetched again: while the manifest has files below a folder's old
  name and none below its new one, that folder keeps its old name, new
  files of the course go into it too, and the answer and the manifest
  name the folders as they are on disk. A file whose name has no
  extension gets the one of its MIME type (`Skript` of type PDF is saved
  as `Skript.pdf`). Two names that differ only in case get a stable
  suffix (`a [1f2e3d4c].PDF`). Every write goes
  through Go's `os.Root` below the data folder, and any symbolic link
  inside it is refused. Each file is written to a temporary file and
  renamed into place when complete, so a cut download leaves nothing
  behind. Unicode normalization (NFC against NFD) is not done.

### From the command line

`moodlemcp download --to DIR` runs the same tool and saves into `DIR`
itself (without `--to`, into the data folder's `downloads` folder). The
selection is given as flags: `--course`, `--term`, `--term-from`,
`--term-to`, `--semester`, `--teacher`, `--subject`,
`--kinds sheet,solution`, `--sections 1,3`, `--due week`, `--since`,
`--into`, `--dry-run`, `--all` (list unchanged files too) and
`--no-markdown` (no Markdown files). It allows an
hour per run and exits with 1 when a file failed:

```sh
moodlemcp download --to ~/Uni --semester "WiSe 2026/27" --kinds sheet,solution --dry-run
```

## Course graph

With a data folder the server also offers four tools of group `graph`
(over stdio only, never in HTTP mode). They keep a course knowledge graph
in one SQLite file, `graph/moodle.db` in the data folder (mode 0600).
Without a data folder there are no graph tools.

### `moodle_graph_sync`

Reads courses into the graph, only when asked:

- courses, sections, activities and files;
- for new or changed files, their headings (outline levels 1 and 2);
- deadlines of assignments and quizzes;
- sentences of the course's own texts that name the exam (Klausur,
  Prüfung, Zulassung, Bonus, Hilfsmittel, exam, admission).

Topics come from section names and headings, folded the way
`moodle_search` folds names. The rules:

- Stripped in front: numbering and structure words ("Woche 3:", "1.2",
  "Aufgabe 1", "Übungsaufgabe 3:", "Example 2:", "Slide 4 -", "Folie 7",
  "Foliennummer 2"); at the end: a date ("(12.10.)"), a task's points
  ("(3 Punkte)", "(10 points)"), a continuation mark ("(continued)",
  "cont.", "(Fortsetzung)") and a dangling "&", "und", "and", ":", "-"
  or ",". "Task 3 (Central Limit Theorem)" becomes the name in
  parentheses.
- Not a topic: only numbering and generic words ("Einführung",
  "Literatur", "Heute", "Letztes Mal", "Slide 1", "Table of Contents",
  "TOC", "Foliennummer 1", "Example continued", "Task 1",
  "Übungsaufgabe", "Remarks"); a sheet's name
  ("Blatt 2"); a subtask line ("(a) ...", "a) ..."); a line of code or a
  formula (`f(x)`, `:-`, `=`, `[`, `]`, `|`, `{`, `}`, `;`, `->`); a
  question ("...?"); only a measurement or a number range ("20 ms",
  "0 Byte", "876 bis 885", "10 ms à 20 ms"; a name with a measurement
  stays, such as "Timeout 200 ms"); and a sentence: more than 7 words,
  more than 80 characters, a year in a name of 5 words or more, or a
  verb or pronoun of a sentence (German or English, such as "is" or
  "we").
- A number after a name stays: "Java SE 17", "Windows 10", "ISO 9001",
  "Python 3". Only "generic word + number" ("Introduction 1") and a dot
  leader ("Overview ...... 12") are dropped from a single heading.
- A file's headings are read together, since one alone does not show
  its pattern: a run of three or more headings ending in rising numbers
  after different names is a table of contents, and the page numbers go
  ("Message Definitions 129"); one word with three or more different
  numbers ("Folie 3", "Diapositiva 4", "Step 5") is a slide or step
  counter and names no topic. The same name with different numbers
  ("Java SE 11", "Java SE 17") keeps them.

`practice` ranks only what passes these rules. When a server update
changes them, the next sync runs the stored section names and headings
through the new rules once (no file is fetched for that): topics they no
longer give turn stale, trimmed names are renamed, and `recleaned` in the
answer counts both. The agent's topics, task types, tasks and links stay.
Each file keeps the rules and text reader versions its outline was read
under: a file read under older rules, or by an older reader (a fix to how
text is extracted), is read again though Moodle did not change it (within
the 30 files a call; `outlines.reread` counts them), its old headings
turn stale, and a task or link the agent anchored on one of them moves to
the file.

Courses are picked like the other tools (`courseId`, `term`, `semester`,
`teacher`). `outlines: false` skips the files. At most 30 files' outlines
are read per call; the rest follow on the next sync.

### `moodle_graph_query`

`ask` takes one of:

- `topics`: the topics of a course;
- `material`: material on a topic across courses (a topic id, or a German
  or English name);
- `overlap`: topics two or more courses cover;
- `practice`: a course's exam rules, open deadlines, and topics ranked by
  the exercises on them, with prerequisites;
- `node`: one node and its links in groups by direction, edge and kind
  of linked node (`dir`, `kind`, `nodeKind`), each with its `total`, at
  most `limit` links (default 10) and the rest counted in `more`, so a
  file's tasks show beside its many headings. Each group follows the
  document: headings and figures by page and outline order, other nodes
  by label with numbers by value ("Task 2" before "Task 10"). A figure
  node's answer adds `figure`: its `page`, `kind`, full `text`, `file`
  and `stale`;
- `search`: words of labels (SQLite FTS5, word prefixes): any of the
  words matches, nodes with all of them come first (a lone letter or
  digit alone never matches). With `courseId` or `courseIds`, only the
  nodes of those courses and the topics and task types they link to;
  without, the whole graph;
- `stats`;
- `task_types`: the task types of the tasks in `courseId` and `courseIds`
  (the same course in earlier semesters), answered per course in
  `taskTypes.courses`, because courses count points on different scales
  and their points never add up. Each course has `sheets` and `exams`,
  its documents with recorded points (the shares are taken over these),
  `noPoints`, its documents with tasks but no points, its `types` (the
  most frequent first) and its `gaps`. Each type has `tasks` and the
  figures of sheets and exams apart: `sheet` (sheets and practice
  material) and `exam` (exams and mock exams), each with `tasks`, `docs`
  (the documents they are on), the summed `points` and `share`, the
  type's mean share of such a document's points, which compares
  documents of different scales. Shares come from points only: a task
  that earns no grade (`ungraded`) or whose points nobody recorded
  (`unknownPoints`) has no share and adds nothing to its document's
  points, and a document without points has no share at all; no task
  count stands in. `gaps` lists the types the course's exams weigh at
  least twice as much as its sheets (`examShare`, `sheetShare`), only in
  a course with sheets with points; gaps are only per course. With two
  or more courses, `taskTypes.combined` averages the shares per type over
  `averagedOver`, the courses with both sheets and exams with points
  (`sheetShare`, `examShare`), so both means compare the same courses;
  each type lists its `tasks` and `courses` over every course asked. A
  type of no course in `averagedOver` has no shares there (absent, not
  0); its courses' own shares stand per course. When no course has
  both, the types have no shares and `note` says to
  compare each course's own shares. The
  default `detail: "concise"` stops there; with `detail: "full"`, each
  type of a course adds the `topics` it covers and
  up to five `examples` (each with its sheet in `in`, its `points` and
  `pointsSource`). A task's sheet is the file or activity it is in, also
  when it is anchored on a heading: two headings of one file count as
  one sheet.

It reads only the file. Deadlines (`due`) are times in your Moodle time
zone, which the last `moodle_graph_sync` read (`timezone` in the answer;
UTC with a note before the first sync). An empty `topics`, `overlap`,
`practice`, `search` or `task_types` answer carries a `note` on what to do next. For
`material`, `otherMatches` lists the other topics the name matched.

### `moodle_graph_write`

The agent's own additions, written to the file only:

- `topic`;
- `task_type`: the method a task asks for, not its wording
  ("Induktionsbeweis", "Gauß-Elimination"). Its name goes through the
  topics' rules above: "Aufgabe 2", "Beweis" or a sentence are refused;
- `task`: one task of a sheet or an exam. `from` is the sheet's file,
  activity or heading, `label` names the task ("Blatt 3, Aufgabe 2"),
  with `points`, `doc` (the document: `sheet`, the default, `exam`,
  `mock` or `practice`), `graded: false` for a task that earns no grade
  and `pointsSource` (`document` or `assignment`: where the points were
  read; with it, 0 points is a known 0, without it and without points
  the points are unknown). A task is its file's (or activity's) task of
  that label: written again, anchored on the file once and on a heading
  of it once, it is the same task, its label and properties are
  replaced, and it moves to the anchor written (`moved`). Copies that
  older versions made of one task under different anchors are merged
  into the oldest, whose id stays (`merged` counts them on a write; the
  graph file merges the rest once when it opens). A stale heading hands
  the task to its file. `type` (a task type id or name) links the task to its type
  and `topics` (topic ids or names, at most 10, needs `type`) links the
  type to its topics; a name creates the type or topic. A task has one
  type: written again with another `type`, it moves there, and
  `replaced` names the types it left. Everything is
  checked before anything is written, and the answer names the linked
  ids in `type` and `topics`;
- `link`: `covers` from material or a task type to a topic, `of_type`
  from a task to its task type, or `prerequisite_of` and `same_topic_as`
  between topics, with a `confidence` and a `reason`;
- `unlink`: only links added this way (`removed` says whether there was
  one);
- `remove`: a topic, task type or task added this way, with all its
  links (`links` counts them): `from` names it by id, or `label` by the
  name of a task type, else of a topic. Only the local file changes, a
  second `remove` answers `removed: false`, and a node a sync read from
  Moodle or derived from what it read (such as a topic of a heading) is
  refused, the refusal saying which. A topic that a sync derives too stays as the sync's;
  only the links added this way go;
- `alias`: another German or English name of a topic; `lang` (`de` or
  `en`) is required. A name that belongs to another topic (its own name or
  an alias of the shipped list) is refused: link the two with
  `same_topic_as` instead;
- `figure`: the model's description of a figure or formula on a page,
  after it looked at the page (`moodle_read_file` with `as: "original"`
  and `pages`), so later sessions reuse it instead of looking again.
  `from` is the file's node id, `page` the page (from 1), `kind` one of
  `diagram`, `graph`, `plot`, `formula`, `table`, `image`, and `text` the
  description (at most 8 KB; LaTeX, tables, Mermaid or an edge list are
  kept and shown verbatim, as plain text, never run or rendered). A page
  beyond the file's page count is refused when the count is known (from
  the Markdown file's header, else from a downloaded PDF's page tree);
  when it is unknown (the file is not downloaded), the figure is saved
  with a `note` that says so. It becomes a
  `figure` node the file `contains`, with the page, the kind and the
  file's SHA-256 when the downloads hold it; one saved without either
  takes the version of the next download or read of the file. A new
  figure answers `created: true`, the same file, page and kind written
  again replace the text (`replaced: true`), and every figure write
  answers `sidecar`: whether the file's Markdown file was written
  again. When the file changes (a download fetches other bytes,
  or a sync sees another time), its figures are marked stale, never
  deleted; the same bytes again take the mark back. Figure texts are in
  the search (`ask: "search"`), and `remove` takes a figure back.

A prerequisite that closes a cycle is refused. The prompts
`exercise_patterns` and `exam_patterns` record task types this way, one
`task` change per task with its `type` and `topics`:
sheet → task (`contains`) → task type (`of_type`) → topic (`covers`).

### `moodle_graph_export`

Writes `graph/export`:

- an Obsidian vault (`obsidian/<kind>/<name>.md`): one note per node,
  frontmatter with id, kind, course, source, stale, the Moodle link, due
  date and a task's points and exam mark, and the links as `[[wikilinks]]` in the body. Note names hold
  none of `[ ] # ^ |`, which Obsidian refuses in a link; two notes of one
  name get a stable suffix Obsidian links to (`Slide (1f2e3d4c)`). Labels
  are text: HTML or links in a Moodle name never render. Task types are in
  `obsidian/task_type/` with the tag `moodlemcp/task_type`, linked to their
  tasks and topics. A file's note lists its saved figures under
  "Figures", by page, each text in a plain code fence so Obsidian shows
  it verbatim and never renders it (Mermaid included); a stale one says
  so, and a stale figure stays in the export. A figure's own note is
  named by its file, page and kind (`Blatt3.pdf page 4 graph.md`), so the
  name stays when the text changes;
- `moodle.graphml` (Gephi, yEd, Cytoscape, NetworkX);
- `moodle.cytoscape.json` (Cytoscape.js elements);
- `moodle-mermaid.md`: one Mermaid diagram per course (task types as
  hexagons, tasks drawn as their sheet's activity), at most 300 links
  and 40,000 characters each, below Mermaid's 500 and 50,000.

`courseId` exports one course (`course-<id>.*`). `includeStale` adds what
Moodle no longer has. Due dates are in your Moodle time zone, as in the
other answers.

### How the graph behaves

- **What Moodle drops is marked stale.** What a sync does not see again
  in Moodle is marked stale (`stale: true` in answers and exports), never
  removed. Topics, task types, tasks and links the agent added survive
  every sync.
- **Topics match across courses and languages.** A topic's key is its
  folded name. A German and English alias list ships with the server
  ("Lineare Algebra" and "Linear Algebra", "Ableitung" and "Derivative",
  about 70 topics), and the agent can add names (`alias`) and
  `same_topic_as` links.
- **What the file holds.** Names, headings, links, dates, and exam-rule
  sentences of at most 240 characters from the course's own texts
  (section summaries, activity descriptions). Never a file's text, never
  forum posts, and never other people's names or tokens.
- **Changed export files are never overwritten.** A manifest
  (`graph/export/.moodlemcp-export.json`) keeps the SHA-256 of every file
  written. A file you changed is left as it is (`kept`). A file of a node
  that is no longer exported is removed only when it is unchanged.
- **Open it with any SQLite tool** (DB Browser for SQLite, Datasette,
  Python). The tables are `node`, `edge` and `alias`; `node_fts` is the
  full-text index. A symbolic link at the folder or the file is refused.

### From the command line

`moodlemcp graph sync` (with `--course`, `--term`, `--term-from`,
`--term-to`, `--semester`, `--teacher`, `--no-outlines`) and
`moodlemcp graph export` (`--format obsidian,graphml,cytoscape,mermaid`,
`--course`, `--stale`) work on the data folder:

```sh
moodlemcp graph sync --data-dir ~/Uni --semester "WiSe 2026/27"
moodlemcp graph export --data-dir ~/Uni --format obsidian
```

## E-mail addresses

Address fields of people never reach an answer. In Moodle's free text an
address is removed (`[e-mail removed]`) only when it is the address of a
participant of that course, or of a person field of the same answer; an
address an exercise or a lecture uses as an example stays. When the
participant list cannot be read, the text keeps its addresses and
`emailNote` says so. File contents are never changed. See the [security
model](security-model.md#e-mail-addresses).

## Meeting passcodes

Join links of video meetings often hold their passcode (`pwd=` and
similar parameters), and descriptions name it ("Kenncode: 123456"). Every
answer removes them by default, so they do not reach your AI provider
unasked. When you ask for a meeting's link with its passcode,
`moodle_course_resources` and `moodle_recordings` take
`includePasscode: true` and answer the link and text with the passcode.
Tokens and other credentials are removed either way.

