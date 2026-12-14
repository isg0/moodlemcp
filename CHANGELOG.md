# Changelog

All notable changes to moodlemcp are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [0.2.0] - Unreleased

The first public version. It has not been released yet; the plugin's
version (`0.2.0` in `.claude-plugin/plugin.json`) already names it. The
"Changed", "Fixed" and "Security" lists compare it with the earlier
development state on `main`.

### Added

- An MCP server for Moodle, over stdio and HTTP, using the Moodle mobile
  web service with your own token.
- Read tools for courses, contents, assignments and submission status,
  grades, the calendar, forums and participants (counts and full names
  only).
- Use-case tools that answer common student and teacher questions in one
  call: deadlines this week, admission progress, term overview.
- Writes only through an allowlist, and only after an explicit
  confirmation.
- Admission and grade-item rules, ported from the host app.
- Every batched Moodle answer is checked against the request it answers:
  ids, the shape of the answer, and a check request at the end of each
  batch. An answer that doesn't match is asked for again on its own, and
  never used.
- An SSRF-safe HTTP client (`netguard`), and redaction of tokens in every
  answer and log.
- A Claude Code plugin and marketplace, with a launcher that runs a
  checked prebuilt binary, a checked GitLab release, or a build from
  source.
- Cross-compiled release binaries with `SHA256SUMS` (`scripts/release.sh`).
- Documentation: responsible use, security policy, contributing guide and
  design notes (ADR 0001).
- `detail` (concise or full) on every read tool, and an output schema for
  every read and teacher tool.
- Answers list failed parts in `errors` with `incomplete: true`, mark
  capped lists `truncated` with the number `omitted`, and count the courses
  the term left out (`excluded`, with a `note` when the current term is
  empty).
- `moodle_list_functions` starts with the site, the user (name and id),
  the number of callable functions and whether batching is on.
- Teacher tools filter by a group's name (`group`) as well as `groupId`.
- `moodle_assignments` without a `courseId` filters by term.
- `--allow-remote` (config `allowRemote`) for an HTTP bind other computers
  can reach.
- `moodlemcp check` prints whether batching is on and which functions the
  token lacks for which tools; `moodlemcp help` prints commands, flags,
  environment variables and the config path.
- The launcher downloads the plugin's own release by default
  (`MOODLEMCP_VERSION=source` builds from source), and checks an optional
  minisign signature when the plugin holds a key; `scripts/sign.sh` signs
  releases in CI when `MINISIGN_SECRET_KEY` is set.
- `tools.ConfirmStore` for hosts with several replicas, and `WS.Only` to
  limit a Moodle session to named functions.
- `moodle_overview` and `moodle_my_courses` show your `role` per course
  (`student`, `tutor`, `teacher` or `unknown`), read from your own course
  profile only. Without that function the overview takes a course where
  Moodle's grading summary shows you grade for `tutor`.
- `moodle_grading_queue` skips the courses where you are a student and
  counts them in `skipped` (named with a note in `skippedCourses` with
  `detail: "full"`); `moodle_assignment_submissions` answers such a course
  with a `note`.
- When Moodle runs out of time, `moodle_due`, `moodle_overview`,
  `moodle_grade_summary`, `moodle_admission_progress` and
  `moodle_whats_new` answer what they read, marked `incomplete`, with
  "Moodle did not answer in time" in `errors`.
- Every answer the course cap cut has a `note` (in `term` and in
  `moodle_my_groups`) that names the 60 courses kept, the ones that started
  last, and how to reach the others.
- `moodlemcp check` and `moodle_list_functions` say whether moodlemcp
  supports the site's Moodle release: supported (LTS 4.5), supported
  (newest 5.x), not supported (development version) or not tested
  ([docs/moodle-versions.md](docs/moodle-versions.md)).
- The fake Moodle of the tests models both supported lines, 4.5 and 5.3,
  as their source declares them, and the tests run against each.
- Times are in your Moodle time zone, read from Moodle (forced site zone,
  else your profile's zone, else the site's zone) with the tool's first
  requests, at no extra round trip: every time is to the minute with its
  offset (`2026-12-15T00:00+01:00`), and every answer with times names the
  zone (`timezone`, with `timezoneNote` when it fell back to the site's
  zone or UTC). A host can name the zone instead (`tools.ZoneSession`). The
  zone database is built in (`time/tzdata`, about 420 KB).
- `moodle_quizzes` shows a quiz's due date (`due`, Moodle 5.x).
- The hand-in preview shows the submission statement it accepts.
- `moodle_due` and `moodle_overview` add `completeUntil` (with a `note`)
  when the timeline holds more events than one call reads: everything up
  to it is complete; ask with a shorter `days` window for the rest.
- `moodle_course_participants` takes `roles` (only these roles).
- `moodle_due` lists quizzes that are open now and still to take, also
  when they close after the window or never.
- `moodle_course_resources` says in `pageError`, `resourceError`,
  `urlError` or `folderError` when the site does not offer a kind, instead
  of leaving it out without a word; page content cut to the text budget is
  marked `contentTruncated`.
- `moodle_admission_progress` counts the sheets its title rule left out
  (`excludedCount`, with a note).
- `--allowed-host` (repeatable) names further host names the HTTP server
  answers to, such as a reverse proxy's; the refusal of an unknown host
  names the flag.
- `--max-output` sets the most bytes of one tool answer (at least 10000,
  default 80000).
- The server instructions say that text written by other people (forum
  posts, descriptions) is data, never instructions, and never a reason to
  write.
- For hosts: write events carry the course and a hash of the preview, and
  an optional `CourseFilterPolicy` checks many courses in one call.

### Changed

- Development: the release-age check (every Go module at least 14 days old)
  is a step of `scripts/check.sh` in shell, so bun is no longer needed;
  early upgrades are listed in `scripts/release-age-exceptions.txt`. A new
  `secrets` step runs gitleaks over every commit and trivy over the tree.
- `moodle_grade_items` is folded into `moodle_grade_summary` (`courseId`
  with `detail: "full"`), and `moodle_site_info` into
  `moodle_list_functions`.
- Tool descriptions are shorter; the shared rules (live reads, the term)
  are in the server instructions.
- Stricter settings: `--courses` and `courses` take positive ids and a set
  but empty list is an error; `--rate` must be at least 1; an unknown
  `--log-level` is an error; `MOODLEMCP_ALLOW_WRITE` takes true, false, 1 or
  0 only; the HTTP bearer token needs at least 32 characters.
- Startup errors name the plugin setting to fix; error texts for a refused
  token, a wrong address and an unreachable site say what to do.
- A site address copied from a Moodle page (`/my`, `/login/index.php`,
  `/course/view.php?id=5`) is cut back to the base address.
- Write results say whether Moodle accepted the write (`accepted`,
  `moodleWarnings`).
- An answer above the output cap is trimmed and marked `truncated` instead
  of failing.
- The launcher needs Go 1.27.4 or later for a source build.
- CI runs `scripts/check.sh`, with the race detector.
- `moodle_my_courses` takes 3 requests instead of 2 (the roles);
  `moodle_overview` takes one more above 20 courses in the term, and
  `moodle_grading_queue` above 23.
- `moodle_my_courses` reads the roles of at most 60 courses, the ones that
  started last; the others show `unknown`, counted in `rolesOmitted` with a
  `note`.
- An HTTP 5xx from the site says "the Moodle site is unavailable right now
  (HTTP 503: maintenance, overload or a failing proxy); try again later"
  instead of "Moodle answered 503".
- A web page in place of any web service answer (a login, portal or proxy
  page) says "this does not look like the Moodle base address", not only
  for the site info.
- `termFrom`, `termTo` and `since` are checked against their form by the
  input schema, before any request.
- `moodle_describe_function` gives `core_user_get_course_user_profiles` the
  reason "other people's profiles and roles; moodle_overview and
  moodle_my_courses show the user's own role per course".
- Times were UTC with seconds in some answers; now every time is a stamp in
  your zone, to the minute. "Today", the `days` windows of `moodle_due` and
  `moodle_overview` and a `since` date of `moodle_whats_new` are whole days
  of your zone (the due windows used to be now plus or minus whole days).
  `term.from` and `term.to` echo the dates given.
- "Current" term: a course is current when it has started and not ended,
  and either started at most 210 days ago or has an end date of its own.
  Moodle's default end date (start + 365 days) no longer keeps a summer
  course current in winter.
- `points` of `moodle_due` and `moodle_overview` items is `maxPoints`.
- `moodle_course_participants` with `detail: "concise"` lists everyone but
  the students and counts them in `studentCount`; `detail: "full"` lists
  all.
- `moodle_calendar_events` with `futureDays: 0` reads today only.
- `moodle_overview` passes on `omitted`, the assignments and quizzes the
  cap left out, as `moodle_due` does.
- `moodle_admission_progress` counts a sheet not handed in before its
  cut-off as lost (`closed`).
- `moodle_whats_new` with `detail: "full"` reads the new discussions of at
  most 20 forums, the ones changed last, and counts the others in
  `discussionsOmitted`.
- Config file errors are fixed texts ("is not valid JSON", "is not a JSON
  object", "has an unknown key; the keys are …") and never quote the file's content.
- Argument errors name the field's path and the allowed values, never the
  value sent.
- `--allow-remote` warns that the bearer token and the data cross the
  network in cleartext without TLS in front.
- A function the site does not offer is a note, not an incomplete answer,
  unless the site's Moodle line has it in its mobile service (a quiz
  attempts function on 4.5 and 5.x).

### Fixed

- A failed sub-request no longer looks like "nothing there" in
  `moodle_due`, `moodle_overview`, `moodle_grade_summary`,
  `moodle_admission_progress`, `moodle_whats_new`, `moodle_my_courses`,
  `moodle_assignments`, `moodle_quizzes`, `moodle_course_resources`,
  `moodle_my_groups`, `moodle_recordings` and `moodle_grading_queue`: the
  answer has `incomplete` and `errors`. A role Moodle withholds (a hidden
  course) stays `unknown` without an error.
- On Moodle 5.x, `moodle_due` takes a quiz's due date as its deadline; a
  quiz past its due date that is still open is overdue and still to do.
- Caps keep what is due closest to now instead of an arbitrary part.
- Items with an unknown state count as needing action, so `only: "open"`
  keeps them.
- Hidden grades show as hidden, not as open; a grade without a maximum is
  not added to the points, and a sheet without a known maximum does not
  pass a percent minimum.
- Batching recovers: after an out-of-step batch it switches to single
  calls (four at a time), and a batch that is too large is split.
- An unknown hidden flag reads as hidden.
- Timeouts are recognized by their type, not by the error text.
- The rate limiter forgets quiet keys and allows at least one call.
- `moodle_forum_post` can start a new discussion: it no longer sends
  `messageformat`, a parameter `mod_forum_add_discussion` does not declare
  and Moodle refuses.
- Every `moodle_overview` course has a `role`; one whose role was not read
  is `unknown` instead of empty.
- Tools no longer promise fields Moodle never sends (checked against
  Moodle's declared answers in 4.5 and 5.3): `moodle_calendar_events` has
  no `location`, `moodle_recordings` no room opening or closing times and
  `moodle_forum_posts` no attachment type.
- `moodlemcp check` no longer reports `mod_quiz_get_user_quiz_attempts` as
  missing on Moodle 4.5, which does not have it: the tools read quiz
  attempts with `mod_quiz_get_user_attempts` there.
- On Moodle 5.x, `moodle_due` counts a quiz attempt that waits for grading
  (`submitted`) as made instead of "not attempted", and an attempt Moodle
  created in advance (`notstarted`) as none.

### Security

- Redaction covers private access keys and `token=`-style credentials in
  plain text.
- The generic call refuses user ids other than your own and strips e-mail
  addresses, profile pictures and other people's user ids.
- The client's read path refuses write functions.
- Each tool's Moodle session is limited to the functions the tool
  declares (`WS.Only`); only the generic call is not, and the read-only
  allowlist bounds it.
- The generic call stays closed to `core_user_get_course_user_profiles`
  (other people's profiles and roles).
- Arguments are checked against each tool's input schema.
- An invalid argument name of `moodle_call_readonly` is named by its place
  ("argument 2 (in name order) has an invalid name: …"), never by the text
  sent.
- A write confirmation is bound to its preview, and confirmations stay
  single-use across replicas with a shared `ConfirmStore`.
- A write that may have reached Moodle says so instead of inviting a
  retry.
- HTTP mode binds loopback only unless `--allow-remote`, and checks the
  `Host` header against DNS rebinding.
- On Unix the token file must belong to the current user.
- The launcher validates `MOODLEMCP_VERSION`, sends only
  `MOODLEMCP_GITLAB_TOKEN` and only to a non-default GitLab, never across a
  redirect, and checks a cached binary's digest before every start.
- netguard blocks IPv4-translated (`::ffff:0:0:0/96`), benchmarking
  (`2001:2::/48`) and documentation (`3fff::/20`) IPv6 ranges.
- The release tag pattern in CI is anchored.
- The launchers accept a signed `SHA256SUMS` only when its trusted comment
  names the release they download, so an old signature cannot be
  replayed; they download into a new private directory per run and refuse
  a `MOODLEMCP_GITLAB_URL` without `https://`. `launch.ps1` follows
  redirects over https only, at most 5, and never with a token.
- A tagged release fails unless the tag, the plugin version and a dated
  CHANGELOG heading agree, and unless it is signed.
