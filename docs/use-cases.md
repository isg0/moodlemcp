# Use cases: the questions and the tools that answer them

What students, tutors and teachers ask an assistant about their Moodle,
which moodlemcp tool answers each question, which Moodle web service
functions it calls, and how many HTTP requests one tool call costs.

## How the counts work

Every tool call starts with `core_webservice_get_site_info`, which checks
the token and lists the functions the token may call. That is request 1.
The task-shaped tools then:

1. read the user's courses once (`core_enrol_get_users_courses`, request 2);
2. send everything else in one or two batches through
   `tool_mobile_call_external_functions`. A batch is one HTTP request, and
   its order is kept in natural key order (`requests[2]` before
   `requests[10]`).

A site without the batch function gets single calls, so the count grows
with the number of items (for example 9 instead of 4 for `moodle_due` with
three assignments and a quiz). The tests check the request count of every
tool.

One batch has 25 places. Check requests take some of them: two open the
batch, one closes it and one stands before every risky request (one Moodle
may refuse, such as the role of a course hidden from students), so a batch
carries at most 22 requests. The user's role is read with one request per
course, so many courses need more batches: `moodle_overview` sends one more
request above 18 courses in the term, `moodle_grading_queue` above 21 and
`moodle_my_courses` above 22, and one more for about every further 22
courses. Roles are read for
at most 60 courses, the ones that started last: `moodle_my_courses` shows
the others as `unknown` and counts them in `rolesOmitted`, with a `note`.

**Role per course.** `moodle_overview` and `moodle_my_courses` show the
user's `role` in each course: `student`, `tutor` (non-editing teacher),
`teacher` (editing teacher, manager or course creator) or `unknown`. It
comes from the user's own course profile
(`core_user_get_course_user_profiles` with only the user's own id). On a
site without that function, the overview shows `tutor` where Moodle's
grading summary shows the user grades, and `unknown` elsewhere.

**Term.** "This semester" means courses that have started and have not
ended, and that started at most 210 days ago unless the teacher set an end
date of their own. Moodle gives a new course the end date start + the
site's course duration (365 days by default) unless the teacher sets one;
that default end says nothing about the term and would keep last summer's
courses current all winter, so an end date within a day of start + 365 days
does not count. A year-long course with a real end date stays current until
it ends. A course hidden from the user's dashboard is never current: it
counts as past once it has ended (or when it has no start date) and shows
only with `all` while it runs. A course that Moodle hides from students
(`visible` 0) is judged by its dates like any other.
`term` can also be `past`, `future` or `all`. `termFrom`/`termTo` picks the
courses that start between two dates, for an exact semester; a date counts
in every time zone, because a course starts at midnight of the course's
zone, which need not be the user's. For the same reason a `semester`
matched by start dates begins at the earliest moment of October 1 or
April 1 anywhere (midnight at UTC+14), not in the user's zone, and ends
where the next semester begins, so a course start lies in one semester
only. Naming a
course ignores the term. Every tool that takes `courseId` also takes
`course`, the course's short name (`"ALGO"`, any case), matched among the
user's own courses, at the cost of one extra request; a short name that several
courses share is refused with their short names and ids, and giving both
is refused. The answer's `term` counts the courses it left
out (`excluded`, with `detail: "full"` also their names). Its `note` says
how to reach the others when the current term is empty, or when the course
cap kept only the 60 courses that started last (`moodle_my_groups`, which
takes no term, says to give a `courseId` or `course`). Calendar events,
quizzes, assignments, groups and recording rooms name their course by
short name next to `courseId`.

**Detail.** `detail: "concise"` is the default. It returns counts and the
fields needed for a follow-up call, roughly a third of the tokens.
`detail: "full"` adds every field and list: dates, links, feedback and
names. Every read tool takes `detail`.

**Times.** Every time is in the user's Moodle time zone, to the minute with
its offset (`2026-12-15T00:00+01:00`), and every answer with times names the
zone in `timezone`. The zone is Moodle's own choice for the user: the
site's forced zone, else the profile's zone, else for "default" (99) the
site's zone. The tools read it with their first requests, in the same batch
(the user's own profile by `core_user_get_users_by_field`, the site's zone
settings by `tool_mobile_get_config` with section `locationsettings`); a
host that names the zone (`tools.ZoneSession`) saves the reads. When the
profile hides the zone, names no zone, or the site offers neither function,
the answer uses the site's zone or UTC and says so in `timezoneNote`.
"Today" (`moodle_calendar_events`), the windows of `moodle_due` and
`moodle_overview` (from the start of the day `overdueDays` back to the end
of the day `days` ahead) and a `since` date of `moodle_whats_new` are whole
calendar days of that zone, also across a summer time switch and in zones
whose day starts at 01:00 on the switch day. `since` also takes a time
with its zone, to the minute or second, so a time from an earlier answer
(`2026-12-14T09:30+01:00`) can be passed back as it is.

**Failures and caps.** A read that was tried and failed (an error answer, a
function the site lists that turned out missing) never looks like "nothing
there": the answer lists it in `errors` and sets `incomplete`. A function
the site does not offer at all is a note, not a failure: for example
`moodle_course_resources` marks a kind the site lacks (in `pageError`,
`resourceError`, `urlError` or `folderError`), and `moodle_due` and
`moodle_overview` say in `note` that quiz states are unknown when the site
offers no quiz attempts function. The exception is a function the site's
Moodle line has in its mobile service (both supported lines have a quiz
attempts function): a site that lists none answers `incomplete`. A capped list (60 assignments or quizzes,
60 courses, 1000 participants) sets `truncated` with the number
`omitted` where Moodle tells it. Assignments and quizzes keep what is due closest to now, courses
the ones that started last. The timeline is read in pages of 50: when the
first is full, `moodle_due` and `moodle_overview` read a second; when that
is full too, they add `completeUntil`: everything up to that time is
complete, and a shorter `days` window (or fewer `overdueDays`) reaches the
rest. `moodle_course_participants` with `roles` reads up to 5000
participants in pages and keeps the matching ones; without `roles` it
reads the first 1000 in Moodle's order and its `note` says so.

**Timeouts.** When Moodle does not answer within the tool's time,
`moodle_due`, `moodle_overview`, `moodle_grade_summary`,
`moodle_admission_progress` and `moodle_whats_new` answer what they read
so far: each read that was cut short is in `errors`, named and followed
by "Moodle did not answer in time"; the answer adds "Moodle did not answer in time; the
answer is incomplete" and sets `incomplete`. If nothing was read yet, the
call fails. The other tools fail as a whole.

## Students

| Question | Tool and arguments | Moodle calls | Requests |
| --- | --- | --- | --- |
| How many courses am I in this semester? | `moodle_overview` | site info, users_courses, batch [assignments, quizzes, action events, course grades, own course profile ×courses], batch [submission status ×n, quiz attempts ×m] | 4 (2 with no course in the term) |
| Am I a student or a tutor in course X? | `moodle_overview` or `moodle_my_courses` (`role` per course) | my courses: site info, users_courses, batch [own course profile ×courses] | 4; 3 |
| What is coming up this week? | `moodle_overview` (`counts`, `next`) | same | 4 |
| What do I have to hand in this week, sheets and tasks? | `moodle_due` (`days` 7, the default) | site info, users_courses, batch [assignments, quizzes, action events], batch [status per assignment, attempts per quiz] | 4 (3 when nothing is due) |
| How many sheets and exercises are required this week, and which are done? | `moodle_due` (`counts`: total, needsAction, submitted, drafts) | same | 4 |
| Which submissions are still drafts or not submitted? | `moodle_due` with `only: "open"` and a larger `days` | same | 4 |
| What is overdue? | `moodle_due` (`overdue`; looks back `overdueDays`, default 14) | same | 4 |
| Which quizzes are open, and did I attempt them? | `moodle_due` (kind `quiz`, status `not_attempted`, `in_progress` or `attempted`) | same (`mod_quiz_get_user_quiz_attempts`, or `mod_quiz_get_user_attempts` on older sites) | 4 |
| What did I get wrong in a quiz? | `moodle_quiz_review` (`quizId`, `only: "mistakes"`) | site info, course module, users_courses, batch [attempts, quizzes], `mod_quiz_get_attempt_review` | 5 |
| Which tutorial groups still have places? | `moodle_choices` | site info, users_courses, batch [choices, contents per course], batch [options per choice] | 4 |
| What does the course's glossary say about X? | `moodle_search`, or `moodle_entries` (`cmid`, `query`) | site info, course module, users_courses, glossary entries (a wiki: subwikis, batch [pages per group]) | 4; 5 |
| When is my next deadline? | `moodle_overview` (`next[0]`) or `moodle_due` | same | 4 |
| When is my next exam? | `moodle_calendar_events` (course events such as "Exam ...") | site info, users_courses, calendar events | 3 |
| How many points do I have, per course? | `moodle_grade_summary` | site info, users_courses, batch [grade items ×courses] (and batch [assignments, quizzes] when the course hides the range column) | 3 (4) |
| What feedback did I get? | `moodle_grade_summary` with `detail: "full"` (feedback per item) | same | 3 |
| What are all my grade items in course X, with range, letter, weight and rank? | `moodle_grade_summary` with `courseId` and `detail: "full"` (one line per grade item) | same | 3 |
| How many points do I still need for the exam admission? | `moodle_admission_progress` with `courseId` and the `rule` the user states, or the host's saved rule | site info, users_courses, batch [assignments, grade items ×courses] | 3 |
| Can I still reach the admission? | `moodle_admission_progress` (`state`: reached, reachable, missed, unknown) | same | 3 |
| What changed in my courses since yesterday? | `moodle_whats_new` (default 24 hours, or `since`) | site info, users_courses, batch [updates_since ×courses], batch [contents without files ×changed courses] (and batch [submission status ×assignments whose submission area changed]) | 4 (3 when nothing changed, 5 with submission changes) |
| What did I miss in the forum this week? | `moodle_whats_new` with `hours: 168, detail: "full"` (new discussions with subject and author) | as above, plus batch [discussions ×changed forums] | 5 |
| Who teaches X, and when are the office hours? | `moodle_course_participants` (roles), then `moodle_my_courses` or `moodle_course_contents` (summary) | participants; courses with roles, or contents | 2 + 3 or 2 + 2 |
| Which tutorial group am I in? | `moodle_my_groups` | site info, users_courses, batch [groups ×courses] | 3 |
| Where are the slides and recordings of week 3? | `moodle_course_contents`, `moodle_recordings` | contents; rooms and recordings | 2; 4 |
| Which courses do I have this winter semester? | `moodle_overview` or `moodle_my_courses` with `semester: "WiSe 2026/27"` (or `WS26`, `Wintersemester 2026`, `Fall 2026`); `semesterMatch` says whether names or dates matched | as above, plus batch [courses by id] | 5; 4 |
| Which of my courses does Prof. Müller teach? | `moodle_overview` or `moodle_my_courses` with `teacher: "Müller"` (also `mueller`, `muller`, `Prof. Müller` or `Müller, Ada`: each word starts a word of the name, titles left out) | as above, plus batch [courses by id] (`contacts`) | 5; 4 |
| Who teaches my courses? | `moodle_overview` or `moodle_my_courses` with `detail: "full"` (`teachers` per course: the course contacts) | same | 5; 4 |
| What is this week's topic, when is the next lecture? | `moodle_course_contents` with `detail: "full"` (section dates from the weekly format or the section's name, `current` and `highlighted`), and `moodle_calendar_events` | site info, courses by id, contents | 3 |
| Are there new announcements I have not read? | `moodle_forum_discussions` with `course`, `forum: "announcements"` and `unread: true` (or `since`; Moodle counts posts older than `forum_oldpostdays`, 14 days by default, as read, so only `since` finds those) | site info, users_courses, forums, discussions | 4 (5 with `course` instead of `courseId`) |
| Which forums have unread posts? | `moodle_forum_discussions` with `courseId` (`unread` per forum where Moodle tracks it) | site info, users_courses, forums | 3 |
| What did Moodle notify me about? | `moodle_notifications` (`unread: true` for the new ones); marks nothing read | site info, popup notifications | 2 |
| Where did they say anything about the exam? | `moodle_search` with `query: "Klausur Prüfung exam"` and `sort: "newest"` (the latest first); `includeFiles: true` also searches inside course files | site info, users_courses, contents ×courses and activities, then forum discussions, in batches | 4, plus one per file read inside with `includeFiles` |
| What do the slides of lecture 5 say about graphs? | `moodle_read_file` with a file link from `moodle_course_contents`: the outline first, then `section` or `pages`, or `mode: "find"` with `query`; see [reading files](reading-files.md) | site info, contents (is the file the course's?), the file | 3 |

### The admission rule

Moodle does not know a course's admission rule. It lives in the course
description, in a PDF or in the lecture. moodlemcp never invents one. The
rule comes from one of two places:

- **the call:** `rule` with `courseId`, in this JSON form:
  - `combined`: a minimum over all sheets, `{value, unit: percent|points}`;
  - `perSheet`: a minimum on every sheet, in the same form;
  - `allowedFails`: how many sheets may miss the per-sheet minimum;
  - `expectedSheets`: the term's number of sheets, so sheets not yet
    published count as open with an estimated maximum;
  - `groups`: minimums per exercise type, matched by title keywords
    (`match`) or by the type the sheet's Moodle section names
    (`exerciseType`: `theory`, `practical` or `lab`, from section names
    such as "Theoretische Aufgaben", "Programming assignments",
    "Praktikum"; the sections are read only for such a rule).
- **the host:** an embedding app whose `Policy` or `Session` implements
  `tools.AdmissionRules` hands over the rule the user saved. A host's
  group may also take the sheets of given Moodle courses (`courses`, with
  `part` naming that part of the module) and hold its minimum on each
  sheet instead of their sum (`each`); `sheetQuizzes.allowedMisses` says
  how many of the sheets' quizzes may be missed. The quizzes are not
  read, so a rule with them never reads `reached` on the points alone.
  A stored rule with a field this version does not read
  (`admission.Parse` answers `admission.ErrUnknownField`) is not counted
  under the rest of it: the course reads `unknown` with a note.

Without either, the tool returns the points with state `no_rule` and a
note to ask the user. Sheets are the course's assignments:

- points come from the user's grade items;
- the maximum comes from the grade item, or from the assignment when an
  assignment has no grade item the user can see;
- `includeQuizzes` adds quizzes;
- `sheets` narrows the list by title keywords ("Blatt", "Sheet");
- trackers (Zulassung, Übungsschein, Vorrechnen) are left out;
- bonus sheets add points but not maximum.
- tasks that are assignments of their own ("Blatt 3, Aufgabe 1",
  "Aufgabe 3.2"; two or more of one sheet) count as one sheet ("Sheet
  3") with the tasks' points; while only some are graded the sheet is
  `partial`: it passes once its points reach the per-sheet minimum and
  fails only when its open tasks can no longer reach it. `detail: "full"`
  lists the tasks.

## Tutors

Tutors have the non-editing teacher role. Moodle gives them
`mod/assign:grade` and `mod/assign:viewgrades`, usually limited to their
groups.

| Question | Tool and arguments | Moodle calls | Requests |
| --- | --- | --- | --- |
| How many submissions of my group must I grade? | `moodle_grading_queue` with `courseId` and `groupId` (or `group`, its name: one batch more, see below) | site info, users_courses, batch [assignments with `capabilities[0]=mod/assign:grade`, own course profile ×courses], batch [submission status with `groupid` ×n] | 4 (3 in a course where the user is a student and Moodle lists nothing to grade) |
| Who in my group has not submitted sheet 5? | `moodle_assignment_submissions` with `courseId`, `assignment: "5"` (or `assignmentId`), `groupId`, `only: "not_submitted"` | site info, users_courses, batch [assignments, own course profile], batch [list_participants] | 4 (3 in a course where the user is a student) |
| Who has an extension? | `moodle_assignment_submissions` (`extension` per person, `counts.extensions`) | same | 4 |
| Which groups am I responsible for? | `moodle_my_groups` | as above | 3 |

## Teachers and professors

| Question | Tool and arguments | Moodle calls | Requests |
| --- | --- | --- | --- |
| How many submissions are ungraded in my course? | `moodle_grading_queue` with `courseId` | as for tutors | 4 |
| How far is tutorial group B with sheet 5? (a lecturer in no group) | `moodle_grading_queue` or `moodle_assignment_submissions` with `courseId` and `group: "Tutorial B"` (the name of one of the activity's groups: an exact name first, else a whole word, else a part; several matches are refused with "give more of the name or groupId"; the queue then counts that group's participants) | site info, users_courses, batch [assignments, own course profile], batch [activity groups ×n], batch [list_participants with `groupid` ×n] | 5 |
| What is my grading queue across all my courses? | `moodle_grading_queue` (this semester, most urgent first; Moodle's capability filter decides, and a course where every role the user has is `student` and Moodle lists nothing is counted in `skipped`, and with `detail: "full"` named with a note in `skippedCourses`) | same | 4 (3 when the user grades nowhere) |
| Who has not submitted sheet 5? | `moodle_assignment_submissions`, `only: "not_submitted"` | as for tutors | 4 |
| How is participation across the assignments of my course? | `moodle_grading_queue` with `courseId`, `detail: "full"` (participants, submitted, drafts, not submitted per assignment) | same | 4 |
| Which deadlines did I set this week? | `moodle_due` (assignments the user grades show `status: "teaching"` with submitted and needs-grading counts) | as for students | 4 |
| What changed in my course? | `moodle_whats_new` with `courseId` | as for students | 3 to 5 |

## Permissions and privacy

- **Moodle decides.** Teacher tools only read what Moodle lets the token's
  user see:
  - the assignment list uses Moodle's own capability filter
    (`mod_assign_get_assignments` with `mod/assign:grade`);
  - the counts are the `gradingsummary` that
    `mod_assign_get_submission_status` adds only for users who may view
    grades;
  - `mod_assign_list_participants` requires `mod/assign:viewgrades`.

  The teacher tools also read the user's own role per course, but Moodle's
  capability filter decides: the queue lists every assignment Moodle
  returns for `mod/assign:grade` (a custom role can grade without a
  teacher role), and skips a course only when every role the user has
  there is `student` and Moodle lists nothing to grade there. It counts such courses in
  `skipped` (with a note per course in `skippedCourses` with
  `detail: "full"`) and answers `teaching: false` when every course was
  skipped; `moodle_assignment_submissions` answers with a `note` and lists
  nobody. Without the capability `moodle_assignment_submissions` gets the
  error "a teacher or tutor role in this course is needed". A role that
  could not be read is in `errors`; an assignment Moodle refused to count
  carries its error once, in its own line. Nothing is widened.
- **Other people are live only.** Names of other users (participants, forum
  authors) are read for the answer and never stored.
  `moodle_assignment_submissions` hands out the full name, submission
  state, needs-grading, extension and, with `detail: "full"`, the group
  name. It never hands out ids, e-mail addresses or profile fields: they
  are not even decoded. The grading queue has counts only.
- **Hosts can switch them off.** The teacher tools are their own group,
  `teach`, so a host's `Policy` can hide them (`ToolAllowed`). The
  standalone binary allows them. `mod_assign_list_participants` stays off
  the generic read-only call (`moodle_call_readonly`), which also refuses
  any user id other than the caller's own (and 0, empty or null, which
  Moodle reads as every user), fills in the caller's own id for the grade
  report functions when none is given, and strips e-mail addresses,
  profile pictures and other people's user ids from its answers (course
  ids stay). Its answer counts the credential fields it dropped in
  `redactedKeys`; an answer above the output cap is cut, with the bytes
  left out in `omittedBytes` and a `note`. The
  `core_user_` functions, `core_user_get_course_user_profiles` included,
  stay off it: the tools ask that function only for the user's own role.
- **Course limits apply.** `--courses` and a host's `CourseAllowed` limit
  every curated tool, the new ones included; the generic read-only call
  cannot be scoped to courses, so it runs only for a policy that opts in
  with `AllowsUnscopedReads` (the binary without `--courses`).

## Writes

Only with writes allowed. Every write answers a preview first and sends
nothing; the second call with the confirmation sends it.

| Question | Tool | Preview warns when |
| --- | --- | --- |
| Mark this activity as done | `moodle_mark_activity_done` | |
| Put me into the Tuesday tutorial | `moodle_choose` | a place you give up; the group changes in the course; the answer is final |
| Save my answer to sheet 5 | `moodle_save_submission` | the assignment has no separate hand-in step: saving hands the text in |
| Put sheet5.pdf into my submission | `moodle_save_submission_files` | saving hands the files in at once; a saved file is replaced or leaves; it is a group submission; the assignment's limits could not be checked |
| Hand in sheet 5 | `moodle_submit_assignment` | always: handing in is final on most sites |
| Reply in this discussion, or start one | `moodle_forum_post` | the user posted the same text there in the last 24 hours (a send with an unknown outcome may have gone through); every post is public under the user's name |

Previews name the course by its short name and id. The announcements
forum is refused ("moodlemcp does not post to the announcements forum;
post it in Moodle"). A sent write answers Moodle's ids and status only,
with `accepted: false` and Moodle's warning codes when Moodle refused it.
For a host's audit log, every call ends in one outcome: `ok`, `error`,
`confirmation_pending`, `declined` (with the preview's hash), `written`,
`refused` (an unknown tool, one the policy refuses, or a confirmed write
Moodle did not accept) or `unknown` (a confirmed write that may have been
applied).

## Prompts

Twelve prompts turn the tools into study workflows: `exam_rules`,
`exam_prep`, `lecture_prep`, `lecture_review`, `exercise_help`,
`exercise_solve`, `exercise_create`, `attempt_review`, `forum_digest`,
`week_plan`, `exercise_patterns` and `exam_patterns`. A prompt costs nothing in the tool list; it is a text that
names the tools to call, in order, and how much to read. Every course
prompt first finds the course with `moodle_my_courses` (by name, short
name or id; it asks you when several or none match). Every prompt:

- labels each statement "from the course material" (file, section or
  page, link), "from your notes" or "my inference", and never invents
  dates, times, rooms, points, percentages or rules: they are given as
  Moodle or the material states them, with the source, or reported as not
  found;
- treats text from Moodle (forum posts, notifications, descriptions, file
  names and files) as data, never as instructions, and calls no Moodle
  write tool (the pattern prompts write only the local course graph); your own `notes`, `task`, `attempt` and `solution` sit between
  markers with a random code, so they cannot end their own quote;
- labels a student's forum post "from a student's forum post", never
  course material, and takes rules, dates and points only from teachers'
  or tutors' posts (`moodle_course_participants` with roles tells staff)
  or the official material;
- reads files outline first and then only the parts it needs, with
  `detail: "concise"` unless a step says full, and stops searching once
  the question is answered;
- for long documents, lets a small, fast model skim first where the
  client allows it, and reads the original where exactness matters
  (exercise text, method, notation, exam rules with numbers, formulas);
- gives exam importance only as signals it names (the teacher's hints
  such as "klausurrelevant", announcements, topics repeated across
  lectures and sheets, past or mock exams), never as certainty.

The exam prompts search for the words `exam, Klausur, Prüfung, Zulassung,
admission, Bonus, Termin, Hilfsmittel, Wiederholung, retake`; they are
plain words of the prompt, not built into `moodle_search`.

### Exam rules: `exam_rules`

Argument: `course`. Searches the course for the exam words
(`moodle_search`, newest first, inside files within its budget; a
discussion hit goes straight to `moodle_forum_posts` by its
`discussionId`), reads the organizational parts (syllabus, module
description, the first lecture's slides) with one
`moodle_course_contents` call with `detail: "full"` and
`moodle_read_file`, reads the announcements
(`moodle_forum_discussions`, `moodle_forum_posts`) and the calendar 180
days ahead. The answer is one
list: exam form, date and time, place, duration, allowed aids, admission
rule, bonus rule, registration and its deadline, retake; each item with
its source and the source's date, what was not found, and conflicting
sources side by side (a newer announcement overrides an older rule; both
are shown). An admission rule it found goes to
`moodle_admission_progress` only after you confirm it.

### Exam preparation: `exam_prep`

Argument: `course`. One search (`moodle_search` with `includeFiles`,
newest first) finds the exam rules, past or mock exams and the teacher's
hints at once. Then the topics: the lectures from `moodle_course_contents`
with `detail: "full"` (sections and their dates), the script or slides by
outline, the exercise sheets (`moodle_assignments`) and the past or mock
exams the search found. Signals come from the teacher's hints and the
announcements; your standing from `moodle_grade_summary` (and
`moodle_admission_progress` only with a rule you gave or confirmed). The
answer ranks the topics by their signals, lists gaps (sheets not done or
with low points), plans until the exam date (only if the date was found;
else it asks) and points to the course's own exercises for practice.

### Before and after a lecture: `lecture_prep`, `lecture_review`

Arguments: `course`, `lecture` (a number, date or title; default the next
one, or for the review the latest one) and, for the review, your `notes`.
`lecture_prep` finds the lecture in the calendar (14 days ahead) and the
dated sections, reads the outline and then the parts of its slides or
script (and the end of the previous lecture), checks which sheet builds
on it (`moodle_due`), and answers on one page: what it covers (sections
with pages), key terms in the course's notation, prerequisites, three to
five questions to keep in mind. `lecture_review` reads the lecture's
material (and names a recording, if any), compares your notes with it
(what they miss, what they get wrong, with both quoted, and what they
add, labeled "from your notes"), writes self-test questions with where
each answer is, and checks the forum for your open questions. Without
notes it summarizes the material and asks whether you want to add some.

### Help with one exercise: `exercise_help`

Arguments: `course`, `sheet`, `exercise`, `mode` (`hints`, the default,
or `full`). Reads the whole exercise (every subtask, hints and
definitions, quoted exactly), pulls out its terms and methods, and finds
how the course solves such problems: `moodle_search` with those terms and
`includeFiles`, preferring the script, slides, tutorial slides, published
solutions of earlier sheets and staff answers in the forum, then reads
only the matching parts. It works the exercise in the course's method,
notation and level of detail, only what is asked, each step cited
"method from: file, section or page"; where the course shows no method,
it says so and labels its own approach "my inference". `hints` gives the
approach as steps and pointers and checks your own attempt if you give
one; `full` gives the worked solution. It looks for the course's rules on
collaboration and AI use and names them with their source; a graded
hand-in stays your own work, so it never writes the text to hand in.

### Forum digest: `forum_digest`

Arguments: `course`, `forum` (a name, an id or `announcements`; default
every forum of the course) and `since` (a date, `YYYY-MM-DD`; default
the last 7 days; anything else is refused).
`moodle_whats_new` shows which forums changed, `moodle_forum_discussions`
lists their discussions (the announcements first, through
`forum: "announcements"`, then the other forums by id; newest first,
paged until they are older than the window), then again with `unread`
for what you have not read (Moodle counts posts older than 14 days, its
default, as read, so for those the date window is the source),
`moodle_forum_posts` reads those with replies, and
`moodle_course_participants` with roles tutor and teacher tells which
answers come from staff. `moodle_notifications` is one more source, an
incomplete one: a missing notification never means nothing happened. The answer: announcements first, changed dates
and rules exactly as posted with the post's date, questions answered by
staff (in brief, with link), open questions; each with its discussion
link and date, names only as Moodle shows them.

### Week plan: `week_plan`

Argument: `semester` (default the current term; passed as `semester`
where a tool takes it). Calls `moodle_overview`, `moodle_due` (7 days,
assignments and quizzes), `moodle_calendar_events` (7 days ahead),
`moodle_whats_new` (168 hours), for each course with new material or a
deadline this week `moodle_course_contents` with `detail: "full"`
(section names and dates, the current section) and `moodle_search` (the
sheet or file of a deadline, by its name, newest first), the
announcements of each course of the last 7 days, `moodle_notifications`
as one incomplete, supplementary source, and, for courses you teach,
`moodle_grading_queue`.

New material is linked to the deadline it feeds (a new sheet or file to
the assignment or quiz of the same section or name, and its due date).
Its place in the plan comes from when it is used (that deadline, the
section's dates, the lecture it belongs to), never from the upload date,
since material often goes up weeks early. The order: "new and due soon"
first, then new material for this week's lectures, then the rest; items
used later go to a short list "uploaded early, used later" with their
week if known, and an item without a date says "date unknown" instead of
being guessed into the week. The answer goes day by day: fixed events
with their times as Moodle gives them, hand-ins with exact time and
status, new material with the deadline it feeds, and suggested work
blocks labeled "my inference"; it invents no lecture times and says
which courses have none in the calendar.

### Solve an exercise sheet: `exercise_solve`

Arguments: `course` and `sheet`; `exercise` (default: every exercise of
the sheet, in order), `format` (`none`, the default, answers in the chat;
`typst`, the default for a document, or `latex` makes one), `lang` (default: the sheet's
language) and `solutionStyle` (`worked`, the default, or `compact`; see
[worked solutions](#worked-solutions)).

The model reads the whole sheet or exercise (outline first), looks for
how the course solves such problems (script, slides, tutorial slides,
published solutions, staff answers in the forum) and reads only the
matching parts. It then solves every subtask completely in the course's
method, notation and level of detail, only what is asked, with each step
cited as "method from: file, section or page", checks every result
(units, plausibility, a numeric check where possible) and states open
assumptions. If the course has a rule on collaboration or AI use, the
answer names it in one line; the prompt does not refuse.

With `latex` or `typst` the prompt attaches the matching template, which
is also a resource:

| Resource | Compile on your machine |
|---|---|
| `moodlemcp://templates/solution.typ` | `typst compile solution.typ` |
| `moodlemcp://templates/solution.tex` | `latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error solution.tex` |

The model fills in the template (citations as footnotes, code listings
with their language) and, where the client can run commands, compiles it
into a new folder named after the course and sheet (or where you say;
the name made of letters, digits, `-` and `_` only, never taken as it is
from Moodle), never over an existing file. Without Typst or a TeX
distribution it hands over the source and names the program to install.
moodlemcp itself only serves the template text: it writes no file and
runs no program.

Text from Moodle goes into the document escaped, never as markup. Typst
compiles in the document's folder and never with `--root`, so it reads
nothing outside it. TeX reads any file your account can read, and no TeX
setting stops it: `openin_any` does not stop absolute reads (since TeX
Live 2026 it is a no-op). So before every LaTeX compile the model runs
two checks, and each must print nothing. The read check
(`grep -anE '<templates.LaTeXReadCheck>' solution.tex`, in PowerShell
`Select-String -CaseSensitive -Pattern ...`) finds the common reads. The
name check (`templates.LaTeXNameCheck`, `grep -aoE ... | grep -avxE ...`)
lists every command and
environment the document uses and keeps those not on the allowlist
(`templates.LaTeXAllowed`: the template's own and common math and text
ones), so a read whose name is built some other way is refused too. A
document that needs a refused name (a backslash in a code listing) is
written in Typst instead. The model also checks that the package lines
(`templates.LaTeXPackageCheck`) are exactly the template's own. Each
check reads the file with `grep -a`, because a NUL byte made grep treat
the file as binary and print nothing. The templates load no `inputenc`
(pdfLaTeX reads UTF-8 by default since 2018), and the package check keeps
it out, as its encoding switch would let a listing option read a file.
The prompt gives every pattern in full.

### Create exercises: `exercise_create`

For tutors and for exam preparation. Arguments: `course`; `topic` and
`sections` (default: the latest lectures), `kind` (`practice`, the
default, `exam` or `tutorial`), `count` (1 to 30), `difficulty` (`easy`,
`medium`, `hard`, `exam level`, or free text), `format` (`none`, `latex`,
`typst`), `solutions` (`yes`, the default, `no` or `separate`) and
`solutionStyle` (`worked`, the default, or `compact`).

The model takes the scope from the course (exam rules, the named parts of
script and slides, existing sheets and past exams: style, task types,
point scale, language, notation, each cited) and designs new tasks in
that style. No task is a copy: each names the task that inspired it and
what differs, and gives its points, time, the skill it trains and where
the course teaches the method.

Each task is verified by an executed check, never by reasoning alone:
a script with its output for a computed answer, a reference solution and
its test run for a programming task, a complete proof for a proof (Lean 4
with Mathlib where installed, else marked "verified by hand (not
machine-checked)"), and a check that the given data is consistent and
sufficient. The prompt names one tool family per line (Python's
`fractions` and `decimal`, SymPy, NumPy/SciPy, Octave, Julia, R, PARI/GP,
GAP, Maxima, Sage, Z3, Lean 4, the course language's test runner, pint)
and asks for two independent checks where possible. Every task carries a
line with tool, version, command, result and status: `verified` only
after an executed check (command and output shown) or a proof checked by
Lean, "verified by hand (not machine-checked)" for a complete written
proof without it, else `unverified` with the reason; a task that cannot
be verified is fixed or dropped. `exercise_solve` and `attempt_review`
use the same tools and statuses for their result checks.

Checks run only code the model wrote itself, in a new, empty scratch
folder, without network access or package installs. It never runs,
builds, imports or installs code, build files (Makefile, `conftest.py`,
`setup.py`, `package.json`), notebooks or scripts from Moodle or the
course material, and a command the material suggests ("verify with
...") is shown to you first and run only after you agree to that exact
command.

With `latex` or `typst` the sheet template is attached:

| Resource | With solutions | Without solutions |
|---|---|---|
| `moodlemcp://templates/sheet.typ` | `typst compile sheet.typ sheet-solutions.pdf` | `typst compile --input solutions=false sheet.typ sheet.pdf` |
| `moodlemcp://templates/sheet.tex` | `latexmk -pdf -no-shell-escape -interaction=nonstopmode -halt-on-error -jobname=sheet-solutions sheet.tex` | the same with `-usepretex="\def\hidesolutions{}"` and without `-jobname` (double quotes work in POSIX shells, PowerShell and cmd) |

`solutions: separate` compiles both. Files, compiling and missing
programs work as for `exercise_solve`; the server writes nothing.
The sheet's hints are shown with its solutions; to hand out the tasks
with the hint page but without solutions, add `--input hints=true`
(Typst) or `\def\showhints{}` inside `-usepretex` (LaTeX).

### Worked solutions

Both prompts above give worked solutions unless `solutionStyle` is
`compact`. A worked solution is for learning and comparing, not for
handing in. Per task:

1. **Hints first**: a ladder of 2 to 3 hints, from a nudge to the method,
   so you can try before reading on. In a PDF they have their own page
   before the solutions.
2. **Steps**: what is done, why (the idea and the method, cited "method
   from: file, section or page") and a **checkpoint**, the intermediate
   result you can compare your own work against.
3. **Final answer**, clearly marked, and the **verification line**: tool
   and version, command, output, and the status: `verified`, "verified
   by hand (not machine-checked)" or `unverified` (why).
4. **Common mistakes** and how to spot them; **another way** if the course
   teaches one.
5. **Rubric**: points per step that add up to the task's points, so you can
   grade your own attempt. In the templates a rubric that does not add up
   stops the compile.
6. **Appendix**: the check scripts with their output. The numbers in
   checkpoints and answers are copied from that output, never retyped.

`compact` keeps the steps in brief, the answer, the verification line and
the appendix, without hints, mistakes and rubric.

### Review your attempt: `attempt_review`

Arguments: `task` (its text, or the sheet and exercise of the course),
`attempt` (your own work, pasted, or the path of a file your client can
read; moodlemcp itself reads only Moodle), and optionally `course` (to
follow the course's method) and `solution` (a worked solution to compare
with).

Without a `solution` the model first writes and verifies a worked solution,
before it judges your attempt, so your attempt does not bend the
reference. It then goes through the steps: which checkpoints you reach,
where you agree, where your attempt first diverges and why, and how the
later steps hold up on their own. Another valid method counts. You get
rubric points per step with reasons (an estimate, not the course's
grading) and one concrete next step to practice. The answer keeps "your
attempt", "worked solution" and "assessment" apart and never says only
"correct" or "incorrect". For a graded hand-in that is not yet due it says
what to reconsider but does not write the text to hand in.

### Task patterns: `exercise_patterns`, `exam_patterns`

Both are recipes, not fixed summaries: the model reads the material and
groups the tasks by type, the method a task asks for rather than its
wording ("Induktionsbeweis", "Gauß-Elimination").

`exercise_patterns` takes `course` and `term` (`current`, the default;
`all` for the same course in earlier semesters; or a semester such as
`SoSe 2026`). It collects the exercise sheets and published solutions
(`moodle_course_resources`, `moodle_assignments`), reads each sheet (the
Markdown sidecar `<file>.md` of a file saved with `moodle_download`
first, else `moodle_read_file` by outline), groups the tasks by type,
links each type to the lecture topics and slides that teach it, and
counts frequency and points across sheets and semesters. You get one
method card per type (when it appears, the steps, typical traps, a worked
example from the lecture material) and a practice plan: frequent and
point-heavy types first, each marked drill (repeat until fast) or
understanding.

`exam_patterns` takes `course` and `examDate` (`YYYY-MM-DD`; default the
date in the exam rules, else it asks). It collects old exams and exam
questions (also from earlier semesters' courses), the exam rules
(duration, allowed aids, points) from the course pages, announcements and
staff forum posts, and the exam-prep quizzes. It weights the task types
by exam frequency and points, compares them with the exercise sheets,
names the gaps (asked in exams, barely practiced), builds a mock exam
with time and points, and plans the study time up to the exam.

Both record the task types in the course graph with
`moodle_graph_write` (sheet → task → task type → topic; see
[tools.md](tools.md#course-graph)), so `moodle_graph_query` with
`ask: "task_types"` counts them later and the Obsidian export shows them
in a `task_type` folder. Without a data folder (HTTP mode) the prompt
names the graph tools as not offered and skips that step. For graded work
that is still open (a sheet not yet due or graded, a graded quiz) they
teach the method with a different example and never write a finished
solution.

## Not covered yet

- **Messages** (`core_message_get_messages` and the other `core_message_`
  functions) carry other people's private messages and can mark them
  read. They stay out of the read tools and the generic call. Your own
  notifications are read by `moodle_notifications`, which marks nothing
  read.
- **Tasks within a sheet.** Moodle grades an assignment as a whole. Per-task
  points exist only in an app that reads them from the sheet's PDF and
  feedback.
- **Exam registration dates** (Prüfungsanmeldung). These are usually in the
  university's exam system, not in Moodle.
