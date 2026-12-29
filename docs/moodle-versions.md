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

## When the site is updated

An update rarely breaks a tool loudly: a field that was renamed is just
missing, and the answer is thin without an error. So moodlemcp notes which
of the fields it reads each Moodle version of your site sent, and of which
type, and compares a version with the one before it. It tells you when

- a function a tool uses is gone and moodlemcp knows no other for it,
- a field Moodle always sends is never there any more,
- a field has another type.

The tools that need such a function or field then carry a `drift` note in
their answers. `moodlemcp check` prints an `Update:` and a `Changed:`
line, and `moodle_list_functions` has `update` and `drift`. A note means
that an answer may be incomplete; look for a newer moodlemcp.

A field needs evidence on both sides, at least 3 answers with 5 entries
before and after the update, so a note can take a few calls to appear. An
update from before moodlemcp first saw the site is not noticed. New
fields, and differences within one version, are not reported.

The notes are in `config.drift.json` next to the config file: the site's
address, its releases with the days they were seen, the functions offered,
and names, types and counts of fields. They hold no contents of answers.
Remove the file to start again.

`moodlemcp check --releases` also compares the site with Moodle's newest
releases. It asks GitHub for the list of release tags, and says nothing
about you or your site there. Without the flag no such request is made.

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
| `mod_quiz_get_quizzes_by_courses` | no due date | adds `duedate` (0: none): after it the quiz is late, though it may stay open until its close time | `moodle_due` takes the due date as the quiz's deadline (window, sorting, `due`) and marks a quiz past it but still open as overdue and still to do; without one it keeps the close time; `moodle_quizzes` shows it as `due` |
| `mod_assign_list_participants` | parameters up to `tablesort` | adds the optional `marking` | does not send it |
| `mod_chat_get_chats_by_courses`, `mod_survey_get_surveys_by_courses` | in core | not in core (the activities left core in 5.0) | only the generic call names them; a 5.x site offers them only with the plugin installed |

5.3 also adds answer fields moodlemcp does not read (for example
`candisplay` and `lang` of course modules, `initials` of participants,
`markerfeedback` of a submission's feedback, and the standard course
module fields of forums), and builds
`core_course_get_course_module`'s answer from the standard course module
fields, where `section` becomes an optional section id; moodlemcp reads
neither.

## The user's time zone

Read in both lines' source (the same in 4.5.17 and 5.3.2; 5.3 paths under
`public/`):

- `core_webservice_get_site_info` names no time zone
  (`webservice/externallib.php`).
- Moodle's own rule is `core_date::get_user_timezone`
  (`lib/classes/date.php`): `$CFG->forcetimezone` when it is not 99, else
  the user's `timezone`, else for 99 `core_date::get_server_timezone`: the
  site's `$CFG->timezone`, or for 99 or empty the server's PHP default.
- `core_user_get_users_by_field` (mobile service, `lib/db/services.php`)
  returns the profile's `timezone` ("Timezone code such as
  Australia/Perth, or 99 for default", `user_description` in
  `user/externallib.php`). The details come from `user_get_user_details`
  (4.5: `user/lib.php`; 5.3: `\core\user::get_user_details`,
  `lib/classes/user.php`), which leaves `timezone` out when it is empty or
  in `$CFG->hiddenuserfields` for a user without
  `moodle/user:viewhiddendetails`, the own profile included.
- `tool_mobile_get_config` (mobile service,
  `admin/tool/mobile/db/services.php`) with section `locationsettings`
  returns the settings `timezone` and `forcetimezone`
  (`admin/tool/mobile/classes/api.php`), as name and value (`PARAM_RAW`).

moodlemcp asks both with the tool's first requests (its own user id only)
and applies Moodle's rule; see docs/use-cases.md for the fallbacks.

## Other checked fields

- `mod_assign_get_assignments` declares `submissionstatement`
  (`VALUE_OPTIONAL`, formatted HTML) and sends it only when the assignment
  requires a statement (`mod/assign/externallib.php`); the hand-in preview
  shows it.
- `gradereport_user_get_grade_items` declares `scaleid` as required but
  fills it with the grade item's outcome id
  (`grade/report/user/classes/report/user.php`, `$gradeitemdata['scaleid']
  = $gradeobject->outcomeid`), and declares no grade type. moodlemcp does
  not read it; it tells a scale item by its formatted range instead, which
  Moodle fills with the scale's words (`grade_format_gradevalue_real` in
  `lib/gradelib.php`, 4.5 and 5.3).
- `mod_assign_get_submission_status` declares `lastattempt.submissionsenabled`
  (`PARAM_BOOL`); the admission's closed-sheet check skips an assignment
  that takes no submissions.
- The forum's post exporter declares `author.id` (`PARAM_INT`, null when
  the forum hides it) and `mod_forum_get_forum_discussions` declares
  `userid` (the user who started the discussion); the forum write previews
  read them to warn of a duplicate post.
- `core_enrol_get_users_courses` declares `visible` (0: hidden from
  students) beside `hidden` (the user's dashboard); moodlemcp reads both.
- `core_group_get_activity_allowed_groups` (`cmid`, an optional `userid`
  that moodlemcp never sends) answers the groups of an activity the user
  may see; the teacher tools resolve a group's name to its id with it.
- The default course end date is the start plus `moodlecourse/courseduration`
  (`admin/settings/courses.php`, default `YEARSECS` = 31 536 000 seconds,
  `lib/moodlelib.php`; used as `usergetmidnight(time()) + courseduration` in
  `course/lib.php`); the term rule ignores an end date within a day of it.
- Course, section, module, forum and event names and discussion subjects
  pass through `format_string` (4.5 and 5.3), which writes `&` as `&amp;`.
  moodlemcp decodes these HTML entities, so the answers and the search
  use the plain names.
- `core_course_get_contents` with the `cmid` option (4.5 and 5.3) answers
  every section with its summary, and only the module in its own section.
  `moodle_course_contents` with `moduleId` keeps only that section.

## Functions and fields of the study features

Read in both lines' source (4.5.17 and 5.3.2, the same in both; 5.3 paths
under `public/`); the fake Moodle declares each with these parameters.

- `core_course_get_courses_by_field` with `field` `ids` and a
  comma-separated `value` (`PARAM_SEQUENCE`), at most 30 courses per
  request, in a batch: `categoryname`, `contacts` (the course contacts,
  the teachers by default through `$CFG->coursecontact`; only `fullname`
  is read), `format`, `startdate` and `marker` (the highlighted section)
  (`course/externallib.php`, `get_course_public_information` plus the
  fields for a user who may enter the course). The `semester` and
  `teacher` filters, `teachers` in the answers and the section dates use
  it; an answer about a course not asked for is dropped.
- `mod_forum_get_forums_by_courses`: `istracked`, and `unreadpostscount`
  only for a forum the user tracks (`forum_tp_count_forum_unread_posts`);
  `type` `news` is the announcements forum.
- `mod_forum_get_forum_discussions`: `numunread` (0 when the forum is not
  tracked for the user) and `starred`; Moodle lists pinned, then starred
  discussions first.
- Read tracking counts only posts newer than `$CFG->forum_oldpostdays`
  days: `forum_tp_count_forum_unread_posts` takes posts older than that
  cutoff as read (`mod/forum/lib.php`, line 4524 in 4.5.17, 4521 in
  5.3.2). So `unread` never lists an older post, and
  `moodle_forum_discussions` with `unread` says so in a `note`. The
  default of 14 days is Moodle's admin setting, which is not in the
  source extracts this was checked against (unverified there).
- `message_popup_get_popup_notifications` with `useridto` (always the
  user's own id), `newestfirst` 1, `limit` and `offset`: `notifications`
  with `useridto`, `subject`, `text` (`message_format_message_text`),
  `contexturl`, `contexturlname`, `timecreated`, `timeread` (null while
  unread), `component` and `eventtype`, and `unreadcount`. The function
  only selects (`message/output/popup/classes/api.php`): reading marks
  nothing read. A notification addressed to anyone else is dropped. It is
  in the mobile service, a curated read only: the generic call refuses
  every `message` function.
- `core_course_get_contents`: each file of an activity's `contents` has
  `timecreated` and `timemodified` (`PARAM_INT`), and
  `contentsinfo.lastmodified` is the latest `timemodified` of the
  module's files (computed even with `excludecontents`); `moodle_search`
  dates its hits with them. A module's `contextid` tells
  `moodle_read_file` which files belong to the course. No line declares
  dates for a section: in the weekly format section n is the n-th week
  from the course start (`course/format/weeks/lib.php`,
  `get_section_dates`); other sections get dates only from their names.
  A delegated section (a subsection) has `component` (`mod_subsection`)
  and `itemid` set (`course/externallib.php`, 4.5.17 and 5.3.2); it is
  no week of the weekly format, so moodlemcp gives it no week dates, only
  dates from its name.
  A course with relative dates starts at the user's enrolment, which the
  answer cannot tell.
- The `*_by_courses` functions of pages, resources, folders, links and
  quizzes, and `mod_assign_get_assignments`: `intro`, for a page its
  `content`, and `timemodified` where declared; `moodle_search` reads them.
- Search hits on a section link `course/section.php?id=<section id>`, the
  section's own page since Moodle 4.4 (both supported lines have it).
- Files: `webservice/pluginfile.php/<contextid>/<component>/<filearea>/...`
  reads the token with `required_param`, which takes POST before GET
  (`lib/classes/param.php`), so moodlemcp sends it in the POST body. The
  service must allow file downloads (`downloadfiles`, as
  `moodle_mobile_app` does). Errors come as JSON (`error`, `errorcode`;
  `AJAX_SCRIPT`), a missing file also with HTTP 404
  (`send_file_not_found`); a file comes with `Content-Disposition`
  (`send_file`, `lib/filelib.php`) and an error without, which is how
  moodlemcp tells a course's JSON file from an error answer.
- `moodlemcp login`: `login/token.php` (`public/login/token.php` in
  5.3) takes a POST of `username`, `password` and `service`
  (`moodle_mobile_app`) and answers `token` and `privatetoken`, or
  `error` and `errorcode`. Checked in 4.5.17 and 5.3.2: `login/token.php`
  throws `enablewsdescription`, `servicenotavailable`,
  `restoredaccountresetpassword`, `sitemaintenance`, `noguest`,
  `usernotconfirmed`, `passwordisexpired` and `invalidlogin`; the
  `core_external\util::generate_token_for_current_user` it calls
  (`lib/external/classes/util.php`, `public/lib/...` in 5.3; lines
  343 to 446 in both) throws `missingrequiredcapability`,
  `usernotallowed`, `invalidtimedtoken`, `invalidiptoken` and
  `cannotcreatetoken`. moodlemcp maps every one of them to its own text,
  answers any other code (a plugin's, a later line's) with a general text
  that points to the token page, never shows Moodle's message, and does
  not even decode `privatetoken`.
- `moodlemcp login --browser`: `admin/tool/mobile/launch.php`
  (`public/admin/tool/mobile/launch.php` in 5.3) takes `service`,
  `passport`, `urlscheme` (`^[a-zA-Z][a-zA-Z0-9-\+\.]*$`; a site may force
  its own scheme) and `confirmed`. After the sign-in it calls
  `generate_token_for_current_user` (so the same errors, on Moodle's page)
  and builds `<scheme>://token=` with the base64 of
  `md5($CFG->wwwroot . passport) ":::" token`, plus `":::" privatetoken`
  for a fresh login over https of a user who is not a site admin (line
  110 in 4.5.17, 102 in 5.3.2). With `confirmed=1` it shows a page with
  that link instead of only redirecting. A token is
  `md5(uniqid(rand(), true))`, 32 hex characters (`util.php` line 416 in
  both). moodlemcp compares the md5 with the site address it was given
  (lower-case host, no default port, no trailing slash) and its own
  random passport, takes the token only in that shape and drops the
  private token. Without a fresh login and with the site's login type not
  "browser" or "embedded browser", `launch.php` refuses with
  `pluginnotenabledorconfigured`; signing out first makes the login fresh.

## Fields Moodle does not send

Reading the declarations showed three fields moodlemcp used to promise
but no Moodle line declares, so no site ever sent them; they are gone:
`location` of `core_calendar_get_calendar_events` (only the action events
have one), the opening and closing times of
`mod_bigbluebuttonbn_get_bigbluebuttonbns_by_courses`, and the type
(`mimetype`) of forum post attachments.

## What was not checked

- These checks used extracts of each line's source that do not hold
  every file. Not checked there: whether `pluginfile.php`
  refuses a section file whose context is another course's
  (`lib/filelib.php`; `moodle_read_file` itself accepts a section file
  only for a section id of the named course); whether the files of a page
  module's `contents` (its `index.html` and the files it embeds) are only
  the page itself (`moodle_search` reads the page's content field and
  takes none of a page module's files as a course file).

- The PHP that fills an answer: the declarations bound what Moodle
  sends, but not which declared optional fields a site fills.
- Plugins outside Moodle core, and functions only the generic call
  reaches (moodlemcp passes their answers through without decoding
  them); each of those is declared in 4.5 core, and in 5.3 core except
  the two above.
- Live sites: these checks read the source. A live check against a real
  site of each line is still to come.
