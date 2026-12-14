# Moodle versions

## Policy

moodlemcp supports two Moodle lines:

- the current LTS (long-term support) line, where most universities
  stay: 4.5 today;
- the newest stable 5.x line, where sites upgrade to next: 5.3 today.

Development versions (`main`, `dev`, alpha and beta builds and release
candidates) are not supported. moodlemcp still runs against them, but
their answers may differ. Other stable lines (4.4, 5.0 to 5.2) are not
tested; most functions are the same there, but nothing guarantees it.
When Moodle releases a new LTS or a new stable line, the supported lines
move with it: the line list in `moodle/versions.go`, the fake Moodle's
lines in `internal/testmoodle` and the table below change together (a
test keeps the code and this table in step).

`moodlemcp check` and `moodle_list_functions` say what the site runs,
from its site info, with no network lookup:

| Site release | Verdict |
| --- | --- |
| 4.5.x | `Moodle 4.5.17: supported (LTS 4.5)` |
| 5.3.x | `Moodle 5.3.2: supported (newest 5.x)` |
| a `dev`, `alpha`, `beta` or `rc` build | `Moodle 5.4dev: not supported (development version)` |
| any other line | `Moodle 4.4.9: not tested` |

## Tested lines

| Line | Why | Tested release | Source read |
| --- | --- | --- | --- |
| 4.5 | LTS 4.5 | 4.5.17 | `v4.5.17` |
| 5.3 | newest 5.x | 5.3.2 | `v5.3.2` |

"Source read" is the tag of
[moodle/moodle](https://github.com/moodle/moodle) whose source the
checks below were made against (4.5.17: version 2024100717.00 on
`MOODLE_405_STABLE`; 5.3.2: version 2026100502.00 on `MOODLE_503_STABLE`,
where the code lives under `public/` since 5.1).

## How moodlemcp is checked against a line

- **Parameters.** For every function moodlemcp calls, the parameters
  each line declares (in the function's `*_parameters()`, found through
  `lib/db/services.php` or the plugin's `db/services.php`) are the fake
  Moodle's signatures (`internal/testmoodle/params.go`). The fake refuses
  an unknown parameter, a missing required one or a non-integer integer
  as Moodle does, and a test fails when the code sends one.
- **Answers.** Moodle sends only the fields a function declares in its
  `*_returns()` (or the exporter it uses): `clean_returnvalue` drops the
  rest. A test (`moodle/declared_test.go`) walks every field the code
  decodes and fails on one that is not in the table of declared fields
  read from both lines' source.
- **Both lines.** The fake Moodle answers as 4.5 by default and as 5.3
  with `testmoodle.NewLine(t, testmoodle.Line53)` or
  `MOODLEMCP_TEST_MOODLE=5.3`; `scripts/check.sh test` runs the tests of
  the packages that use the fake once for each line.

## Differences between 4.5 and 5.3

Only these differences touch moodlemcp. Every other function it calls
declares the same parameters in both lines, and every other field it reads is
declared in both.

| Function | 4.5 | 5.3 | What moodlemcp does |
| --- | --- | --- | --- |
| `mod_quiz_get_user_quiz_attempts` | does not exist | exists (since 5.0); reports the states `submitted` (handed in, waiting for grading) and `notstarted` (created in advance) | uses it where the site has it, else `mod_quiz_get_user_attempts`; counts `submitted` as an attempt made and `notstarted` as none; `check` does not report it missing when the older function is there |
| `mod_quiz_get_user_attempts` | the attempts function | deprecated; reads `submitted` as `finished` and `notstarted` as `inprogress` | the fallback for 4.5 |
| `mod_quiz_get_quizzes_by_courses` | no due date | adds `duedate` (0: none): after it the quiz is late, though it may stay open until its close time | `moodle_due` takes the due date as the quiz's deadline (window, sorting, `due`) and marks a quiz past it but still open as overdue and still to do; without one it keeps the close time |
| `mod_assign_list_participants` | parameters up to `tablesort` | adds the optional `marking` | does not send it |
| `mod_chat_get_chats_by_courses`, `mod_survey_get_surveys_by_courses` | in core | not in core (the activities left core in 5.0) | only the generic call names them; a 5.x site offers them only with the plugin installed |

5.3 also adds answer fields moodlemcp does not read (for example
`candisplay` and `lang` of course modules, `initials` of participants,
`markerfeedback` of a submission's feedback, and the standard course
module fields of forums), and builds
`core_course_get_course_module`'s answer from the standard course module
fields, where `section` becomes an optional section id; moodlemcp reads
neither.

## Fields Moodle does not send

Reading the declarations showed three fields moodlemcp used to promise
but no Moodle line declares, so no site ever sent them; they are gone:
`location` of `core_calendar_get_calendar_events` (only the action events
have one), the opening and closing times of
`mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses`, and the type
(`mimetype`) of forum post attachments.

## What was not checked

- The PHP that fills an answer: the declarations bound what Moodle
  sends, but not which declared optional fields a site fills.
- Plugins outside Moodle core, and functions only the generic call
  reaches (moodlemcp passes their answers through without decoding
  them); each of those is declared in 4.5 core, and in 5.3 core except
  the two above.
- Live sites: these checks read the source. A live check against a real
  site of each line is still to come.
