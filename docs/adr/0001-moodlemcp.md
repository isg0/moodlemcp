# ADR 0001: moodlemcp, a Moodle MCP server for two hosts

- Status: accepted (work in progress)
- Date: 2026-12-12

## Context

the host app syncs a student's own Moodle data through the Moodle mobile web
service and already had a small read-only MCP endpoint. The user wants an
assistant to have live access to the whole of their Moodle, including
forums and other people's posts that the host app must never store, and later
to act in Moodle for them. That access should work on a laptop without the
app, and inside the app with its grants.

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
  own and dropped if it still names another entity), lenient decoding, the read and write allowlists, redaction), ported from
  the host app.
- `netguard`: the SSRF-safe HTTP client from the host app.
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
replicas must share `tools.Options.ConfirmKey`.

### Curated tools, plus discovery instead of one tool per function

The server has 15 read tools that cover what a student asks about. They
shape Moodle's answers (text instead of HTML, no ids of other users, files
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
- only calls functions on `moodle.WriteFunctions`, through
  `WS.Write`, never through the generic call;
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
- stdio is the default. HTTP needs `MOODLEMCP_HTTP_TOKEN`, binds
  127.0.0.1 by default, refuses credentials in the URL and refuses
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
3. a checked download from the GitLab Package Registry (with
   `MOODLEMCP_VERSION`; the project is public, so a GitLab token is sent
   only when one is set, for a private fork);
4. a build from the plugin's own source, cached under a digest of the
   source.

Plugin MCP servers have one command for every OS, so Windows relies on
`sh` from Git for Windows. `scripts/launch.ps1` serves PowerShell clients.

CI builds linux, darwin and windows binaries for amd64 and arm64
(CGO off, `-trimpath`) with `SHA256SUMS`:

- as artifacts on every main pipeline;
- uploaded to the Generic Package Registry on `vX.Y.Z` tags.

`go install github.com/isg0/moodlemcp/...` is not advertised until the vanity
domain serves a `go-import` meta tag.

### Supply chain

Every Go module must be at least 14 days old (the host app's policy;
`scripts/check-go-release-age.ts`). Other checks:

- `govulncheck` and `osv-scanner`;
- `go-licenses` with the same allowlist as the host app;
- golangci-lint with the host app's config.

Dev tools live in `devtools/` so the shipped module only depends on the
SDK.

## Later: `moodlemcp login`

Not built yet. The design:

- **Password login:** `moodlemcp login --site URL` asks for the user name
  and password on the terminal. It posts them to `login/token.php` with
  `service=moodle_mobile_app` and stores the token. This only works on
  sites that allow it.
- **SSO launch flow, as the host app's server-side sign-in does it:**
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
  - token acquisition;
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
| `moodle_overview` | 4 | users_courses; batch [assignments, quizzes, action events, course grades]; batch [submission status, quiz attempts] |
| `moodle_due` | 4 | as above without course grades |
| `moodle_grade_summary` | 3 | users_courses; batch [grade items per course] |
| `moodle_admission_progress` | 3 | users_courses; batch [assignments, grade items per course] |
| `moodle_whats_new` | 4, or 5 with forum detail | users_courses; batch [updates_since per course]; batch [contents without files per changed course]; batch [discussions per changed forum] |
| `moodle_grading_queue` | 4 | users_courses; batch [assignments filtered by `mod/assign:grade`]; batch [submission status per assignment] |
| `moodle_assignment_submissions` | 4 | users_courses; batch [assignments]; batch [list_participants] |

The counts include the site info. They hold when the site batches; the
tests assert each one against the fake Moodle.

### Shared rules

- **Concise by default.** `detail: "full"` adds dates, links, feedback,
  names and every list entry.
- **Structured output.** `Tool.OutputSchema` (JSON Schema 2020-12) is
  published as `outputSchema`. The tests validate every answer against it
  with `github.com/google/jsonschema-go`, which the SDK already depends
  on, so it is no new module.
- **Term.** "This semester" means started, not ended, and started at most
  210 days ago. The age check exists because Moodle's default end date is
  a year after the start. Hidden courses are left out. `term` can be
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

The `admission` package ports the host app's `internal/admission` rule and
status computation (ADR 0030 there), without per-task points: Moodle
grades a sheet as a whole. The rule's JSON is identical to the host app's:

- `combined`, `perSheet`, `allowedFails`, `expectedSheets`, `groups`;
- the states `reached`, `reachable`, `missed`, `unknown`, `no_rule`;
- trackers left out, bonus sheets counted as in the host app.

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

### What the host app has to do to supply its rule

1. Implement `tools.AdmissionRules` on the Policy (or Session) it passes
   for `/mcp/moodle`. Map the Moodle course id to the user's module,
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
