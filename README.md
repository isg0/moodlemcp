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
3. a released binary from the project's GitLab Package Registry, when
   `MOODLEMCP_VERSION` names a release (such as `0.1.0`). The project is
   public, so no GitLab token is needed; one in `MOODLEMCP_GITLAB_TOKEN` or
   `GITLAB_TOKEN` is sent only if set (for a private fork). The download is
   checked against the release's `SHA256SUMS` and cached;
4. otherwise a build from the plugin's own source with your Go toolchain
   (Go 1.27 or newer; `GOTOOLCHAIN=auto` fetches it), cached in the plugin's
   data directory under a digest of the source, so it builds once per
   version.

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
3. Save it in a file only you can read:

   ```sh
   umask 077
   printf '%s\n' 'paste-the-token-here' > ~/.config/moodlemcp/token
   chmod 600 ~/.config/moodlemcp/token
   ```

The token is **full access to your Moodle account** for as long as it is
valid. Treat it like your password. You can reset it on the same page.

## Run the binary yourself

Get a binary in one of these ways:

- **From CI:** every pipeline on `main` builds Linux, macOS and Windows
  binaries for amd64 and arm64 plus `SHA256SUMS` as job artifacts
  (`release:build` job). Tagged versions are also in the project's Package
  Registry as package `moodlemcp`. Check the digest with
  `sha256sum -c SHA256SUMS --ignore-missing`.
- **From source:** `go build -trimpath -o moodlemcp ./cmd/moodlemcp`, or
  `scripts/release.sh` for every platform into `dist/`.

Then check that the site and the token work:

```sh
export MOODLE_URL=https://moodle.example.org
export MOODLE_TOKEN_FILE=~/.config/moodlemcp/token
moodlemcp check
```

`check` reads only the site info and prints the site name, your name, the
number of functions the token may call and whether writes are on. It never
prints the token.

### Configuration

Settings are read from flags, then the environment, then the config file;
the first one that sets a value wins.

| Flag | Environment | Config file key | Meaning |
| --- | --- | --- | --- |
| `--site` | `MOODLE_URL` | `site` | Moodle base URL (required) |
| `--token-file` | `MOODLE_TOKEN_FILE` | `tokenFile` | File with the token; refused if group or others can read it |
| | `MOODLE_TOKEN` | | The token itself (wins over a token file from the environment or config file) |
| `--allow-write` | `MOODLEMCP_ALLOW_WRITE` | `allowWrite` | Offer the write tools (default off) |
| `--courses 12,13` | | `courses` | Only these course ids; turns the generic read call off |
| `--rate` | | `ratePerMinute` | Most tool calls per minute (default 60) |
| `--http 127.0.0.1:8765` | | `http` | Serve Streamable HTTP instead of stdio |
| | `MOODLEMCP_HTTP_TOKEN` | | Bearer token HTTP clients must send (required for `--http`) |
| `--log-level` | | `logLevel` | `debug`, `info`, `warn`, `error` (stderr) |
| `--allow-private-site` | | `allowPrivateSite` | Allow plain http and private addresses (a local test Moodle only) |
| `--config` | | | Config file path |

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

It never holds the token itself: a `token` key is refused.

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

The server binds 127.0.0.1 unless you name another address (it warns when
you do), refuses credentials in the URL and cross-site browser requests,
and is stateless.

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
two to five Moodle requests, batched, answer concisely unless you ask for
`detail: "full"`, declare an output schema (structured content) and filter
by term: "this semester" is worked out from the course dates, or you give
`termFrom`/`termTo`. [docs/use-cases.md](docs/use-cases.md) maps typical
student, tutor and teacher questions to them.

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with due and open counts, grade, the next deadlines |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state (not submitted, draft, submitted, graded), overdue work, points |
| `moodle_grade_summary` | My points per course so far against the maximum, course total and rank; feedback with `detail: "full"` |
| `moodle_admission_progress` | How many points I still need for the exam admission, under the rule you state (or the host app's saved rule; never an invented one) |
| `moodle_whats_new` | What changed since yesterday (or any time): files, settings, my new grades, new forum discussions |

Teacher and tutor tools (group `teach`; they only work where Moodle gives
your account the grading capability, and show other people by name only,
live, never stored):

| Tool | Answers |
| --- | --- |
| `moodle_grading_queue` | Ungraded submissions across my courses, most urgent first; a participation overview per assignment with `detail: "full"` |
| `moodle_assignment_submissions` | Who has (not) submitted sheet 5, drafts, extensions, needs grading; per group for tutors |

Detail tools (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_site_info` | Site, Moodle release, you, how many functions the token may call |
| `moodle_my_courses` | Your courses with progress and dates |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions |
| `moodle_assignments` | Assignments with your submission and grading status |
| `moodle_grade_items` | Grade items of a course with your grade, average and rank |
| `moodle_calendar_events` | Course, group and activity events around today |
| `moodle_forum_discussions` | Forums of a course, or the discussions of one forum |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles only |
| `moodle_quizzes` | Quizzes with your best grade |
| `moodle_course_resources` | Pages, files, links and folders |
| `moodle_my_groups` | Your groups per course |
| `moodle_recordings` | BigBlueButton recordings |

`moodle_upcoming_deadlines` and `moodle_course_grades` were replaced by
`moodle_due` and `moodle_grade_summary` (see the ADR).

Discovery: `moodle_list_functions` (what the site offers, each marked read,
write or denied), `moodle_describe_function` and `moodle_call_readonly`
(any allowlisted read-only function).

Write tools (only with writes allowed): `moodle_mark_activity_done`,
`moodle_save_submission` (online text), `moodle_submit_assignment`,
`moodle_forum_post` (reply or new discussion).

## Security model

- **The token is full Moodle access.** Whoever has it can act as you.
  moodlemcp never logs or prints it, removes it from every answer
  (`token=` and `wstoken=` parameters, `tokenpluginfile.php` links,
  credential fields) and refuses it in the config file.
- **Read-only by default.** The write tools exist only when you allow
  writes (`--allow-write`, `MOODLEMCP_ALLOW_WRITE` or the plugin setting).
- **Every write asks for confirmation.** The first call returns a preview of
  exactly what would be sent and sends nothing. On 2026-07-28 with a client
  that can ask the user, the server asks through the client
  (`input_required`); otherwise it returns a one-time confirm token, valid
  10 minutes and only for the same arguments, and the assistant must call
  again with it. Write tools are marked `destructiveHint`, so clients ask
  before each call too.
- **Allowlists.** The generic call only runs functions on a read-only
  allowlist and refuses anything that writes, sends messages, logs in or
  reads other people's data. Writes go through a separate, short write
  allowlist and never through the generic call.
- **Network.** Only public addresses over HTTPS by default, no redirects, no
  proxy, size and time limits on every request (SSRF protection).
- **Nothing is stored.** Every answer is read live from Moodle. What the
  assistant receives does reach your AI provider and your client's chat
  history; see [Responsible use](docs/responsible-use.md).
- **Teacher tools never widen access.** They rely on Moodle's own
  capability checks, hand out counts or full names only (no ids, e-mail
  addresses or profiles), and a host can switch the whole `teach` group off.

## Development

```sh
scripts/check.sh          # fmt, lint, tests with the 90% coverage floor, vulnerabilities, licenses, release age
scripts/release.sh v0.1.0 # all release binaries into dist/
```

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
