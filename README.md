# moodlemcp

> **Work in progress.** Open source under the Apache License 2.0.
> Interfaces and tool names may still change before 1.0.

moodlemcp is an [MCP](https://modelcontextprotocol.io) server that gives an
AI assistant live access to **your own Moodle** through the Moodle web
service: your courses and their contents, assignments with your submission
status, grades with averages and ranks, calendar and deadlines, forums,
quizzes, groups and recordings. It reads live and stores nothing.

It runs in two places:

- **On your own computer**, as a Claude Code plugin or as a standalone
  binary for any MCP client (stdio by default, Streamable HTTP on request).
- **Inside the the host app app** (later), which imports the Go packages and
  serves them at `/mcp/moodle` with its own grants and its stored token.

## Responsible use

Everything a tool returns (your grades, course material, forum posts,
other people's names) goes into your chat and so to your AI provider,
under its terms and retention. Use it with respect for other people's
data, course material and your institution's rules, and check important
answers in Moodle itself. You use moodlemcp at your own risk, without
warranty. Please read [docs/responsible-use.md](docs/responsible-use.md)
before you turn it on.

## Install as a Claude Code plugin

The repository is a Claude Code plugin marketplace with one plugin. Claude
Code fetches it with git; the project is public, so no account is needed:

```text
/plugin marketplace add https://gitlab.com/isg0/moodlemcp.git
/plugin install moodlemcp@moodlemcp
```

(`git@gitlab.com:isg0/moodlemcp.git` works as well if you prefer SSH.)

When you enable the plugin, Claude Code asks for:

| Setting | What to enter |
| --- | --- |
| Moodle site URL | The base address of your Moodle, such as `https://moodle.example.org` |
| Moodle token file | A file holding your token, readable only by you (`chmod 600`). Leave empty if you enter the token instead |
| Moodle token | The token itself; Claude Code keeps it in its credential store. Leave empty if you use a token file |
| Allow writes | Off by default. See [Security model](#security-model) |

The server shows up in `/mcp` as `plugin:moodlemcp:moodle`.

**Where the binary comes from.** The plugin's command is
`scripts/launch.sh`, which writes nothing to stdout (the MCP channel) and
never sees your Moodle token as an argument. It uses the first of:

1. `MOODLEMCP_BIN`, a binary you name yourself;
2. a prebuilt binary for your OS and CPU in the plugin's `dist/`, checked
   against `dist/SHA256SUMS` (it refuses one that does not match);
3. a released binary from the project's GitLab Package Registry. The
   version is `MOODLEMCP_VERSION` if set, else the plugin's own version
   (`version` in `.claude-plugin/plugin.json`, now `0.2.0`), so the plugin
   needs no Go. The download is checked against the release's `SHA256SUMS`
   and cached in the plugin's data directory together with that digest; the
   cached binary is checked again before every start;
4. otherwise a build from the plugin's own source with your Go toolchain
   (Go 1.27.4 or later), cached under a digest of the source, so it builds
   once per version. `MOODLEMCP_VERSION=source` skips the download and
   always takes this path.

Until a version is released, its download fails and the launcher says so on
stderr and builds from source.

Download details:

| Setting | Meaning |
| --- | --- |
| `MOODLEMCP_VERSION` | A release such as `1.2.3` (digits and dots, an optional `-suffix`), or `source`. Anything else is refused |
| `MOODLEMCP_GITLAB_URL`, `MOODLEMCP_GITLAB_PROJECT` | Another GitLab and project, for a private fork (default `https://gitlab.com`, `isg0%2Fmoodlemcp`) |
| `MOODLEMCP_GITLAB_TOKEN` | Sent only to the GitLab in `MOODLEMCP_GITLAB_URL`, never to the default one and never across a redirect. A generic `GITLAB_TOKEN` is not used |

**Signed releases (optional).** When the plugin holds a public key in
`scripts/minisign.pub`, the launcher also downloads `SHA256SUMS.minisig`
and refuses a release whose `SHA256SUMS` has no valid signature from that
key (it needs the `minisign` tool then; without it, it builds from source).
Without a key it checks the digests only and says so on stderr. The
project does not ship a key yet. CI signs a release with `scripts/sign.sh`
only when the CI variable `MINISIGN_SECRET_KEY` (type File, with
`MINISIGN_PASSWORD` if the key has one) exists.

On Windows the plugin needs `sh`, which Git for Windows provides. Clients
that start PowerShell instead can use `scripts/launch.ps1`, which follows
the same order (it has not been tested on Windows yet).

## Get a Moodle token

moodlemcp uses the token of the Moodle mobile web service, the one the
Moodle app uses. Getting it automatically comes later (see
[ADR 0001](docs/adr/0001-moodlemcp.md#later-moodlemcp-login)); for now:

1. In Moodle, open your profile menu, **Preferences**, **Security keys**
   (on some sites: **Manage security keys**).
2. Copy the key of the **Moodle mobile web service**. If there is none,
   open the Moodle app (or the site's mobile login page) once, then look
   again; some sites only allow the mobile service and no other.
3. Save it in a file only you can read (the parentheses keep the `umask`
   out of your shell):

   ```sh
   (
     umask 077
     mkdir -p ~/.config/moodlemcp
     printf '%s\n' 'paste-the-token-here' > ~/.config/moodlemcp/token
     chmod 600 ~/.config/moodlemcp/token
   )
   ```

   On Unix moodlemcp refuses a token file that group or others can read or
   that belongs to another user. On Windows it does not check this and
   warns; keep the file in your own profile folder.

The token is **full access to your Moodle account** for as long as it is
valid. Treat it like your password. You can reset it on the same page.

## Run the binary yourself

Get a binary in one of these ways:

- **From CI:** every pipeline on `main` builds Linux, macOS and Windows
  binaries for amd64 and arm64 plus `SHA256SUMS` as job artifacts
  (`release:build` job). Tagged versions are also in the project's Package
  Registry as package `moodlemcp`. Check the digest with
  `sha256sum -c SHA256SUMS --ignore-missing`, and a signed release's
  `SHA256SUMS.minisig` with
  `minisign -V -p minisign.pub -m SHA256SUMS -x SHA256SUMS.minisig`.
- **From source:** `go build -trimpath -o moodlemcp ./cmd/moodlemcp`, or
  `scripts/release.sh` for every platform into `dist/`.

Then check that the site and the token work:

```sh
export MOODLE_URL=https://moodle.example.org
export MOODLE_TOKEN_FILE=~/.config/moodlemcp/token
moodlemcp check
```

`check` reads only the site info and never prints the token. It prints:

```text
Site:      Example University (moodle.example.org), Moodle 4.5.1 (Build: 20241007)
User:      Alex Example (alex, id 1234)
Functions: 412 available: 160 readable by the generic call, 4 writable by the write tools, 248 denied
Batching:  on
Writes:    off (turn on with --allow-write, MOODLEMCP_ALLOW_WRITE=true or the plugin's Allow writes setting)
```

`Batching: off (slower)` means the site lacks
`tool_mobile_call_external_functions`, so each tool sends single requests.
A `Missing:` line names a Moodle function the token cannot call and the
tools that then answer with less or not at all.

### Configuration

Settings are read from flags, then the environment, then the config file;
the first one that sets a value wins.

| Flag | Environment | Config file key | Meaning |
| --- | --- | --- | --- |
| `--site` | `MOODLE_URL` | `site` | Moodle base URL (required). `https://` only; a bare host gets it. The address of a Moodle page (`/my`, `/login/index.php`, `/course/view.php?id=5`, `/index.php`) is cut back to the base address |
| `--token-file` | `MOODLE_TOKEN_FILE` | `tokenFile` | File with the token; refused if group or others can read it or another user owns it (Unix) |
| | `MOODLE_TOKEN` | | The token itself (wins over a token file from the environment or config file; `--token-file` wins over it) |
| `--allow-write` | `MOODLEMCP_ALLOW_WRITE` | `allowWrite` | Offer the write tools (default off). The variable takes `true`, `false`, `1` or `0`; anything else is an error |
| `--courses 12,13` | | `courses` | Only these course ids; turns the generic read call off. Positive whole numbers; a set but empty list (`--courses ""`, `"courses": []`) is an error, not "every course" |
| `--rate` | | `ratePerMinute` | Most tool calls per minute, at least 1 (default 60) |
| `--http 127.0.0.1:8765` | | `http` | Serve Streamable HTTP instead of stdio |
| `--allow-remote` | | `allowRemote` | Let `--http` listen on an address other computers can reach (default: loopback only) |
| | `MOODLEMCP_HTTP_TOKEN` | | Bearer token HTTP clients must send (required for `--http`, at least 32 characters) |
| `--log-level` | | `logLevel` | `debug`, `info` (default), `warn` or `error` (stderr); anything else is an error |
| `--allow-private-site` | | `allowPrivateSite` | Allow plain http and private addresses (a local test Moodle only) |
| `--config` | | | Config file path; an error if the named file does not exist |

`moodlemcp help` (or `--help`) prints the commands, flags, environment
variables and the config file path.

The config file is `config.json` in the `moodlemcp` folder of your user
config directory (`~/.config/moodlemcp/config.json` on Linux,
`~/Library/Application Support/moodlemcp/config.json` on macOS,
`%AppData%\moodlemcp\config.json` on Windows):

```json
{
  "site": "https://moodle.example.org",
  "tokenFile": "~/.config/moodlemcp/token"
}
```

It never holds the token itself: a `token` key is refused, and so is any
key moodlemcp does not know.

## Other MCP clients

### Claude Code without the plugin

```sh
claude mcp add moodle --scope user \
  --env MOODLE_URL=https://moodle.example.org \
  --env MOODLE_TOKEN_FILE="$HOME/.config/moodlemcp/token" \
  -- /path/to/moodlemcp
```

### Claude Desktop

In `claude_desktop_config.json` (Settings, Developer, Edit Config):

```json
{
  "mcpServers": {
    "moodle": {
      "command": "/path/to/moodlemcp",
      "env": {
        "MOODLE_URL": "https://moodle.example.org",
        "MOODLE_TOKEN_FILE": "/home/you/.config/moodlemcp/token"
      }
    }
  }
}
```

On Windows use the `.exe` path with forward slashes or doubled
backslashes.

### Any stdio client

Start `moodlemcp` (or `moodlemcp serve`) with `MOODLE_URL` and
`MOODLE_TOKEN_FILE` set; it speaks newline-delimited JSON-RPC on stdin and
stdout and logs to stderr.

### Streamable HTTP

```sh
export MOODLEMCP_HTTP_TOKEN=$(openssl rand -hex 32)
moodlemcp --http 127.0.0.1:8765
```

Clients connect to `http://127.0.0.1:8765/mcp` with the header
`Authorization: Bearer <MOODLEMCP_HTTP_TOKEN>`. For Claude Code:

```sh
claude mcp add --transport http moodle http://127.0.0.1:8765/mcp \
  --header "Authorization: Bearer $MOODLEMCP_HTTP_TOKEN"
```

The server stays on this computer: an address other computers can reach
(such as `0.0.0.0:8765`) needs `--allow-remote`, and then it warns. It
answers only requests whose `Host` header names the bind address,
`localhost`, `127.0.0.1` or `::1` (against DNS rebinding; a wildcard bind
has no such list), refuses credentials in the URL and cross-site browser
requests, and is stateless. Anyone who reaches the port and has the bearer
token can use your Moodle.

## Troubleshooting

**Where the messages are.** moodlemcp and its launcher write their
messages to stderr (stdout is the MCP channel). In Claude Code, `/mcp`
shows whether `plugin:moodlemcp:moodle` runs and its details; start
`claude --debug` to see the server's stderr. Standalone, run
`moodlemcp check` with the same settings: it shows the same startup errors
and tests the site and the token. Startup errors name the plugin setting
to fix in parentheses, such as "(plugin: the Moodle site URL setting)".

Starting up:

| Message | Fix |
| --- | --- |
| `no Moodle site: pass --site, set MOODLE_URL or put "site" in the config file` | Set the site URL |
| `no Moodle token: set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / "tokenFile" to a file that holds it` | Enter the token or a token file ([Get a Moodle token](#get-a-moodle-token)) |
| `the Moodle token looks wrong (empty, too short, too long or with spaces)` | Copy the key again, without spaces or line breaks inside |
| `the token file … is readable by other users (mode …); run: chmod 600 …` | Run the `chmod` it names |
| `the token file … belongs to another user; keep the token in a file of your own` | Create the file as yourself |
| `cannot read the token file …` / `the token file … is not a regular file` | Check the path; it must be a plain file |
| `the Moodle address must be the site's base URL, such as https://moodle.example.org` | Use the address of the Moodle home page, without a query |
| `the Moodle address must use https:// (use --allow-private-site only for a local test site)` | Use `https://` |
| `MOODLEMCP_ALLOW_WRITE must be true or false (or 1 or 0)` | Fix the value (the plugin sets it from Allow writes) |
| `course ids are positive whole numbers, such as --courses 12,345` / `the course list is empty: …` | Name course ids, or leave the course setting out for every course |
| `--rate must be at least 1 (tool calls per minute)` | Use 1 or more |
| `the log level must be debug, info, warn or error (--log-level, config logLevel)` | Use one of these |
| `the config file … does not exist (--config)` | Fix the `--config` path |
| `config file … must not hold a token (…)` | Move the token into a token file and name it in `"tokenFile"` |
| `HTTP mode needs MOODLEMCP_HTTP_TOKEN, a bearer token of at least 32 characters (for example: openssl rand -hex 32)` | Set a long bearer token |
| `--http on an address other computers can reach needs --allow-remote; use 127.0.0.1:port to stay on this computer` | Bind `127.0.0.1`, or add `--allow-remote` if you mean it |

Reaching Moodle (`check` and every tool):

| Message | Fix |
| --- | --- |
| `the Moodle site refused the token: it is wrong, was reset or has expired; copy the key again under Preferences, Security keys` | Copy the key again |
| `the Moodle site refused the token: the site has the mobile app service off or the token is not one for it; …` | Use the key of the **Moodle mobile web service**, or ask the site's administrators |
| `the Moodle site refused the token: your Moodle profile is not complete; sign in to Moodle in a browser and complete it` | Complete your profile in Moodle |
| `this does not look like the Moodle base address (use the address of the Moodle home page)` | The address redirects, is not Moodle's base address, or a web page (HTML) answered instead of the web service, such as a login, portal or proxy page in front of the site; use the home page address |
| `the Moodle site is unavailable right now (HTTP 503: maintenance, overload or a failing proxy); try again later` | The site answered with a server error (5xx, the number in parentheses), for example during maintenance; try again later |
| `the Moodle site could not be found: check the address and your connection` | Check the spelling of the address and your network |
| `the Moodle address points to a private or reserved network address, which is not allowed (…)` | moodlemcp only talks to public addresses; `--allow-private-site` is for a local test site |
| `Moodle did not answer in time` / `Moodle could not be reached; try again later` | The site is slow or down; try again later. The task tools keep what they read before the time ran out (see `errors` below) |
| `argument … (in name order) has an invalid name: use letters, digits and underscores, up to 60` / `an argument name inside argument … (in name order) is invalid: …` | An argument name of `moodle_call_readonly`; arguments are counted in name order, and the name itself is never repeated |
| `this Moodle site does not offer … to this token` / `Moodle refused … (code)` | The site or your role does not allow that function; `check` lists what is missing |
| `too many Moodle calls; try again in … seconds` | The `--rate` limit; wait, or raise it |
| `this Moodle course is not part of this connection's access` | The course is outside `--courses` |
| `Moodle refused: the token's user may not see other participants' submissions here (a teacher or tutor role in this course is needed)` | Teacher tools need a teacher or tutor role in that course |
| `the write may have been applied; check Moodle before trying again` | Look in Moodle before you repeat the write |
| `this confirmation is unknown, used or expired; …` / `the preview changed since the confirmation …` | Call the write tool again without `confirm` for a new preview |

The plugin launcher:

| Message | Fix |
| --- | --- |
| `could not download … from GitLab; building from source instead …` | No network, or the version is not released yet; it builds from source if Go is there |
| `no prebuilt binary for … and no Go toolchain to build one: …` | Install Go 1.27.4 or later, set `MOODLEMCP_VERSION` to a released version, or set `MOODLEMCP_BIN` |
| `MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or "source"` | Fix `MOODLEMCP_VERSION` |
| `the download of … does not match its SHA256SUMS; not using it` / `dist/… does not match dist/SHA256SUMS; refusing to run it` | A broken or changed download; try again, and report it if it stays |
| `the SHA256SUMS of release … has no valid signature from the plugin's key; refusing it` | The release is not signed by the plugin's key; do not use it, and report it |

## Supported Moodle versions

moodlemcp supports two Moodle lines:

| Line | Today | Why |
| --- | --- | --- |
| The current LTS (long-term support) line | 4.5 | Most universities stay on the LTS |
| The newest stable 5.x line | 5.3 | Where sites upgrade to next |

Development versions (`main`, `dev`, beta and release candidates) are not
supported. moodlemcp still runs against them, but answers may differ. When
Moodle releases a new LTS or a new stable line, the supported lines move
with it. In both lines the site must offer the Moodle mobile web service
(see [Get a Moodle token](#get-a-moodle-token)).

Every function moodlemcp calls was checked against the source of Moodle
4.5.17 and 5.3.2: its parameters and the answer fields moodlemcp reads.
The tests run against a fake Moodle that models both lines, 4.5 and 5.3.
`moodlemcp check` and `moodle_list_functions` say whether your site's
release is supported (for example `Moodle 4.5.17: supported (LTS 4.5)`).
[docs/moodle-versions.md](docs/moodle-versions.md) lists the tested
releases and the differences between the lines.

## Protocol versions

moodlemcp uses the official MCP Go SDK (v1.9.0) and supports:

- **2026-07-28**, preferred: stateless, no `initialize`, per-request
  `_meta`, `server/discover`, the `MCP-Protocol-Version`, `Mcp-Method` and
  `Mcp-Name` headers over HTTP, `ttlMs`/`cacheScope` on lists, and
  multi-round-trip requests (`input_required`) for write confirmations;
- **2025-11-25, 2025-06-18 and 2025-03-26** with the `initialize`
  handshake.

## Tools

**Start here (one call per question).** These read everything they need in
two to five Moodle requests, batched (a few more with many courses), and
filter by term: "this semester" is worked out from the course dates, or you
give `term` (`past`, `future`, `all`) or `termFrom`/`termTo`.
[docs/use-cases.md](docs/use-cases.md) maps typical student, tutor and
teacher questions to them.

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with your role, due and open counts, grade, the next deadlines |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state (not submitted, draft, submitted, graded), overdue work, points |
| `moodle_grade_summary` | My points per course so far against the maximum, course total and rank; with `detail: "full"` every grade item with range, letter, weight, average, rank, feedback and graded date |
| `moodle_admission_progress` | How many points I still need for the exam admission, under the rule you state (or the host app's saved rule; never an invented one) |
| `moodle_whats_new` | What changed since yesterday (or any time): files, settings, my new grades, new forum discussions |

Teacher and tutor tools (group `teach`; they only work where Moodle gives
your account the grading capability, skip the courses where you are a
student, and show other people by name only, live, never stored):

| Tool | Answers |
| --- | --- |
| `moodle_grading_queue` | Ungraded submissions across my courses, most urgent first; a participation overview per assignment with `detail: "full"`. Courses where you are a student are counted in `skipped` (named with a note in `skippedCourses` with `detail: "full"`) |
| `moodle_assignment_submissions` | Who has (not) submitted sheet 5, drafts, extensions, needs grading; per group (`groupId`, or `group` with a part of the group's name). In a course where you are a student it answers with a `note` and lists nobody |

Detail tools (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_my_courses` | Your courses with your role, progress and dates |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions |
| `moodle_assignments` | Assignments with your submission and grading status (this semester's courses, or one course) |
| `moodle_calendar_events` | Course, group and activity events around today |
| `moodle_forum_discussions` | Forums of a course, or the discussions of one forum |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles only |
| `moodle_quizzes` | Quizzes with your best grade |
| `moodle_course_resources` | Pages, files, links and folders |
| `moodle_my_groups` | Your groups per course |
| `moodle_recordings` | BigBlueButton recordings |

Every tool above answers concisely unless you ask for `detail: "full"`, and
declares an output schema (structured content, with the same JSON as text).
A few fields can appear in any answer:

| Field | Meaning |
| --- | --- |
| `timezone`, `timezoneNote` | Every answer with times names the zone they are in: your Moodle time zone (an IANA name such as `Europe/Berlin`). Each time is to the minute with its offset (`2026-12-15T00:00+01:00`; UTC ends in `Z`). `timezoneNote` says why it is not your own zone when that could not be read (hidden by the site, not a zone name): then the site's zone, else UTC |
| `errors`, `incomplete` | A part could not be read (Moodle refused it, a function the site lists failed, time ran out). The answer lists what is missing instead of looking empty. When the time runs out, `moodle_due`, `moodle_overview`, `moodle_grade_summary`, `moodle_admission_progress` and `moodle_whats_new` answer what they read so far, with "Moodle did not answer in time; the answer is incomplete" in `errors` (and each read it cut short, followed by "Moodle did not answer in time"); they fail only if nothing was read yet |
| `truncated`, `omitted` | A list hit a cap (for example 60 assignments or 60 courses) and counts what it left out. Assignments and quizzes keep what is due closest to now, courses the ones that started last. An answer above the output cap loses list entries and is marked `truncated` instead of failing |
| `term.excluded`, `term.note` | How many of your courses the term left out (names with `detail: "full"`). The `note` says how to reach the others: when the current term is empty, or when the course cap kept only the 60 courses that started last. `moodle_my_groups` has the same cap and `note` |
| `rolesOmitted`, `note` | `moodle_my_courses` reads the roles of at most 60 courses, the ones that started last; the others show role `unknown`, counted in `rolesOmitted` and explained in `note` |

**Times in your time zone.** Times are in the zone Moodle shows you your
own dates in, read from Moodle as Moodle works it out: the site's forced
zone if the admin set one, else the zone of your Moodle profile, else (for
"default") the site's zone. So a student abroad or in an online course of
another country sees deadlines in their own time. The zone comes with the
tool's first requests (`core_user_get_users_by_field` for your own profile
only, `tool_mobile_get_config` for the site's zone settings), in the same
batch, so it costs no extra round trip. "Today", the `days` windows of
`moodle_due` and `moodle_overview` and a `since` date of `moodle_whats_new`
are whole days of that zone. A host app that knows the zone can name it
instead (`tools.ZoneSession`); then nothing is read. The zone database is
built into the binary (Go's `time/tzdata`, about 420 KB), so zones resolve
on Windows and minimal systems too.

**Your role per course.** `moodle_overview` and `moodle_my_courses` show
`role` for each course: `student`, `tutor` (non-editing teacher), `teacher`
(editing teacher, manager or course creator) or `unknown` (no role, only
roles the site made itself, or the role could not be read, as for a hidden
course). Several roles give the highest. The role comes from your own
course profile (`core_user_get_course_user_profiles`, asked only for your
own user id), read in a batch the tool sends anyway. On a site without
that function, the overview shows `tutor` for a course where Moodle's
grading summary shows you grade, and `unknown` elsewhere. `moodle_my_courses`
reads the roles of at most 60 courses (the ones that started last); the
others show `unknown`. The teacher tools
skip only the courses where your role is `student`; with `unknown`, Moodle
decides.

Discovery: `moodle_list_functions` starts with the site (name, address,
Moodle release), you (name and user id), how many functions the token may
call and whether batching is on, then lists those functions, each marked
read, write or denied. `moodle_describe_function` explains one function and
`moodle_call_readonly` runs any allowlisted read-only function.

Write tools (only with writes allowed): `moodle_mark_activity_done`,
`moodle_save_submission` (online text), `moodle_submit_assignment`,
`moodle_forum_post` (reply or new discussion).

Removed tools: `moodle_upcoming_deadlines` and `moodle_course_grades` (use
`moodle_due` and `moodle_grade_summary`), `moodle_grade_items` (use
`moodle_grade_summary` with `courseId` and `detail: "full"`) and
`moodle_site_info` (use `moodle_list_functions`). See the ADR.

## Security model

- **The token is full Moodle access.** Whoever has it can act as you.
  moodlemcp never logs or prints it, removes it from every answer
  (`token=` and `wstoken=` parameters, `tokenpluginfile.php` links,
  credential fields such as `privatetoken` or `userprivateaccesskey`, and
  `token=...`-style credentials in plain text) and refuses it in the config
  file.
- **Read-only by default.** The write tools exist only when you allow
  writes (`--allow-write`, `MOODLEMCP_ALLOW_WRITE` or the plugin setting).
  The client's read path itself refuses every function on the write
  allowlist or with a write verb in its name, so a read tool cannot write
  even by mistake.
- **Every write asks for confirmation.** The first call returns a preview of
  exactly what would be sent and sends nothing. On 2026-07-28 with a client
  that can ask the user, the server asks through the client
  (`input_required`); otherwise it returns a one-time confirm token, valid
  10 minutes and only for the same arguments and the same preview, and the
  assistant must call again with it. If Moodle's data changed so that the
  preview would differ, the confirmation is refused and a new preview is
  needed. Write tools are marked `destructiveHint`, so clients ask before
  each call too.
- **Write results are honest.** A write answers `sent: true` and
  `accepted: false` with Moodle's warning codes (`moodleWarnings`) when
  Moodle answered with warnings or `status: false`. When the request left
  but no readable answer came back (a timeout, a cut answer), it says "the
  write may have been applied; check Moodle before trying again".
- **Confirmations are single-use.** Pending confirmations live in a
  `tools.ConfirmStore`, in memory by default. A host that runs several
  replicas must give them one shared store and one `ConfirmKey`, or a
  confirmation used on one replica would verify once more on another.
- **Allowlists.** The generic call only runs functions on a read-only
  allowlist and refuses anything that writes, sends messages, logs in or
  reads other people's data. It also refuses any user id argument
  (`userid`, `userids[...]`, any case) other than your own, and strips
  e-mail addresses, profile picture links and other people's user ids from
  its answers; names stay, as Moodle shows them to you. The `core_user_`
  functions (profiles and roles, including
  `core_user_get_course_user_profiles`) stay off the generic call; only the
  overview and my courses read your own role. `moodle_describe_function`
  (and `moodle_list_functions`, where the site offers it) gives the reason: "other people's profiles and
  roles; moodle_overview and moodle_my_courses show the user's own role per
  course". Writes go through a
  separate, short write allowlist and never through the generic call.
- **Each tool is limited to its functions.** Every tool's Moodle session
  allows only the functions the tool declares (plus the site info);
  anything else is refused before it is sent. Only the generic call is not
  limited this way; the read-only allowlist bounds it.
- **Arguments are checked.** Every call's arguments are checked against
  the tool's input schema before anything is sent; the error names the
  field, never its value.
- **Network.** Only public addresses over HTTPS by default, no redirects, no
  proxy, size and time limits on every request (SSRF protection).
- **HTTP mode stays local.** It needs a bearer token of at least 32
  characters, binds only to loopback unless `--allow-remote` is given, and
  checks the `Host` header against DNS rebinding.
- **Nothing is stored.** Every answer is read live from Moodle. What the
  assistant receives does reach your AI provider and your client's chat
  history; see [Responsible use](docs/responsible-use.md).
- **Teacher tools never widen access.** They rely on Moodle's own
  capability checks, hand out counts or full names only (no ids, e-mail
  addresses or profiles), and a host can switch the whole `teach` group off.
  Your role per course is read from your own profile only, never anybody
  else's.

## Development

```sh
scripts/check.sh          # fmt (also shell syntax), lint, tests with the race detector and the coverage floor, vulnerabilities, licenses, release age
scripts/release.sh v0.1.0 # all release binaries into dist/
```

Steps can run alone: `scripts/check.sh fmt lint test`. CI runs the same
script. The coverage floor is in `scripts/go-coverage-min` (now 91.5%); it
is raised when coverage rises and never lowered. Building needs Go 1.27.4
or later.

Contributions: [CONTRIBUTING.md](CONTRIBUTING.md). Security problems: a
confidential issue, see [SECURITY.md](SECURITY.md). Changes:
[CHANGELOG.md](CHANGELOG.md).

Tests never contact a real Moodle: `internal/testmoodle` is a fake Moodle
with synthetic data. Design notes are in
[docs/adr/0001-moodlemcp.md](docs/adr/0001-moodlemcp.md).

## Origin and license

moodlemcp was extracted from the host app (`the host app`) by its author,
Alexander Butenschön. The Moodle client, batching, allowlists, redaction,
lenient decoding, the SSRF-safe HTTP client (`netguard`) and the fake
Moodle are ported from the host app's `the host app's code`,
`the host app's code`, `the host app's code` and
`the host app's code`; the original copyright and authorship stay
with their author, who licenses moodlemcp under the Apache License 2.0.
See [LICENSE](LICENSE) and [NOTICE](NOTICE).
