# ADR 0001: moodlemcp, a Moodle MCP server for two hosts

- Status: accepted (work in progress)
- Date: 2026-12-12

## Context

A student wants an assistant to have live access to the whole of their
Moodle through the Moodle mobile web service, including forums and other
people's posts that must never be stored, and later to act in Moodle for
them. That access should work on a laptop as a standalone server, and
inside an app that embeds the Go packages, with that app's grants.

## Decision

### One library, two hosts

The repository is a Go module (`github.com/isg0/moodlemcp`) with no global
state:

- `moodle`: the web service client (form encoding in natural key order so
  `requests[10]` follows `requests[9]`, batching through
  `tool_mobile_call_external_functions` with a fallback to single calls,
  every batch answer checked against its request (the function's shape,
  the assignment, course, cmid, quiz or discussion it names, and a canary
  that must come back last; an answer out of step is asked again on its
  own and dropped if it still names another entity), lenient decoding, the read and write allowlists, redaction).
- `netguard`: the SSRF-safe HTTP client.
- `tools`: the registry. A `Tool` has a name, description, JSON schema,
  annotations and a `Handler(ctx, Session, Policy, Request)`.
  - `Session` gives the site URL and a token source.
  - `Policy` decides which tools and courses a caller gets
    (`ToolAllowed`, `CourseAllowed`). It is also the hook for grants,
    rate limits (`BeforeCall`) and the audit log (`AfterCall` with an
    `Event`).
  - `Registry.Call` adds what every call needs: the timeout, the output
    cap, token redaction, fixed error texts and the write confirmation.
- `mcpserver`: serves a registry over stdio or stateless Streamable HTTP
  with a `Resolver` that maps a request to its Session and Policy.
- `cmd/moodlemcp`: the standalone binary with `StaticSession` and
  `StaticPolicy`.

The app will import `tools` and `mcpserver`, implement `Session` (its
sealed stored token, the connection id) and `Policy` (grant scope, unit
courses, its limiter, its audit table), and mount
`mcpserver.HTTPHandler(reg, resolver, opts)` at `/mcp/moodle`. Its
replicas must share `tools.Options.ConfirmKey` and one
`tools.Options.ConfirmStore` (see the addendum of 2026-12-14).

### Curated tools, plus discovery instead of one tool per function

The server has 16 read tools that cover what a student asks about, and
two teacher tools (see the addenda). They shape Moodle's answers (text instead of HTML, no ids of other users, files
without tokens) and batch their requests.

Three discovery tools cover the long tail: `moodle_list_functions`,
`moodle_describe_function` and `moodle_call_readonly`. The last one runs
only functions on the read-only allowlist, and deny words and prefixes
beat the allowlist. Mapping each of Moodle's hundreds of functions to a
tool would flood the client's context and bypass the curation.

### Writes: off by default, separate allowlist, always confirmed

The write tools are a separate group (`GroupWrite`) that a Policy must
enable; the binary enables it only with `--allow-write`. Every write tool:

- is marked `destructiveHint`;
- only calls functions on the write allowlist (`moodle.CheckWrite`,
  `moodle.WriteNames`), through `WS.Write`, never through the generic
  call or the read path, which refuses them;
- checks its own preconditions before showing a preview: the course scope,
  manual completion, an editable submission, a forum that is not the
  announcements forum.

Confirmation has two modes. Both are bound to the tool, the canonical
arguments (without `confirm`) and the session id, are single-use and
expire after 10 minutes:

- **MRTR (MCP 2026-07-28, client declares form elicitation).**
  - The first call returns `resultType: "input_required"` with a form
    elicitation, the preview, and a `requestState`. The state is an
    HMAC-SHA256-signed `{nonce, expiry, binding}`, so any replica with
    the same key can verify it.
  - The client retries with `inputResponses.confirm`.
  - Decline returns `{"sent": false, "status": "declined"}`.
  - Accept executes once; the nonce is then burned.
- **Confirm token (older revisions, or no elicitation).**
  - The first call returns the preview and `confirm: "mc_..."`.
  - Calling again with exactly the same arguments plus that token
    executes once.
  - A token used with other arguments is burned.

The SDK's own fallback for MRTR on older revisions would send
`elicitation/create` itself. The server never triggers it: it picks MRTR
only for 2026-07-28 clients that can answer.

**Limitation:** in token mode the model could confirm by itself. The
defenses are the client's own approval of destructive calls, the
instructions, and in the app a Policy that can demand an in-app
confirmation.

### MCP transport: the official Go SDK

The server uses `github.com/modelcontextprotocol/go-sdk` v1.9.0, released
2026-11-17. It implements:

- 2026-07-28: stateless HTTP, `server/discover`, `_meta` per request, the
  `Mcp-Method`/`Mcp-Name` header checks, `ttlMs`/`cacheScope` through
  `SetCacheable`, and MRTR;
- the `initialize` handshake of the older revisions.

Its dependencies' licenses are MIT, Apache-2.0, BSD-3-Clause and MIT-0
(`segmentio/asm`, allowed by hand). A hand-written transport would
duplicate all of that and drift from the spec.

The advertised versions are narrowed to 2026-07-28, 2025-11-25,
2025-06-18 and 2025-03-26, preferring the first. HTTP runs in stateless
mode with JSON responses, which 2026-07-28 requires and the older
revisions accept. Legacy SSE is not offered.

### Standalone use

- Settings come from flags, then the environment, then
  `os.UserConfigDir()/moodlemcp/config.json`.
- The config file never holds a token. A token file is refused when group
  or others can read it.
- stdio is the default. HTTP needs `MOODLEMCP_HTTP_TOKEN` (at least 32
  characters), binds only to loopback unless `--allow-remote` is given,
  checks the `Host` header, refuses credentials in the URL and refuses
  cross-site requests.
- `moodlemcp check` reads only the site info.

### Distribution: a Claude Code plugin from git, CI builds, no vanity import

The repository is its own plugin marketplace:

- `.claude-plugin/marketplace.json` lists the plugin at `./`;
- `.claude-plugin/plugin.json` declares the `userConfig`: site URL, token
  file, a sensitive token and allow-writes;
- `plugin/mcp.json` declares the stdio server.

`plugin/mcp.json` is not at the root `.mcp.json`, so developers who open
the repository are not offered it as a project server.

The server command is `scripts/launch.sh`. In order, it uses:

1. `MOODLEMCP_BIN`;
2. a prebuilt binary in `dist/`, checked against `SHA256SUMS`;
3. a checked download from the GitLab Package Registry
   (`MOODLEMCP_VERSION`, else the plugin's own version; see the addendum
   of 2026-12-14; since the addendum "releases from GitHub" of 2026-12-15
   from GitHub Releases);
4. a build from the plugin's own source, cached under a digest of the
   source.

Plugin MCP servers have one command for every OS, so Windows relies on
`sh` from Git for Windows. `scripts/launch.ps1` serves PowerShell clients;
no test runs it, so its use as a stdio server is unproven.

CI builds linux, darwin and windows binaries for amd64 and arm64
(CGO off, `-trimpath`) with `SHA256SUMS`:

- as artifacts on every main pipeline;
- uploaded to the Generic Package Registry on `vX.Y.Z` tags.

The module path is `github.com/isg0/moodlemcp` (decided 2026-12-15): GitHub
answers the Go tool's `go-import` request itself, and an organization name
does not change when a personal account is renamed. `go install
github.com/isg0/moodlemcp/cmd/moodlemcp@latest` works once the repository
on GitHub holds the code.

### Supply chain

Every Go module must be at least 14 days old
(`scripts/check-go-release-age.ts`). Other checks:

- `govulncheck` and `osv-scanner`;
- `go-licenses` with a license allowlist;
- golangci-lint with the config in `.golangci.yml`.

Dev tools live in `devtools/` so the shipped module only depends on the
SDK.

## Later: `moodlemcp login`

Built in part on 2026-12-14; see the addendum "study features" at the end
for what was built and what changed. The original design:

- **Password login:** `moodlemcp login --site URL` asks for the user name
  and password on the terminal. It posts them to `login/token.php` with
  `service=moodle_mobile_app` and stores the token. This only works on
  sites that allow it.
- **SSO launch flow, as the Moodle app's sign-in does it:**
  1. Open `admin/tool/mobile/launch.php?service=moodle_mobile_app&passport=<random>&urlscheme=moodlemobile`
     in the browser.
  2. Catch the `moodlemobile://token=<base64>` redirect through a local
     loopback page or by pasting it.
  3. Decode `signature:::token[:::privatetoken]`.
  4. Check the signature, which is md5 of the site URL plus the passport.
  5. Keep the token and drop the private token.
- **Storage:** the OS keyring (macOS Keychain, Windows Credential Manager,
  Secret Service on Linux), through a small pure-Go library chosen under
  the release-age and license rules. A `0600` file is the fallback. The
  config file names the keyring entry, never the token.
- `moodlemcp logout` deletes the keyring entry and asks the user to reset
  the key in Moodle.

## Consequences

- One code path serves the laptop and the app. Each host supplies only its
  Session and Policy.
- The fake Moodle (`internal/testmoodle`) answers in body order like PHP,
  records writes and holds synthetic data. No test reaches a real Moodle.
- Open points:
  - file uploads for submissions;
  - token acquisition by single sign-on (the password login is built);
  - a Windows test of the launchers;
  - pushing to the remote, whose existing history this repository was not
    able to fetch.

## Addendum 2026-12-13: task-shaped tools

The user asked for tools that answer one question in one call. Examples:
"how many courses am I in this semester", "what do I have to hand in this
week", "how many points do I still need for the exam admission". Teachers
and tutors were to be covered too. The research behind this decision:

- the MCP 2026-07-28 tools page:
  - a tool with an `outputSchema` must return conforming
    `structuredContent`, and should also return the JSON as text;
  - annotations are hints;
- Anthropic's "Writing effective tools for agents":
  - a few consolidated tools shaped around workflows;
  - a `concise`/`detailed` response switch;
  - names instead of ids;
  - actionable errors;
- Moodle's `db/services.php` and external functions (which function needs
  which capability). The catalog is [docs/use-cases.md](../use-cases.md).

### Tools

| Tool | Requests per call | Moodle calls after the site info |
| --- | --- | --- |
| `moodle_overview` | 4 | users_courses; batch [assignments, quizzes, action events, course grades, own course profile per course]; batch [submission status, quiz attempts] |
| `moodle_due` | 4 | as above without course grades |
| `moodle_grade_summary` | 3 | users_courses; batch [grade items per course] |
| `moodle_admission_progress` | 3 | users_courses; batch [assignments, grade items per course] |
| `moodle_whats_new` | 4, or 5 with forum detail | users_courses; batch [updates_since per course]; batch [contents without files per changed course]; batch [discussions per changed forum] |
| `moodle_grading_queue` | 4 | users_courses; batch [assignments filtered by `mod/assign:grade`, own course profile per course]; batch [submission status per assignment] |
| `moodle_assignment_submissions` | 4 | users_courses; batch [assignments, own course profile]; batch [list_participants] |
| `moodle_my_courses` | 3 | users_courses; batch [own course profile per course] |

The counts include the site info. They hold when the site batches; the
tests assert each one against the fake Moodle. One batch carries at most
24 requests, so the role reads add a request with many courses (the
overview above 20 courses in the term).

### Shared rules

- **Concise by default.** `detail: "full"` adds dates, links, feedback,
  names and every list entry.
- **Structured output.** `Tool.OutputSchema` (JSON Schema 2020-12) is
  published as `outputSchema`. The tests validate every answer against it
  with `github.com/google/jsonschema-go`, which the SDK already depends
  on, so it is no new module.
- **Term.** "This semester" means started, not ended, and started at most
  210 days ago unless the course has an end date of its own. The age
  check exists because Moodle's default end date is a year after the
  start (the addendum of 2026-12-14, time zone and term, refines it).
  Hidden courses are left out. `term` can be
  `past`, `future` or `all`; `termFrom`/`termTo` set exact dates; a
  `courseId` bypasses the term.
- **States, not raw codes.**
  - Assignments: `not_submitted`, `draft`, `submitted`, `graded`,
    `reopened`, `closed` (cut-off passed), `teaching`.
  - Quizzes: `not_attempted`, `in_progress`, `attempted`, read with
    `mod_quiz_get_user_quiz_attempts`, falling back to the deprecated
    `mod_quiz_get_user_attempts`.
  - `needsAction` and `overdue` take extensions and cut-offs into account.

### Exam admission: the rule is never invented

The `admission` package holds the rule and status computation, without
per-task points: Moodle grades a sheet as a whole. The rule's JSON is
stable, so a host can store it and pass it through unchanged:

- `combined`, `perSheet`, `allowedFails`, `expectedSheets`, `groups`;
- the states `reached`, `reachable`, `missed`, `unknown`, `no_rule`;
- trackers left out, bonus sheets counted.

The rule comes from the call's `rule` argument (what the user said) or
from the host. Without either, the tool reports the points with
`no_rule` and tells the assistant to ask the user.

The host hook is an optional interface on the Policy or the Session:

```go
type AdmissionRules interface {
	AdmissionRule(ctx context.Context, courseID int64) (*admission.Rule, error)
}
```

A host error shows as a fixed note, never as the error's text.

### Teacher tools: group `teach`, Moodle decides

`GroupTeach` is a new group, read-only and on in `StaticPolicy`. A host
can hide it with `ToolAllowed`. The tools never widen access:

- the assignment list uses `mod_assign_get_assignments` with
  `capabilities[0]=mod/assign:grade`;
- the counts come from the `gradingsummary` that Moodle adds to
  `mod_assign_get_submission_status` only for users who may view grades;
- names come from `mod_assign_list_participants`, which Moodle refuses
  without `mod/assign:viewgrades`.

A refusal becomes "a teacher or tutor role in this course is needed".
Other people are handed out by full name only, read live and never
stored. Ids and e-mail addresses are not decoded.
`mod_assign_list_participants` joins the denied list of the generic call.
`mod_quiz_get_user_quiz_attempts` joins its allowlist.

### Compatibility

- **`moodle_upcoming_deadlines` is removed.** `moodle_due` covers it: every
  module's timeline events, plus the submission state that the timeline
  hides (Moodle drops submitted assignments from it). Its `days` and
  `limit` map to `days`; the event list becomes `items`.
- **`moodle_course_grades` is removed.** `moodle_grade_summary` with
  `term: "all"` returns each course's total and rank, plus the points.
- **Tool count.** The registry now has 27 tools: 18 read, 2 teach, 3
  discovery, 4 write. A read-only policy lists 23.
- **Launchers.** The project is public, so the release download no longer
  needs a GitLab token. A token is sent only when one is set.

### What a host has to do to supply its rule

1. Implement `tools.AdmissionRules` on the Policy (or Session) it passes
   to its MCP endpoint. Map the Moodle course id to the user's module,
   load the module's admission row with state `rule`, and return its
   rule. It can call `admission.Parse` on the stored JSON or convert its
   own `admission.Rule`; the field names are the same. Return nil for
   state `none`, a missing row or an unconfirmed proposal: only a
   confirmed rule counts.
2. Decide whether its grants include the `teach` group, which is new.
   `ToolAllowed` sees `Tool.Group`.
3. Optionally import `github.com/isg0/moodlemcp/admission` and replace its own
   copy of the computation. Its per-task points (partly graded sheets)
   would have to move there first.

## Addendum 2026-12-14: fewer tools, complete answers, enforcement in code

Decisions taken to close silent failures, leaks and gaps between what the
docs promised and what the code enforced:

### Fewer, fuller tools

- **`moodle_grade_items` is folded into `moodle_grade_summary`.** With a
  `courseId` and `detail: "full"`, the summary gives every field the old
  tool gave: item, type, module, grade, range, percentage, letter, weight,
  feedback, graded date, role, average, rank and number of users.
- **`moodle_site_info` is folded into `moodle_list_functions`.** Its answer
  starts with the site (name, address, release, version, language), the
  user (name, user name, id), the number of callable functions and whether
  batching is on, also when a filter is given.
- **Tool count.** 25 tools: 16 read, 2 teach, 3 discovery, 4 write. A
  read-only policy lists 21.
- **Shared sentences live in the server instructions.** What every tool
  description used to repeat (everything is read live and stored nowhere;
  the definition of the current term) is said once in
  `mcpserver.DefaultInstructions`; descriptions keep short hints.
- **`detail` on every read tool**, concise by default, and an output schema
  for every read and teach tool, generated from the Go answer types with
  `jsonschema.For`.
- **The full JSON text copy stays** next to `structuredContent`, for
  clients of older revisions.

### Answers that say what they lack

- A failed sub-request (an error answer, an unreadable answer, a dropped
  batch answer) goes into the answer's `errors` list with a fixed text and
  sets `incomplete: true`; it never reads as "nothing there".
- Lists are sorted by what is due closest to now before any cap, and a
  capped list sets `truncated` and counts what it `omitted`. The term view
  counts the enrolled courses it left out (`excluded`) and explains an
  empty current term in a `note`.
- **Output trimming.** An answer above `Options.MaxOutputBytes` loses
  entries of its largest list until it fits and is marked `truncated`; it
  fails only if it does not fit even then. Answers are marshaled without
  HTML escaping.
- **Partial results.** When a read handler returns a value together with a
  timeout, the registry answers that value with `incomplete: true` and a
  note in `errors` instead of failing the call. Writes never do this.
  `moodle_due`, `moodle_overview`, `moodle_grade_summary`,
  `moodle_admission_progress` and `moodle_whats_new` use it: a timeout of
  one of their runs leaves the unread answers with the error (each one in
  `errors`), the tool goes on with what it has, and later runs end at
  once. A timeout before anything was read still fails the call.
- **Every course cap says so.** The term view and `moodle_my_groups` carry
  a `note` that names the 60 courses kept (the ones that started last), how
  many earlier ones were left out and how to reach them.
  `moodle_my_courses` reads roles for the same 60 courses only and counts
  the others in `rolesOmitted`, with a `note`.
- **A site that is down or not Moodle.** An HTTP 5xx answers "the Moodle
  site is unavailable right now (HTTP 503: maintenance, overload or a
  failing proxy); try again later" (the status as sent, Moodle error code
  `unavailable`). A web page (HTML) in place of any web service answer,
  not only the site info, is `moodle.ErrNotMoodle`. Moodle's `debuginfo`
  never reaches an answer.

### Enforcement moved into the code

- **The read path refuses writes.** `WS.Call`, `WS.One` and `WS.Run` refuse
  any function on the write allowlist or with a write verb in its name
  (`moodle.ErrWriteFunction`); only `WS.Write` sends writes. The allowlist
  maps are unexported and read through `IsReadOnly`, `ReadOnlyNames`,
  `CheckWrite`, `WriteNames`, `WriteDescription` and `DeniedReason`.
- **`WS.Only`.** A view of a session limited to named functions plus the
  site info; anything else is refused with `moodle.ErrNotForTool` before it
  is sent. `kit.open` gives every tool the view of its `Tool.Functions`, so
  a tool cannot reach a function it does not declare; a test runs every
  tool against the fake Moodle and checks that it called only declared
  functions and used every one. Only the generic call opens without it;
  the read-only allowlist bounds it instead.
- **Input schema validation.** `Registry.Call` checks the arguments
  against the tool's input schema (jsonschema-go) before the handler runs.
  The error names the field and the rule, never the value. Trailing data
  after the JSON object is refused.
- **The generic call** refuses a user id argument other than the caller's
  own (any case, at any depth, such as `userids[0]`) and strips e-mail
  addresses, profile picture links and other people's user ids from its
  answers. Names stay.
- **Redaction** also covers private keys (`privatetoken`,
  `userprivateaccesskey`, any key holding `token`, `privatekey`,
  `accesskey`, `password`, `secret` or `sesskey`) and `token=`-style
  credentials in plain text.

### Writes

- **`ConfirmStore`.** Pending confirm tokens and used MRTR nonces live in a
  `tools.ConfirmStore` (`Options.ConfirmStore`). The default is in memory
  and capped (`MaxPendingConfirmations`); a full store refuses new
  confirmations rather than forget used ones. Hosts with several replicas
  must share one store as well as the `ConfirmKey`.
- **Preview-bound confirmation.** The binding includes a hash of the
  preview's summary, details and warning. If Moodle's data changed so that
  the preview differs, the confirmation is refused and a new preview is
  needed.
- **Honest results.** A write answers `accepted: false` with Moodle's
  warning codes when Moodle answered with warnings or `status: false`. An
  error after the request left (a timeout, an unreadable answer) says "the
  write may have been applied; check Moodle before trying again".

### Standalone and distribution

- **Stricter settings.** `--courses` and the `courses` key take positive
  ids only, and a set but empty list is an error. `--rate` below 1, an
  unknown `--log-level` and an `MOODLEMCP_ALLOW_WRITE` other than
  true/false/1/0 are errors. On Unix the token file must also belong to the
  current user. Startup errors name the plugin setting to change.
- **HTTP.** A non-loopback bind needs `--allow-remote`; the `Host` header
  must name the bind address or a loopback name (DNS rebinding); a bearer
  token needs at least 32 characters. `--allowed-host` adds names (a
  reverse proxy's) to the `Host` list. A resolver may return
  `mcpserver.HTTPError{Status}` to choose the status (401 by default).
- **The launcher downloads by default.** Without `MOODLEMCP_VERSION`, it
  downloads the plugin's own version (`version` in
  `.claude-plugin/plugin.json`), so plugin users need no Go;
  `MOODLEMCP_VERSION=source` builds from source. The version is validated
  (digits and dots, an optional suffix). Only `MOODLEMCP_GITLAB_TOKEN` is
  sent, only to a non-default GitLab and never across a redirect. The
  cached binary keeps the digest it was checked against and is checked
  again before every start.
- **Optional minisign signatures.** When the plugin holds
  `scripts/minisign.pub`, a release's `SHA256SUMS` must carry a valid
  `SHA256SUMS.minisig`, or the launcher refuses it. Without a key it
  checks digests only and says so. The signature's trusted comment must
  name the release, so an old signature cannot be replayed. CI signs every
  tagged release with `scripts/sign.sh` and fails it without the
  `MINISIGN_SECRET_KEY` variable; `scripts/release-check.sh` fails a tag
  that does not match the plugin version and a dated CHANGELOG heading.
  The key itself, and the
  GitLab project settings (protected tags, no duplicate package uploads),
  are the maintainer's job.
- **CI calls `scripts/check.sh`**, so CI and the local gate run the same
  steps with one coverage package list, the race detector and the coverage
  floor in `scripts/go-coverage-min`. The release tag pattern is anchored
  (`^v[0-9]+\.[0-9]+\.[0-9]+$`), and the release-age check reads its
  module list from the pinned Go image.

### The user's role per course

- **Read per course, from the user's own profile.** `moodle_overview` and
  `moodle_my_courses` show `role`: `student`, `tutor` (Moodle's non-editing
  teacher, short name `teacher`), `teacher` (`editingteacher`, `manager`,
  `coursecreator`) or `unknown` (no role, only roles of the site's own
  making, or the role could not be read). Several roles give the highest.
  The source is `core_user_get_course_user_profiles`, asked only for the
  token's user, one course per request (Moodle keys one call's courses by
  user id). The requests ride in a batch the tool sends anyway; the answer
  is checked like every batch answer (another user's profile is a
  mismatch). A role is never per session: a student may tutor one course.
- **Fallback.** Without the function, the overview shows `tutor` for a
  course where Moodle's grading summary shows the user grades (the smaller
  claim), and `unknown` elsewhere. A role that cannot be read is
  `unknown`, never taken for `student`, and is not a failed read.
- **Teacher tools skip student courses.** `moodle_grading_queue` asks for
  grading summaries only in courses where the role is not `student`; it
  counts the others in `skipped` and names them with a note in
  `skippedCourses` (`detail: "full"`). `moodle_assignment_submissions`
  answers a student's course with a `note` instead of asking Moodle for the
  participants. With `unknown`, nothing is skipped and Moodle decides.
- **The generic call stays closed.** `core_user_get_course_user_profiles`
  is denied there with its own reason, like the rest of the `core_user_`
  area: "other people's profiles and roles; moodle_overview and
  moodle_my_courses show the user's own role per course".
- **Server instructions** say that the overview shows the role per course
  and that the teacher tools are for courses where the user is a tutor or
  teacher. The tool list is the same for everyone.

### A strict fake Moodle

- The fake Moodle in `internal/testmoodle` checks each function's
  parameters as Moodle 4.5 declares them and refuses an unknown or a
  missing required one, or an integer that is not one, with Moodle's
  `invalid_parameter_exception`. A test fails when the code sent such a
  call. It found that `moodle_forum_post` sent `messageformat` to
  `mod_forum_add_discussion`, which Moodle does not take, so a new
  discussion failed on a real site.
- `moodle.FormParams` names a refused argument by its place in name order,
  never by the name sent.

### Not changed

- **No site-info caching.** Every call reads the site info again, because
  the server is stateless and stores nothing.
- **The `teach` group stays on** in `StaticPolicy`. Tutors and teachers keep
  every tool; a host can still hide the group.

## Addendum 2026-12-14: times in the user's time zone, term refined

Decided by the user: "read the zone from moodle profile, e.g. when living
abroad or online studying, edge cases may be different times for
submissions, so its nice to have them in their correct time, then the
agent can act on local times naturally".

- **Times are in the user's Moodle time zone**, to the minute with their
  offset (`2026-12-15T00:00+01:00`; UTC ends in `Z`), and every answer
  with times names the zone (`timezone`, an IANA name). The server
  instructions say "Times are in the user's Moodle time zone (`timezone`
  in the answer, offset in each time); use them as they are." instead of
  asking the model to convert UTC.
- **The zone is Moodle's own choice** (`core_date::get_user_timezone`,
  `lib/classes/date.php`, the same in 4.5.17 and 5.3.2): the site's
  `forcetimezone` when it is not 99, else the profile's `timezone`, else
  for 99 the site's `timezone`. The site info names none of them. The
  user's own profile by `core_user_get_users_by_field` (field `id`, the
  token's user only; `user_description` in `user/externallib.php`) and the
  site's settings by `tool_mobile_get_config` (section `locationsettings`,
  `admin/tool/mobile/classes/api.php`) do; both are in the mobile service
  on both lines. The generic call still refuses `core_user_get_users_by_field`
  (other people's profiles).
- **No extra round trip.** The two reads ride in the tool's first batch,
  marked risky so a refusal never cuts the tool's own requests short.
  A host that knows the zone implements `tools.ZoneSession`; then nothing
  is read.
- **Fallbacks are Moodle's, with a note.** A profile zone that is hidden
  (`hiddenuserfields`), unreadable, `Local` or no zone name gives the
  site's zone; a site zone of 99 (the server's PHP default, which no web
  service shows) or an unreadable one gives UTC. `timezoneNote` says so in
  a fixed text that never quotes the value.
- **Windows are calendar days of that zone**: the calendar's today, the
  `days` windows of `moodle_due` and `moodle_overview` (start of the day
  `overdueDays` back to the end of the day `days` ahead) and a `since`
  date of `moodle_whats_new`. Term dates (`termFrom`/`termTo`) still count
  in every zone: a course starts at midnight of the course's zone, which
  need not be the user's.
- **`time/tzdata` is embedded** (about 420 KB, 4% of the stripped binary)
  so zones resolve on Windows and minimal systems. No new module.
- **Term refined.** A course is current when it has started and not ended
  and either started at most 210 days ago or has an end date of its own.
  Moodle gives a new course the end date start + `moodlecourse/courseduration`
  (default `YEARSECS`, 365 days; `admin/settings/courses.php`), so an end
  date within a day of start + 365 days is the default and does not keep a
  summer course current in winter. A site with another course duration
  keeps the 210-day rule only for courses without an end date.
- **A function the site does not offer is a note**, a read that was tried
  and failed makes the answer incomplete. The exception is a function the
  site's line has in its mobile service: both supported lines have a quiz
  attempts function, so a site that lists none answers incomplete.
- **The hand-in preview shows the submission statement** the write
  accepts (`submissionstatement` of `mod_assign_get_assignments`, sent
  only when the assignment requires one). Scale grade items stay where
  they are: `gradereport_user_get_grade_items` fills `scaleid` with the
  outcome id and declares no grade type, so it cannot tell them.

## Addendum 2026-12-14: other users' data, roles, confirmations and hosts

Where a bullet changes an earlier decision, it names it.

- **The generic call never reads other users' grades.** In Moodle's source
  (4.5.17, 5.3.2) `gradereport_user_get_grade_items` and
  `gradereport_user_get_grades_table` read a missing or 0 `userid` as
  every user the caller may see. The generic call sends the caller's own
  id when the argument is missing and refuses 0, empty and null. Every
  other allowlisted function was checked: it reads a missing id as the
  caller or requires one (`core_group_get_activity_allowed_groups` has an
  optional `userid`, 0 meaning the caller, and the same scan covers it).
- **Who is a person in a generic answer.** An object with a profile
  picture or profile link, or one under `author`, `user`, `users`,
  `contacts`, `participants`, `members` or `teachers` (and `*author`
  keys); never one with `shortname`, `category` or `courseid`, so course
  lists keep their ids. User id keys read in Moodle's source (`grader`,
  `overrideby`, `relateduserid` and others) go unless they hold the
  caller's own id. The answer counts dropped credential keys
  (`redactedKeys`) and is cut from the output cap in bytes
  (`omittedBytes`, `note`). Discovery says `read (curated tools only)` when
  the policy turns the generic call off.
- **Roles: student only when every role is student.** A role of the site's
  own making beside student reads `unknown`; roles above the course are
  not seen. This replaces "Teacher tools skip student courses" of the
  first 2026-12-14 addendum: `moodle_grading_queue` follows Moodle's
  capability filter (`mod/assign:grade`, which also sees a role above the
  course) and counts a course as skipped only where the user's only role
  is student and Moodle lists nothing. A group given by name is resolved to
  its id with `core_group_get_activity_allowed_groups`; Moodle names
  groups in the participant list only for team submissions.
- **Course visibility.** `visible` of `core_enrol_get_users_courses`
  (hidden from students) is read apart from `hidden` (the user's
  dashboard). A course hidden from students has its role asked last in a
  batch; a dashboard-hidden course that still runs is neither current nor
  past.
- **Confirmations are bound to the user's token.** The binding is an HMAC
  under the `ConfirmKey` over tool, arguments, `Session.ID` and the token,
  so the token never shows in a request state and a host whose session id
  users share cannot let one user confirm another's write. A `ConfirmKey`
  without a `ConfirmStore` is refused (fail closed). The preview hash
  counts times as Unix seconds and leaves the display zone out.
- **Host extensions.** One lookup walks `Unwrap()` of the policy and the
  session as deep as they go; access extensions (`UnscopedPolicy`,
  `CourseFilterPolicy`, `ToolFilterPolicy`) are taken from the policy chain
  only, so a session never widens access. `tools.OpenCall` gives a
  host-added tool the session limited to its functions, the course check,
  the zone and partial answers. `Registry.Call` recovers from a panic and
  audits refused and unknown calls. `mcpserver` keeps servers of changing
  callers in an LRU of 64 by session and allowed tool set.
- **Batches.** Check requests open and close every batch and stand before
  every risky request; after an early stop, answers no id confirms are
  asked again one by one. Maintenance mode, invalid parameters and coding
  errors are not refusals; a redirect has its own text.
- **Scale sheets** are told apart by their formatted range, which Moodle
  fills with the scale's words (`grade_format_gradevalue_real`), and have
  an unknown admission result. This replaces "Scale grade items stay where
  they are" of the time-zone addendum.
- **Time.** `time/tzdata` moved from the tools package to
  `cmd/moodlemcp`: the binary embeds it, a host that imports the packages
  decides (this replaces "`time/tzdata` is embedded" above). Days start at
  their first valid local time where summer time starts at midnight; old
  numeric profile zones map to a zone as Moodle's `core_date` maps them.
- **`course` by short name.** Every curated read tool that takes a
  `courseId` also takes `course`, matched without case against the user's
  own courses, for one extra request.
- **Network and launcher.** `--allow-private-site` allows private addresses
  only for the site's own addresses and plain http only to them. A `dist/`
  binary runs only when its version is the wanted one. A release tag fails
  without `scripts/minisign.pub`. `launch.ps1` stays untested. (Later:
  the tests now run it under PowerShell 7 on Linux; see the addendum
  "study features".)
- **Not changed.** No proxy setting: moodlemcp ignores the environment's
  proxy and needs a direct connection. The output cap stays at 80 000
  bytes (about 20 000 tokens).

## Addendum 2026-12-14: study features

Course files, search, notifications, course filters, prompts and the
token commands. What was decided:

- **Workflows are prompts, not tools.** Ten MCP prompts (`exam_rules`,
  `exam_prep`, `lecture_prep`, `lecture_review`, `exercise_help`,
  `exercise_solve`, `exercise_create`, `attempt_review`, `forum_digest`,
  `week_plan`) tell the model which tools to call in which order, how
  much to read and how to label its sources (course material with file,
  section or page; the user's notes; its own inference). They cost nothing
  in the tool list, which every request carries, and they name no write
  tool. A prompt names the tools it would use that the caller's server
  does not offer.
- **Documents are rendered in the client.** The solution and sheet
  templates (Typst and LaTeX) are static MCP resources; the server serves
  their text, writes no file and runs no program. The prompts tell the
  model to compile on the user's machine without shell escape and never
  over an existing file.
- **No MCP sampling.** Protocol 2026-07-28, which the server prefers,
  deprecates sampling and the SDK refuses a server-initiated request
  there; the stateless HTTP transport cannot send one on the older
  revisions either. The prompts, the server instructions and long
  `moodle_read_file` answers (`readingHint`) advise the client to let a
  small model skim instead and to read the original where exactness
  matters.
- **Files are read in memory, from the course only.** `moodle_read_file`
  fetches a file link of the site whose file belongs to the named course,
  from `webservice/pluginfile.php` with the token in the POST body, up to
  10 MB, and reads it with the `doctext` package: bounded readers,
  fuzz-tested PDF and archive readers, outline first for anything above
  about 2,000 tokens. Text is the default; the original or an image
  (at most 5 MB) comes only with `as`, after the text part has stated its
  cost. Nothing is written to disk or cached.
- **Search is live and stateless.** `moodle_search` reads the courses'
  contents, activity descriptions and the newest forum discussions in
  batches for every call; `includeFiles` reads inside at most 8 files and
  40 MB per call. Whether a short in-memory text cache is worth it is
  decided after the live test with real costs.
- **Notifications only after the source proved them read-only.**
  `message_popup_get_popup_notifications` only selects in 4.5.17 and
  5.3.2 (`message/output/popup/classes/api.php`), so reading marks
  nothing read; moodlemcp asks only for the user's own and drops any
  other. Because notifications span every course, the tool needs the same
  opt-in as the generic call (`UnscopedPolicy`): it is not offered under
  a course limit. Messages stay out.
- **Semester and teacher from Moodle's own fields.** A semester label is
  matched against the course's names and category name first, and only
  then against the start date (October to March, April to September:
  an approximation that the answer names). Teachers are Moodle's course
  contacts (`core_course_get_courses_by_field`), names only, read live.
- **The token commands use the system's own tools.** `moodlemcp login`
  (password login through `login/token.php`, the private token never
  decoded) and `moodlemcp token set|status|delete` store the token in the
  keyring through `secret-tool` or macOS `security`, the token on stdin,
  never as an argument, or in a token file of mode 600. This replaces
  "through a small pure-Go library" above: no new module is needed. The
  Windows keyring is not supported, because `cmdkey` can store a
  credential but not read it back; Windows uses a token file or
  `MOODLE_TOKEN`. The first token found wins: `--token-file`,
  `MOODLE_TOKEN`, `MOODLE_TOKEN_FILE`, the config's `tokenFile`, the
  keyring entry for the site, the default token file. `token delete`
  takes the place of the planned `logout`. The single sign-on launch flow
  is not built.
- **Tools can be picked.** `--tools` and `--deny-tools` (names or the
  groups `read`, `discovery`, `teach`, `write`; deny wins) narrow the
  tool list; they never turn writes on. `moodle_list_functions` shows the
  setup (time zone, write mode, tools offered, where the token came from,
  never the token).
- **No new dependencies.** Every feature uses the standard library only
  (zip, compression, XML, image decoding and scaling); the module still depends
  only on the MCP SDK and jsonschema-go.
- **`launch.ps1` is tested on Linux.** The tests run it under PowerShell 7
  with the cases of `launch.sh`, and `scripts/check.sh scripts` lints it
  with PSScriptAnalyzer 1.25.0. It is still untested on Windows itself,
  and CI has no PowerShell yet, so those tests skip there.

## Addendum 2026-12-15: LaTeX safety, read budgets, token sites and search

Decisions on the file reader, search, the course filters, the prompts and
the token commands:

- **LaTeX is guarded by a check, not by a TeX setting.** TeX reads any
  file the user's account can read. `openin_any=p` was considered; it
  does not stop absolute reads (since TeX Live 2026
  that setting is a no-op, its `texmf.cnf` says so, and before that
  absolute paths often passed it anyway), so no setting keeps the token
  file or a key out of a PDF. The prompts therefore make the client run
  checks before every LaTeX compile, which must find nothing, and compare
  the package lines with the template's own
  (`templates.LaTeXPackageCheck`). The first check, a list of known reads
  (`templates.LaTeXReadCheck`), can never be complete; a second check
  came later (see "LaTeX passes two checks" below). Moodle text goes into
  a document escaped.
- **Typst is the default document format.** Typst reads files only below
  its root, the document's folder by default, and the prompts never pass
  `--root`. LaTeX stays available on request, behind the check above.
- **Executed checks run only the model's own code**, in an empty folder,
  without network or installs; code, build files and notebooks from
  Moodle are never run, and a command the material suggests needs the
  user's yes. "Verified" means an executed check or a proof checked by
  Lean; a complete written proof is "verified by hand (not
  machine-checked)".
- **One text budget, and a linear PDF scan.** The reader keeps at most
  32 MB of text (`Limits.MaxText`), lines and sheet cells together,
  and charges a repeated OpenDocument row or cell and an xlsx shared
  string each time it appears, so a small file cannot multiply into
  gigabytes. Every PDF filter's output counts toward the stream and
  total limits, and a stream names at most 8 filters. The PDF object
  scan ends each object at the next `endobj` and skips a failed one up to
  it, which makes the scan linear in the file's size. The trade-off: a
  string inside an object that holds "endobj" ends the object there, so
  that rare file reads as damaged from that point. Linear time on every
  input was worth more than that file.
- **File reads have a budget per registry**, not per process: each
  `tools.Registry` holds a weighted semaphore of 64 MB by default
  (`Options.FileReadBytes`), so a host with several registries decides
  for each, and there is no global state. A `moodle_read_file` call
  reserves the largest file it may fetch (10 MB) before it downloads;
  waiters are served in order, within their time limit.
- **The default token file is bound to its site.** It holds the token
  and, on a second line, the site it was stored for; its token goes to
  that site only. Before, a token stored for one site went to any site
  the configuration named. A file written before the change has no site
  line and is skipped, with the reason in `token status`; the user
  stores the token once more (`token set --store file`). A file the user
  names may carry the line and is refused for another site.
- **Deny lists add up.** `denyTools` in the config file,
  `MOODLEMCP_DENY_TOOLS` and `--deny-tools` are joined instead of the
  later one replacing the earlier, so a plugin setting or a flag cannot
  bring back a tool the config file denies. The allow list (`--tools`)
  still takes the last one set.
- **Filters pick tools, not data.** `--tools`, `--deny-tools` and a
  `ToolFilterPolicy` decide which tools are offered; the generic call and
  the search can reach the same Moodle data as a denied tool. Data is
  limited by courses (`--courses`, a course policy). The one exception
  follows the tool: `moodle_search` reads inside files only when the
  caller may use `moodle_read_file`.
- **Search matches words.** A word matches at the start of a word with
  at most a short ending; a word of six letters or more also inside a
  compound after at least three letters, and a shorter one at the start
  of a compound, both at half weight. This keeps German compounds
  ("Abschlussklausur" for `Klausur`) and drops matches inside other
  words (`exam` in "Example", `Termin` in "determine", `Test` in
  "contest"). Hits inside files follow the same rules.
- **Semester windows are half open** (at first in the user's zone; see
  "Semester windows start at the earliest instant anywhere" below). October 1 and April 1 start a semester; a course that
  starts on that day belongs to one semester only. A teacher name
  matches word by word from the start of a word, without titles.

## Addendum 2026-12-15: LaTeX name check, semester windows and token keys

Further decisions on the same areas:

- **LaTeX passes two checks, and the allowlist holds.** The read check
  (`templates.LaTeXReadCheck`) finds the common reads; a list of reads
  misses the ways to build a name (`\UseName{input}`, `\begin{input}`,
  `\@@input` after `\makeatletter`, `\use:c`). The name check lists
  every command and environment of the document and keeps the ones not
  on an allowlist, the template's own and common math and text ones
  (`templates.LaTeXAllowed`, run as `templates.LaTeXNameCheck` or its
  PowerShell form). It must print nothing. A document that needs a name
  the check refuses (a backslash in a code listing) is written in Typst.
  A canary test compiles each known form of read and fails if
  the canary reaches a PDF the checks pass. LaTeX stays available on
  request for documents with Moodle text.
- **Semester windows start at the earliest instant anywhere.** A
  semester matched by start dates begins at midnight of October 1 or
  April 1 at UTC+14 and ends, not included, where the next one begins,
  no longer in the user's zone. Moodle keeps a course's start at
  midnight of the course's own zone: a course that starts on October 1
  in Berlin is in the winter semester for a user in New York too. The
  trade-off: a course that starts at midnight of September 30 in a zone
  10 or more hours behind UTC (Hawaii) is in the winter semester as
  well. A season word and its year may be joined by a hyphen or an
  underscore (`WS-2025`, `SS_26`). The forum list does not filter by
  `since` (Moodle's forum list has no date of a last post) and says so
  in a note.
- **Search needs a known ending after a long word.** A word of six
  letters or more matches fully only as itself or with a known ending
  (`Termin` finds "Termine", not "Terminal"); inside a compound it still
  counts half. When the host's check whether the caller may read files
  fails, `moodle_search` leaves the files out with a note instead of
  failing.
- **One site, one token key, and no silent overwrite.** The keyring key
  and a token file's site line use the host in lower case and drop the
  scheme's default port; entries and lines an older moodlemcp wrote with
  the site as typed are still found. A token file the user names gets
  the site line too. `token set` and `login` refuse to replace a token
  file that holds another site's token unless `--force`. `token status`
  shows a setting another one overrides as "set, but X comes first", and
  "no token" names the keyring that was asked.
- **Pictures have a memory cap and one decode at a time.** A picture is
  scaled down only when it takes at most 200 MB decoded
  (`doctext.MaxDecodedBytes`); a small PNG of 16-bit pixels could decode
  to 752 MB. That is more than the whole file budget of a registry, and
  the 10 MB a read reserves did not cover it, so each registry scales
  one picture at a time; a second one waits within its time limit, then
  gets the files-busy text. Sheets left out for a limit carry the note
  that only the first part was read.

## Addendum 2026-12-15: listings encoding, open quizzes, table cells, `--paste`

Decisions on a listing option that reads a file, a count that mixed two
windows, words run together in HTML text and a token on a command line:

- **The templates load no inputenc, instead of an allowlist of listings
  keys.** listings hands its `inputencoding` key to inputenc, which reads
  `value.def`, so a code listing option put another file into the PDF
  past both checks. keyval builds a key's name with `\csname`, so macros
  can spell it, and no list of keys found in the text sees every form.
  Without inputenc the key reads nothing, however it is spelled.
  pdfLaTeX reads UTF-8 by default since 2018, so the templates lose
  nothing, and the package check keeps inputenc out. The read check also
  finds the written-out key. Every check reads the file with `grep -a`:
  a NUL byte, which TeX ignores, made grep take the file for binary and
  print nothing.
- **Open quizzes due later count in `openLater`, and later assignments
  stay out.** `moodle_overview` counted a quiz open now that closes
  weeks later as due this week, next to the assignments with the same
  deadline that it left out. Such a quiz stays in the list
  (`afterWindow`) but counts in `counts.openLater`, not in due or
  needsAction, and a note names the `days` of `moodle_due` that reach
  the last of them. The assignments due after the window are not listed:
  they are not due this week, and `moodle_due` with that `days` lists
  them.
- **Table cells are spaces in HTML text.** `moodle.HTMLText` starts a
  new line at rules, tables, rows, lists, headings, blocks and line
  breaks, and puts a space between table cells (`td`, `th`), so a row
  stays on one line and its words stay apart.
- **`login --browser --paste` for shared machines.** The desktop starts
  the link handler with the app link, which holds the token, on its
  command line, where other users may see it for a moment. `--paste`
  registers no handler and waits for no click; it takes only the pasted
  link. The default stays the click, which most single-user machines
  want.

## Addendum 2026-12-15: downloads into a data folder

The user asked for course files on disk ("all sheets of this semester
into my folder"). What was decided:

- **One data folder the user allows.** `--data-dir`, `MOODLEMCP_DATA_DIR`
  or `dataDir` in the config file names one existing folder
  (`tools.Options.DataDir`). It is off by default, and without it there is
  no `moodle_download`. Downloads go into its `downloads` folder; the
  graph file and the source of file hand-ins will live in the same folder
  later, so one setting covers all three. It is separate from
  `--allow-write`: that one is about Moodle, this one about the disk.
- **Stdio only.** The folder is the local user's. HTTP mode never offers
  the tool (the binary does not pass the folder there and logs why), and
  a host that embeds the packages never sets `DataDir`. The new group `local`
  holds it, so `--deny-tools local` takes it away.
- **"Nothing stored" holds.** The server keeps no state or cache: the
  folder and its manifest are output the user asked for. The manifest
  (`.moodlemcp-download.json` in the download folder) keeps, per path,
  the Moodle file, its `timemodified` and size, and the SHA-256 of the
  bytes written. Moodle names no hash, so time and size decide whether a
  file changed on Moodle, and the hash whether the user changed it here.
- **A user's edit is never overwritten.** A file changed here and on
  Moodle, or a file moodlemcp did not write, keeps its place; Moodle's
  version is saved next to it as `name (moodle YYYY-MM-DD).ext`. A file
  of the same bytes is taken over without a copy.
- **No confirmation; limits instead.** The tool only creates files below
  the allowed folder and never overwrites an edit, so it asks nothing.
  Over the limits (100 MB a file, enforced on the stream; 200 files and
  500 MB a call, `tools.Options.DownloadLimits`) it fetches nothing and
  answers the plan. Downloads stream to disk through a client of their
  own (`moodle.NewWithFiles`, `WS.StreamFile`), two at a time per
  registry, apart from the 64 MB budget of in-memory reads, within
  `Options.DownloadTimeout` (10 minutes; the command line allows an
  hour). Files the time did not reach are `not-fetched`, and the next
  call goes on from there.
- **Paths through `os.Root`.** The `datadir` package does every create,
  mkdir, link and rename through `os.Root`, refuses any symbolic link in
  the folder (each part is checked with `Lstat`), writes a temporary file
  and links or renames it into place (a new file never replaces one),
  and cleans each name for every system: no control or reserved
  characters, no device names (`CON`, `COM1`, also with an extension), at
  most 120 bytes a part and 240 characters a path. Names that differ only
  in case get the stable suffix ` [<8 hex digits of the Moodle path>]`
  (a fuzz test keeps every cleaned name valid). NFC and NFD are not
  normalized: the standard library has no normalization, and
  `golang.org/x/text` would be a new dependency.
- **Course files only.** Files come from the course's contents
  (`core_course_get_contents`), from `webservice/pluginfile.php` with the
  token in the POST body, and a file must lie in its activity's context
  (`modules.contextid`); URL activities and files of other sites are
  listed as links, never fetched.
- **Selection from Moodle's own fields.** `kinds` reads file, activity and
  section names (Lösung, Blatt, Folien, Skript and their English words);
  `subject` matches course names first and else file, activity and
  section names, with `moodle_search`'s word rules. `due: "week"` takes
  the sections of assignments whose `duedate`
  (`mod_assign_get_assignments`) lies in the next 7 days. The files
  attached to an assignment's description (`introattachments`) are left
  out for now: their fields (`external_files`) were not in the source
  read for this change.
- **The command line runs the same tool.** `moodlemcp download --to DIR`
  calls `moodle_download` through the registry with the selection as
  flags and saves into `DIR` itself; without `--to` into the data
  folder's `downloads` folder.

## Addendum 2026-12-15: folders the user approves

The user decided to keep the fixed data folder and also let the user
allow other folders through the client's approval prompt. What was
decided:

- **`to` and an approval per folder.** `moodle_download` takes `to`, an
  absolute folder. The data folder's `downloads` folder needs no
  approval; any other folder is used only after the user approved it in
  the client. The question names the exact resolved folder, the number
  of files and their size by Moodle's sizes (`Preview` with `folder`,
  `files`, `bytes`, `courses`), and nothing in the folder is read or
  written before the answer. A yes holds for that folder, Moodle session
  and token for the rest of the server's life (a keyed hash in the
  registry's memory, at most 1000 entries); nothing is stored on disk.
- **The write tools' confirmation, reused.** The tool is in group `local`
  and asks (`Tool.AsksUser`): it takes `confirm`, and a `Result.Preview`
  waits for the user as a write's does, bound to the tool, its exact
  arguments, the session and the token, and to the preview's hash, so a
  token for one folder or selection does not open another, and a plan
  that changed on Moodle in between asks again. Three ways to answer:
  protocol 2026-07-28 with form elicitation gets an MRTR input request;
  earlier revisions whose client declared form elicitation get a
  synchronous `elicitation/create` (`ServerSession.Elicit`), after which
  the server calls the tool again with the token itself; any other
  client gets the preview with a confirm token, and the tool description
  tells the model to ask the user and call again only after a yes.
  Declined or canceled answers a fixed text (`tools.FolderNotApproved`).
  Client support checked on 2026-12-15: Claude Code, Codex CLI,
  opencode and Cursor declare elicitation; Gemini CLI does not and uses
  the token.
- **Offered over stdio without a data folder.** Whether a client can
  answer an elicitation is known only per session or per request, and the
  token flow works for every client, so the tool is listed in stdio mode
  always (`tools.Options.FolderApproval`, set by the binary for stdio
  only) and never in HTTP mode. `--deny-tools local` still removes it.
- **Roots only to propose.** Without `to` and without a data folder, the
  first `file://` root the client lists (MCP roots, on a session of the
  initialize handshake whose client declared roots) that passes the
  folder rules is proposed, and asked for like any other folder. On
  2026-07-28 roots are deprecated (SEP-2577) and not asked; without a
  folder the answer says to name one in `to` or set `--data-dir`.
- **Folder rules.** `datadir.Folder`: an absolute path to an existing
  folder, `Lstat` on every level so no symbolic link or junction lies on
  the way, and neither the root, the home folder or a folder above it,
  nor a system folder or one below it (`/etc`, `/usr`, `/bin`,
  `/var/lib`, `/System`, `/Library`, `C:\Windows`, `Program Files`,
  `ProgramData`, and the like). `datadir.OpenFolder` opens it through
  `os.Root` and checks that the folder opened is the one checked; every
  write then goes through the same `datadir` code as the data folder,
  and the manifest lives in the approved folder.

## Addendum 2026-12-15: a course knowledge graph in SQLite

The user wants a live course knowledge graph: what each course covers,
where the material on a topic is, which topics courses share, and what
to practice for an exam, kept between sessions and viewable in the
user's own tools. What was decided:

- **SQLite through `modernc.org/sqlite`.** v1.64.0, the newest release
  at least 14 days old on 2026-12-15 (BSD-3-Clause; its dependencies
  are BSD, MIT and Apache-2.0, all on the allowlist). It is SQLite's C
  translated to Go, so the release builds keep `CGO_ENABLED=0` for all
  six targets, and it includes FTS5 and JSON functions. Recursive common
  table expressions cover what the graph needs (everything a course
  contains, prerequisite chains, `same_topic_as` groups, topics shared
  by courses) in milliseconds: a few courses make thousands of nodes,
  not millions. The file opens in any SQLite tool the user already has.
  The binary grows by about 5 MB (see the commit). `depguard` now allows
  this one module in shipped code.
- **Not Kùzu, not DuckDB.** Kùzu, the embedded Cypher engine, was
  archived in October 2025; its fork's Go binding trails the engine and
  needs cgo. DuckDB with the DuckPGQ extension needs cgo and prebuilt
  native libraries per target (no Windows on arm64), and loads the
  extension over the network at runtime, a supply-chain hole; DuckPGQ is
  a research project. Both would break the cgo-free cross builds and
  open the file only in their own tools. Cayley is unmaintained since
  2019; a key-value store would mean writing a graph engine.
- **One file in the data folder, stdio only.** `<data>/graph/moodle.db`,
  0600 (the token file's rule); the folder is made through `os.Root`
  (the `datadir` package), and a symbolic link at the folder, the file
  or SQLite's `-journal`, `-wal` and `-shm` names is refused. SQLite
  itself opens the file by path, so this is a check before the open, not
  an `os.Root` operation. Without a data folder there are no graph tools,
  and HTTP mode never gets the folder. The tools are group `graph`, so
  `--deny-tools graph` takes them away.
- **Tables.** `node` (id, kind, label, folded label, course, URL, JSON
  properties, source, first and last seen, stale), `edge` (source,
  target, kind, source, confidence, reason, seen, stale), `alias`
  (folded name, the topic key it stands for, `de` or `en`, source) and
  `node_fts` (FTS5 over labels). Node kinds: course, section, activity,
  file, heading, deadline, exam_rule, topic. Edge kinds: contains,
  covers, prerequisite_of, same_topic_as, has_deadline. Ids come from
  Moodle (`course:12`, `section:41`, `cm:901`, `file:<cmid>/<path>`); a
  topic's id is its folded name (`topic:lineare algebra`).
- **Sync only when asked.** `moodle_graph_sync` and `moodlemcp graph
  sync`, never as a side effect of another tool. One transaction per
  course; a sync's time is later than every earlier one, and what it does
  not see again is marked stale, never deleted. A course Moodle no longer
  lists is marked stale only when the sync read the whole course list
  (`term: "all"` without filters) and the policy allows the course. A
  read that failed keeps what it would have refreshed. Files are read for
  their outline only when new or changed (`timemodified`), at most 30 a
  call, through the registry's budget for files without waiting.
- **What is stored.** Structure, names, headings (levels 1 and 2, at
  most 60 a file), URLs without tokens, due dates, and exam-rule
  sentences of at most 240 characters from the course's own texts
  (section summaries, activity and label descriptions) found by keywords
  (Klausur, Prüfung, Zulassung, Bonus, Hilfsmittel, Testat, exam,
  admission, midterm, retake). Never a file's text, never forum posts,
  never other people's names. "Nothing is stored" becomes "nothing is
  stored unless you name a data folder".
- **Topics without a model in the server.** Topics are derived from
  section names and headings, cleaned of numbering and course-structure
  words ("Woche 3:", "Aufgabe 2:", "1.2"), dates and generic names
  ("Einführung", "Literatur", sheet names). The key is the name folded
  the way `moodle_search` folds it (lower case, marks dropped, umlauts
  written out). A German and English alias list ships with the server
  (`graph/aliases.txt`, about 70 topics), so "Linear Algebra" and
  "Lineare Algebra" are one topic.
- **The agent writes the file, not Moodle.** Once the folder is set,
  `moodle_graph_write` adds topics, `covers`, `prerequisite_of` (a
  cycle is refused) and `same_topic_as` links with a confidence and a
  reason, and aliases. It removes only links the agent or the user
  added. No confirmation: it changes only the local file, and a sync
  never overwrites these additions.
- **Exports, no visualization.** `moodle_graph_export` writes an
  Obsidian vault (one note per node, frontmatter, the links as body
  wikilinks, which graph view and backlinks see), GraphML, Cytoscape.js
  elements JSON and Markdown with one Mermaid diagram per course, cut
  below 300 links and 40,000 characters (Mermaid's defaults are 500 and
  50,000, and Obsidian does not let users raise them). A manifest keeps
  the SHA-256 of what it wrote: a file the user changed stays, and a file
  of a node no longer exported is removed only when unchanged.
  moodlemcp draws nothing itself.

## Addendum 2026-12-15: rule fields and names of real sites

Hosts that store the user's rule had moved on: their stored groups and
rules carried fields `admission.Parse` dropped silently, so a group
without keywords took no sheets, a minimum on each sheet became a sum,
and a rule of only a quiz condition failed. What was decided:

- **A field the rule does not know is refused.** `admission.Parse`
  decodes with unknown fields disallowed and answers
  `admission.ErrUnknownField`. A host returns that error (wrapped or not)
  from `AdmissionRule`; the course then reads `unknown` with a fixed note
  and `ruleSource: "host"`. Counting under the rest of a rule could claim
  a state the whole rule does not give.
- **The host's fields, ported.** A group may take the sheets of Moodle
  courses (`courses`; `part` names the part of the module, and the host
  lists that part's courses in `courses`, since moodlemcp knows no
  parts), or of the sections that name an exercise type
  (`exerciseType`: `theory`, `practical`, `lab`, read from the section
  name with fixed word rules; the sections are read only for such a
  rule). A sheet goes to the group of its course, then of its type, then
  by keyword; a group by course or type never takes a sheet by its
  title. `each` holds the group's minimum on each sheet (missed once one
  fails, unknown while one cannot be told). `sheetQuizzes.allowedMisses`
  is shown with state `unknown`: the quiz results are not read, so a rule
  with it never reads `reached` on the points alone. The `rule` argument
  gains `exerciseType` (the user can say "half of the theory points");
  the host-only fields stay out of the tool list.
- **Multi-language names in the user's language.** Web service answers
  are not filtered (core_external's settings default to `filter` off), so
  Moodle's multi-language markup (`<span lang class="multilang">`, the
  multilang2 filter's `{mlang xx}`, the old `<lang>`) can arrive as it is.
  `moodle.WS` reads every answer string that holds it for the site
  info's `lang` (then the markup's `other`, then its first language)
  before any decoder sees it, so names, descriptions and search agree.
  Asking Moodle to filter (`moodlewssettingfilter`) was not taken: it
  runs every enabled filter, which adds links and markup to the texts.
  A name the site already stripped of its tags comes glued and stays so.
- **The public configuration before a login.** `moodlemcp login` and
  `login --browser` post `tool_mobile_get_public_config` to
  `lib/ajax/service-nologin.php`, without a token or a cookie, as the
  Moodle app does (4.5.17 and 5.3.2 declare it `ajax` and not
  `loginrequired`). The browser link is accepted when signed with the
  typed address or with the `wwwroot` the site names; a site with web
  services or the mobile service off is refused at once; `typeoflogin` 2
  or 3 prints a hint before the password prompt (a password still works
  for the site's own accounts). A site that does not answer is logged in
  to as before. Choosing an identity provider (`oauthsso`) was left out:
  Moodle's own page offers the choice.
- **The semester from the category path.** When neither a course's names
  nor its category's name give a semester, the semester filter reads the
  category (`core_course_get_categories`, criterion `ids`, without
  subcategories; 4.5 and 5.3 alike) for its path and then the parents'
  names, two requests at most and only then. Moodle answers only the
  categories the user may see; a failure leaves the dates to decide.
- **Course texts in the search.** `moodle_search` gains the kind
  `course`: the course summary, the custom fields Moodle exports to the
  user (`customfields` of `core_course_get_courses_by_field`) and the
  course's text blocks (`core_block_get_course_blocks` with
  `returncontents`). Only blocks of type `html` are read: other blocks
  are lists Moodle makes (events, people online, links), and a person's
  name must not become a search hit of its own.
- **Sheets split into one assignment per task.** This changes "without
  per-task points" above: where each task of a sheet is an assignment of
  its own ("Blatt 3, Aufgabe 2", "Aufgabe 3.2"), two or more of one sheet
  become one sheet with the tasks' points (`admission.Sheet.Tasks`), read
  from the titles alone (fixed name rules, no rule invented). A sheet
  some of whose tasks are graded is `partial`: its ungraded tasks'
  maximum stays open, it passes once its points reach the per-sheet
  minimum and fails only when the open tasks can no longer reach it.
  `moodle_due` keeps listing each task: each is a hand-in of its own.

## Addendum 2026-12-15: releases from GitHub

The project's home is GitHub, and CI publishes a tag `vX.Y.Z` as a GitHub
release (`dist/*`: the binaries, `SHA256SUMS`, `SHA256SUMS.minisig`). The
launchers (`scripts/launch.sh`, `scripts/launch.ps1`) now download from
there, and GitLab is gone from them:

- **The address.** A release file is
  `https://github.com/isg0/moodlemcp/releases/download/v<version>/<file>`.
  GitHub redirects it to its download host
  (`release-assets.githubusercontent.com` or
  `objects.githubusercontent.com`); a download without a token follows
  up to 5 redirects, https only.
- **Forks.** `MOODLEMCP_GITHUB_REPO=owner/name` names a fork (default
  `isg0/moodlemcp`; anything but `owner/name` is refused, and neither part
  may be `.` or `..`). `MOODLEMCP_GITHUB_URL` and
  `MOODLEMCP_GITHUB_API_URL` (default `https://github.com`,
  `https://api.github.com`) serve GitHub Enterprise and the tests; both
  must start with `https://`.
- **The token.** `MOODLEMCP_GITHUB_TOKEN` is for a private fork. It is
  used only when `MOODLEMCP_GITHUB_REPO` names a repository other than the
  default (otherwise a note says it is not sent), and only for the API:
  the release by tag (`/repos/<repo>/releases/tags/v<version>`) gives the
  asset ids, and each asset comes from `/repos/<repo>/releases/assets/<id>`
  with `Accept: application/octet-stream`. The token is never on a command
  line (curl reads it from stdin) and never crosses a redirect: curl and
  the PowerShell client follow none with it, and the address a redirect
  names (GitHub's signed download address) is fetched without it. The
  generic `GITHUB_TOKEN` is never used, as `GITLAB_TOKEN` was not; the
  helpers the launchers run, and the keyring tool, do not get
  `MOODLEMCP_GITHUB_TOKEN`.
- **Kept as they were:** the version rule, the `SHA256SUMS` check, the
  minisign check with the trusted comment naming the version when the
  plugin holds `scripts/minisign.pub`, the digest check of the cache
  before every start, the build-from-source fallback, and the fixed error
  texts (`MOODLEMCP_GITHUB_URL must start with https://`,
  `MOODLEMCP_GITHUB_API_URL must start with https://`,
  `MOODLEMCP_GITHUB_REPO must be owner/name`).
- **The mirror.** `.gitlab-ci.yml` still publishes each release to the
  GitLab mirror's Package Registry; no launcher reads it.
  `MOODLEMCP_GITLAB_URL`, `MOODLEMCP_GITLAB_PROJECT` and
  `MOODLEMCP_GITLAB_TOKEN` are gone.
- **Tests.** The fake release server serves GitHub's web and API paths and
  redirects every download to a second host, which must never see an
  `Authorization` header.

## Addendum 2026-12-18: chosen PDF pages as a PDF

A live test showed that about a fifth of a lecture deck's pages (about
two fifths in decks built from animations) carry their content in
diagrams that text extraction loses, and that a client such as Claude
Code shows a PDF sent with `as: "original"` legibly. A whole deck is
often over the 5 MB an answer carries, and costs thousands of tokens per
page. So `moodle_read_file` sends chosen pages:

- **The argument.** `as: "original"` with `pages` (the argument of a text
  range) sends only those pages; for this use `pages` also takes a list
  (`"4,9,12-14"`). At most 10 pages and 5 MB per answer; the original may
  be up to the 10 MB read limit. No new `as` value: the answer is still
  the original file, cut to pages. The answer names the pages
  (`sentPages`), the size (`sentBytes`) and the cost estimate; the notes
  of any answer on a PDF name its pages in `littleText` and `imageHeavy`
  as the ones worth sending.
- **The writer is our own.** `doctext/pdfpages.go` builds on the reader of
  `doctext` (the object scan, object streams, decryption with the empty
  password and the same `Limits`: object count, unpacked bytes, nesting,
  the context's deadline). It never unpacks an image or font: streams are
  copied with their filters as they are, so a subset needs no image
  codecs, and the unpacking budget is spent only on reading the content
  streams to find the resource names they use. A mature pure-Go library
  (pdfcpu, Apache-2.0) would write subsets too, but it is a large
  dependency for one function and depguard allows no new module for
  shipped code without a decision of its own; the subset
  needs only a copy of a closed set of objects, which the existing parser
  already reads safely.
- **Only the pages.** The new file is a fresh catalog and page tree with
  each page's boxes, rotation, contents and (inherited) resources, and
  the objects these reference, renumbered and walked with a visited set
  (cycles end, a missing object becomes null). Resource categories keep
  only the names the page's content mentions, so a deck that gives every
  page all images does not send them all. Left behind on purpose: the
  catalog (outline, names, open action, AcroForm), annotations (links,
  form fields), `/AA`, `/A`, `/JS`, `/URI` and similar keys in any
  dictionary, any dictionary of an action, annotation, file
  specification, embedded file, page, page tree or catalog type, external
  stream data (`/F`), streams with a crypt filter, metadata and
  thumbnails. Strings are written in hex and names escaped, so nothing
  of the input is copied as syntax.
- **Tests.** Table tests with crafted files (actions and JavaScript in the
  catalog, page, annotations and a font; embedded files; a form XObject
  that draws itself; a page tree whose parent points to itself; missing
  objects; a stream past the size cap; encrypted files from qpdf) and a
  fuzz target whose every output must read back. Checked by hand on three
  real lecture decks with qpdf `--check` and a rendered page.

## Addendum 2026-12-31: the mirror's pipeline starts by hand

The GitLab mirror ran every check again on each push. That used up its free
compute minutes, and from then on every job failed without being run, on tags
too. GitHub runs the same steps on every push to `main` and every pull request,
and no launcher reads the mirror's packages, so `.gitlab-ci.yml` now starts only
by hand (`$CI_PIPELINE_SOURCE == "web"`), on `main` or on a tag. Its jobs, the
signing and the package upload are unchanged.
