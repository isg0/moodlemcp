# moodlemcp

moodlemcp is an [MCP](https://modelcontextprotocol.io) server that gives an
AI assistant live access to **your own Moodle** through the Moodle web
service: courses and their contents, assignments with your submission
status, grades, deadlines, forums, notifications, quizzes and the course
files as text, plus a search across your courses. It reads live, saves
files only into a folder you approve, and writes to Moodle only when you
turn writes on.

> Open source under the Apache License 2.0. Versions follow Semantic
> Versioning: tool names and settings change only in a major version.

moodlemcp runs on your own computer, as a Claude Code plugin or as a
standalone binary for any MCP client (stdio by default, Streamable HTTP on
request). Its Go packages can also be built into another app
([Using moodlemcp with other servers and apps](#using-moodlemcp-with-other-servers-and-apps)).

## Quick start

**Let your agent set it up.** Paste this into Claude Code, Codex, Cursor or
another coding agent, with your Moodle's address:

```text
Set up moodlemcp for my Moodle at https://moodle.example.org by following
https://github.com/isg0/moodlemcp/blob/main/docs/agent-setup.md
```

**As a Claude Code plugin** (no Go needed; the plugin downloads the release
binary for your system and checks it):

1. In Claude Code:

   ```text
   /plugin marketplace add isg0/moodlemcp
   /plugin install moodlemcp@moodlemcp
   ```

2. Enter your Moodle's address in the plugin's settings and leave the two
   token fields empty. If moodlemcp is already set up on this computer
   (`moodlemcp login`), leave every field empty: the plugin finds the site
   and the token on its own. The **Data folder** is optional; name one for
   downloads and the course graph.

3. Ask Claude "log me in to Moodle". The `moodle_login` tool opens Moodle's
   sign-in page in your browser, single sign-on included; sign in and allow
   the browser to open the `moodlemcp://` link. The token is stored like
   `moodlemcp login` stores it, and every tool works without a restart. On
   macOS, run the `moodlemcp login --browser` command it names in a
   terminal instead.

   **Manual fallback.** When `moodle_login` cannot sign in (it answers
   `use_terminal` and says why), run the plugin's own binary in a
   terminal; `release-1.1.0` is the plugin's version, and on macOS the file
   is `moodlemcp-darwin-arm64` or `moodlemcp-darwin-amd64`:

   ```sh
   ~/.claude/plugins/data/moodlemcp-moodlemcp/bin/release-1.1.0/moodlemcp-linux-amd64 login --browser --site https://moodle.example.de
   ```

   It stores the token where the plugin finds it; the plugin's tools work
   at once.

4. Run `/mcp`: the server shows up as `plugin:moodlemcp:moodle`. All
   settings: [Install as a Claude Code plugin](#install-as-a-claude-code-plugin).

**As a plugin in Codex, GitHub Copilot CLI or Gemini CLI** (no Go and no
binary to download either; the same launcher fetches and checks it):

```sh
# Codex
codex plugin marketplace add isg0/moodlemcp
codex plugin add moodlemcp@moodlemcp
# GitHub Copilot CLI
copilot plugin marketplace add isg0/moodlemcp
copilot plugin install moodlemcp@moodlemcp
# Gemini CLI (asks for the site; every setting may stay empty)
gemini extensions install https://github.com/isg0/moodlemcp
```

Then ask "log me in to Moodle at https://moodle.example.org". Codex and
Copilot plugins have no settings, so `moodle_login` takes the address and
saves it for later runs. More: [docs/plugin.md](docs/plugin.md#other-agents).

**For any other MCP client:**

1. Get the binary: download it for your system from
   [GitHub Releases](https://github.com/isg0/moodlemcp/releases) (check it
   with `sha256sum -c SHA256SUMS --ignore-missing`), or with Go 1.27.4 or
   later: `go install github.com/isg0/moodlemcp/cmd/moodlemcp@latest`.
   Other ways: [Run the binary yourself](#run-the-binary-yourself).

2. Add it with your client's own command, for example Codex:

   ```sh
   codex mcp add moodle --env MOODLE_URL=https://moodle.example.org -- "$(command -v moodlemcp)"
   ```

   Gemini CLI, Copilot, OpenCode, VS Code, Cursor and Claude Desktop:
   [Other MCP clients](#other-mcp-clients).

3. Restart the client and ask "log me in to Moodle": `moodle_login` opens
   Moodle's sign-in page in your browser and stores the token. Or sign in
   once in a terminal with `moodlemcp login --browser --site
   https://moodle.example.org` ([Get a Moodle token](#get-a-moodle-token)).

Then ask your assistant, for example, "What do I have to hand in this
week?" or "How many points do I still need for the exam admission?".

## Contents

- [Responsible use](#responsible-use)
- [Install as a Claude Code plugin](#install-as-a-claude-code-plugin)
- [Get a Moodle token](#get-a-moodle-token)
- [Run the binary yourself](#run-the-binary-yourself) and
  [configuration](#configuration)
- [Other MCP clients](#other-mcp-clients)
- [What it can do](#what-it-can-do) and [prompts](#prompts)
- [Security model](#security-model)
- [Troubleshooting](#troubleshooting)
- [Supported Moodle versions](#supported-moodle-versions) and
  [protocol versions](#protocol-versions)
- [Development](#development)
- [Using moodlemcp with other servers and apps](#using-moodlemcp-with-other-servers-and-apps)

Reference pages in `docs/`:

| Page | What it covers |
| --- | --- |
| [login.md](docs/login.md) | Every way to sign in, where the token is stored, which token is used, the link handler |
| [tools.md](docs/tools.md) | Every tool and argument, term and semester filters, answer fields, time zones, downloads, the course graph |
| [prompts.md](docs/prompts.md) | How the prompts work, the templates, LaTeX and Typst safety, executed checks |
| [security-model.md](docs/security-model.md) | The security model in full |
| [troubleshooting.md](docs/troubleshooting.md) | Every message and its fix |
| [plugin.md](docs/plugin.md) | How the plugin finds, downloads, checks or builds the binary |
| [use-cases.md](docs/use-cases.md) | Typical student, tutor and teacher questions and the tools that answer them |
| [reading-files.md](docs/reading-files.md) | How course files are read |
| [moodle-versions.md](docs/moodle-versions.md) | Tested Moodle releases and the differences between the lines |
| [responsible-use.md](docs/responsible-use.md) | Where your data goes and how to use moodlemcp responsibly |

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
/plugin marketplace add https://github.com/isg0/moodlemcp.git
/plugin install moodlemcp@moodlemcp
```

When you enable the plugin, Claude Code asks for:

| Setting | What to enter |
| --- | --- |
| Moodle site URL | The base address of your Moodle, such as `https://moodle.example.org`. Leave empty if `moodlemcp login` or `moodlemcp token set` saved it, or the config file names it |
| Moodle token file | Optional. A file holding your token, readable only by you (`chmod 600`). Most people leave it empty and sign in with `moodle_login` |
| Moodle token | Optional, only if you copy your key from Moodle's **Security keys** page; Claude Code keeps it in its credential store. Leave empty to sign in with `moodle_login` (sites with single sign-on often have no such page) |
| Data folder | An existing folder moodlemcp may write to: downloads go there and the course graph lives there. Leave empty to use `dataDir` from the config file, where moodlemcp keeps the folder it last started with; without either, downloads ask for a folder and the graph tools are off |
| Account | Leave empty with one Moodle login. A name such as `tutor` gives this login its own config and token, for a second login next to another server ([Several logins](docs/login.md#several-logins-other-sites-and-other-accounts)) |
| Allow writes | Off by default. See [Security model](#security-model) |
| Tools | Offer only these tools: tool names or the groups `read`, `discovery`, `teach`, `write`, comma-separated. Empty: every tool |
| Denied tools | Never offer these tools or groups. Wins over Tools. Empty: none |

Every setting is optional. An empty one means "use what moodlemcp is
already set up with": the site and the token that `moodlemcp login` or
`moodlemcp token set` stored ([Get a Moodle token](#get-a-moodle-token)),
and the config file ([Configuration](#configuration)). So after a
`moodlemcp login` on this computer, leave every field empty. Without a
token the server starts all the same: the tools say to sign in, and
`moodle_login` does it in the browser
([docs/login.md](docs/login.md#from-the-chat-moodle_login)). With no site
anywhere, moodlemcp takes the one site a stored login is for
([docs/login.md](docs/login.md#finding-the-site)). Change the
settings later under `/plugin`, Installed, moodlemcp, **Configure
options**, or in `/config`.

The server shows up in `/mcp` as `plugin:moodlemcp:moodle`.

The plugin needs no Go: its launcher downloads the release binary of the
plugin's version from
[GitHub Releases](https://github.com/isg0/moodlemcp/releases) and checks it
against the release's `SHA256SUMS` (and its signature, where minisign 2 is
installed). Only a version without a release, such as a pre-release,
builds from source with your Go toolchain (Go 1.27.4 or later). On
Windows the plugin needs `sh` from Git for Windows, or use
`scripts/launch.ps1`. The full order, the download settings for forks and
GitHub Enterprise, and signed releases: [docs/plugin.md](docs/plugin.md).

## Get a Moodle token

moodlemcp uses the token of the Moodle mobile web service, the one the
Moodle app uses. The token is **full access to your Moodle account** for as
long as it is valid. Treat it like your password. You can reset it on the
Security keys page in Moodle.

There are three ways to get it:

| Your site | Command |
| --- | --- |
| You log in on Moodle's own login page | `moodlemcp login --site https://moodle.example.org` asks for your user name and password (never stored) |
| Single sign-on (Shibboleth, SAML, Microsoft), or no Security keys page | `moodlemcp login --browser --site https://moodle.example.org` opens Moodle in your browser; you sign in there |
| Any site | In Moodle: profile menu, **Preferences**, **Security keys**. Copy the key of the **Moodle mobile web service**, then run `moodlemcp token set --site https://moodle.example.org` and paste it |

After `login --browser`, Moodle opens a link that launches the app. On
Linux, the BSDs and Windows moodlemcp registers itself for these links, so
the link comes back by itself when you allow the browser to open it. On
macOS, or when nothing comes back, right-click the link, choose **Copy
link address** and paste it at the prompt. On a shared machine use
`--paste`; see [docs/login.md](docs/login.md#linux-the-bsds-and-windows).

**Where the token is stored.** `login` and `token set` take `--store`:

- `keyring` (the default where there is one): the system keyring, one
  entry per site. On Linux and the BSDs the Secret Service with
  `secret-tool` (Debian, Ubuntu: package `libsecret-tools`); on macOS the
  login Keychain. Not on Windows.
- `file` (the default without a keyring): a token file only you can read,
  by default `~/.config/moodlemcp/token` on Linux.

Neither command ever prints the token. `moodlemcp token status` shows
which token is used and where it comes from; `moodlemcp token delete`
removes it.

The details are in [docs/login.md](docs/login.md): what the browser login
registers and how to undo it, which token wins when several are set, why a
token file is bound to its site, the keyring without a desktop session,
and how to write a token file yourself.

## Run the binary yourself

Get a binary in one of these ways:

- **With Go:** `go install github.com/isg0/moodlemcp/cmd/moodlemcp@latest`
  (or `@v1.2.3` for a release).
- **Prebuilt:** CI runs on GitHub and on the GitLab mirror
  (`gitlab.com/isg0/moodlemcp`). Every pipeline on `main` builds Linux,
  macOS and Windows binaries for amd64 and arm64 plus `SHA256SUMS` as
  artifacts. Tagged versions go to
  [GitHub Releases](https://github.com/isg0/moodlemcp/releases), where the
  plugin's launcher downloads from, and to the mirror's Package Registry
  as package `moodlemcp`. Check the
  digest with `sha256sum -c SHA256SUMS --ignore-missing`, and a signed
  release's `SHA256SUMS.minisig` with
  `minisign -V -p minisign.pub -m SHA256SUMS -x SHA256SUMS.minisig`. The
  key is SLH-DSA, a post-quantum signature, so this needs minisign 2.0 or
  later; the launcher checks the signature itself where such a minisign is
  installed, and otherwise checks `SHA256SUMS` alone and says so.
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
Site:      Example University (moodle.example.org), Moodle 4.5.17 (Build: 20261207)
Support:   Moodle 4.5.17: supported (LTS 4.5)
User:      Alex Example (alex, id 1234)
Functions: 412 available: 160 readable by the generic call, 7 writable by the write tools, 247 denied
Batching:  on
Writes:    off (turn on with --allow-write, MOODLEMCP_ALLOW_WRITE=true or the plugin's Allow writes setting)
Data:      none: moodle_download asks the user to approve each folder (stdio only); --data-dir DIR or MOODLEMCP_DATA_DIR saves into DIR/downloads without asking
Token:     the keyring
```

- `Support:` says whether moodlemcp supports the site's Moodle release
  ([Supported Moodle versions](#supported-moodle-versions)).
- `Update:` and `Changed:` lines appear once the site's Moodle was
  updated, and say what that changed for moodlemcp
  ([moodle-versions.md](docs/moodle-versions.md#when-the-site-is-updated)).
  `check --releases` also compares the site with Moodle's newest releases;
  it asks GitHub for them.
- `Batching: off (slower)` means the site lacks
  `tool_mobile_call_external_functions`, so each tool sends single
  requests.
- A `Missing:` line names a Moodle function the token cannot call and the
  tools that then answer with less or not at all, for example:

  ```text
  Missing:   core_user_get_course_user_profiles (the token cannot call it; moodle_overview, moodle_my_courses, moodle_grading_queue, moodle_assignment_submissions answer with less or not at all)
  Missing:   core_user_get_users_by_field (the token cannot call it; times are in the site's time zone or UTC, not the user's own)
  ```

With the plugin, run the same check through its launcher:
[docs/plugin.md](docs/plugin.md#running-check-through-the-launcher).

### Configuration

Settings are read from flags, then the environment, then the config file;
the first one that sets a value wins.

| Flag | Environment | Config file key | Meaning |
| --- | --- | --- | --- |
| `--site` | `MOODLE_URL` | `site` | Moodle base URL (required; the server and the sign-ins keep the last one for later runs, [Signing in](docs/login.md#the-site-and-the-data-folder-are-saved-too)). `https://` only; a bare host gets it. The address of a Moodle page (`/my`, `/login/index.php`, `/course/view.php?id=5`, `/index.php`) is cut back to the base address |
| `--token-file` | `MOODLE_TOKEN_FILE` | `tokenFile` | File with the token; refused if group or others can read it or another user owns it (Unix) |
| | `MOODLE_TOKEN` | | The token itself (wins over a token file from the environment or config file; `--token-file` wins over it) |
| `--allow-write` | `MOODLEMCP_ALLOW_WRITE` | `allowWrite` | Offer the write tools (default off). The variable takes `true`, `false`, `1` or `0`; anything else is an error |
| `--tools moodle_due,discovery` | `MOODLEMCP_TOOLS` | `tools` | Offer only these tools: tool names or the groups `read`, `discovery`, `teach`, `write`, `local`, `graph` (comma-separated or repeated; `moodlemcp tools` lists them). An unknown tool or group name is an error. It never turns writes on |
| `--deny-tools teach` | `MOODLEMCP_DENY_TOOLS` | `denyTools` | Never offer these tools or groups; wins over `--tools`. Unlike the other settings, the three add up: a tool any of them denies stays denied |
| `--data-dir ~/Uni` | `MOODLEMCP_DATA_DIR` | `dataDir` | The folder moodlemcp writes to without asking, which must exist. Off by default; the server saves it in the config file. See below |
| `--account tutor` | `MOODLEMCP_ACCOUNT` | | A name for a further login, with its own config file, token file and keyring entries ([Several logins](docs/login.md#several-logins-other-sites-and-other-accounts)). Empty: the one default login |
| `--courses 12,13` | | `courses` | Only these course ids; turns the generic read call off. Positive whole numbers; a set but empty list (`--courses ""`, `"courses": []`) is an error, not "every course" |
| `--rate` | | `ratePerMinute` | Most tool calls per minute, at least 1 (default 60) |
| `--http 127.0.0.1:8765` | | `http` | Serve Streamable HTTP instead of stdio |
| `--allow-remote` | | `allowRemote` | Let `--http` listen on an address other computers can reach (default: loopback only) |
| `--allowed-host mcp.example.org` | | | A further host name the HTTP server answers to, such as a reverse proxy's name (repeatable; no scheme or port) |
| `--max-output` | | | Most bytes of one tool answer, at least 10000 (default 80000, about 20 000 tokens of the model's context); longer lists are cut and marked `truncated` |
| | `MOODLEMCP_HTTP_TOKEN` | | Bearer token HTTP clients must send (required for `--http`, at least 32 characters) |
| `--log-level` | | `logLevel` | `debug`, `info` (default), `warn` or `error` (stderr); anything else is an error |
| `--allow-private-site` | | `allowPrivateSite` | For a local test Moodle only: the site's own addresses (as its name resolves, or its IP literal) may be private; every other address must still be public. Plain `http://` only for an `http://` site and only to its own non-public addresses |
| `--config` | | | Config file path; an error if the named file does not exist |

`moodlemcp help` (or `--help`) prints the commands, flags, environment
variables and the config file path.

**The data folder.** With `--data-dir`, `moodle_download` saves course
files into its `downloads` folder
([Download course files](#download-course-files)). Without it,
`moodle_download` saves only into a folder you approve in your client. It
works over stdio only: HTTP mode never offers it, and `--allow-write`
neither needs nor turns it on.

**`--tools` and `--deny-tools` pick tools, not data.** A denied tool is
not offered, but the Moodle data it reads may still be reached through
another tool: `moodle_call_readonly` runs any allowlisted read function,
and `moodle_search` reads course contents and forums. To keep the data
out, deny those too (`--deny-tools discovery` takes the generic call
away), or limit the courses with `--courses`. One exception follows the
tool: `moodle_search` reads inside files (`includeFiles`) only when
`moodle_read_file` is offered; otherwise it says so in a note.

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

Codex, GitHub Copilot CLI and Gemini CLI can install moodlemcp as a plugin
instead, which fetches the binary itself
([docs/plugin.md](docs/plugin.md#other-agents)). Otherwise each client
adds moodlemcp with its own command. For a second account or another
Moodle next to the first, see
[Several logins](docs/login.md#several-logins-other-sites-and-other-accounts). Replace the address and
`/path/to/moodlemcp` (on Windows the `.exe` path) with yours:

```sh
# Codex
codex mcp add moodle --env MOODLE_URL=https://moodle.example.org -- /path/to/moodlemcp
# Gemini CLI
gemini mcp add -s user -e MOODLE_URL=https://moodle.example.org moodle /path/to/moodlemcp
# GitHub Copilot CLI
copilot mcp add moodle --env MOODLE_URL=https://moodle.example.org -- /path/to/moodlemcp
# OpenCode
opencode mcp add moodle --global --env MOODLE_URL=https://moodle.example.org -- /path/to/moodlemcp
# Claude Code without the plugin
claude mcp add moodle --scope user --env MOODLE_URL=https://moodle.example.org -- /path/to/moodlemcp
# VS Code (Copilot Chat); Cursor takes the same with cursor --add-mcp
code --add-mcp '{"name":"moodle","command":"/path/to/moodlemcp","env":{"MOODLE_URL":"https://moodle.example.org"}}'
```

`MOODLE_URL` names the site; after a sign-in moodlemcp keeps it, so it
may be left out from then on. Then ask "log me in to
Moodle" ([docs/login.md](docs/login.md#from-the-chat-moodle_login)), or
sign in once in a terminal with `moodlemcp login --browser`. A token from
`MOODLE_TOKEN_FILE` or `MOODLE_TOKEN` in `env` works too; keep
`MOODLE_URL` next to it, since such a token does not say its site.

### Claude Desktop

In `claude_desktop_config.json` (Settings, Developer, Edit Config):

```json
{
  "mcpServers": {
    "moodle": {
      "command": "/path/to/moodlemcp",
      "env": {
        "MOODLE_URL": "https://moodle.example.org"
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

The server stays on this computer:

- An address other computers can reach (such as `0.0.0.0:8765`) needs
  `--allow-remote`, and then it warns.
- It answers only requests whose `Host` header names the bind address,
  `localhost`, `127.0.0.1` or `::1` (against DNS rebinding; a wildcard
  bind has no such list). Behind a reverse proxy with its own name, add
  that name with `--allowed-host`.
- It refuses credentials in the URL and cross-site browser requests, and
  it is stateless.

Anyone who reaches the port and has the bearer token can use your Moodle.

## What it can do

The full reference, with every argument and answer field, is
[docs/tools.md](docs/tools.md). [docs/use-cases.md](docs/use-cases.md)
maps typical student, tutor and teacher questions to the tools.

**Start here.** These answer a common question in one call, with two to
five batched Moodle requests:

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with your role, due and open counts, grade, the next deadlines |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state, overdue work, quizzes open now, the maximum points |
| `moodle_grade_summary` | My points per course so far against the maximum, course total and rank |
| `moodle_admission_progress` | How many points I still need for the exam admission, under the rule you state (never an invented one) |
| `moodle_whats_new` | What changed since yesterday (or any time): files, settings, my new grades, new forum discussions |

**Picking courses.** By default these tools use this semester's courses,
worked out from the course dates. You can also give `term` (`past`,
`future`, `all`), `termFrom`/`termTo`, a `semester` as people write it
(`WiSe 2026/27`, `WS26`, `SoSe 2026`, `Fall 2026`), or a `teacher` name.
Tools that take a `courseId` also take `course`, the course's short name.
How semesters are matched and how time zones affect them:
[docs/tools.md](docs/tools.md#picking-courses).

**Teacher and tutor tools** (group `teach`). They only work where Moodle
gives your account the grading capability, and they show other people by
name only, live, never stored:

| Tool | Answers |
| --- | --- |
| `moodle_grading_queue` | Ungraded submissions across my courses, most urgent first |
| `moodle_assignment_submissions` | Who has (not) submitted sheet 5, drafts, extensions, needs grading; per group |

**Detail tools** (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_my_courses` | Your courses of the term with your role, progress and dates |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions, and which section is this week's |
| `moodle_assignments` | Assignments with your submission and grading status |
| `moodle_calendar_events` | Course, group and activity events around today |
| `moodle_forum_discussions` | Forums of a course, or the discussions of one forum with their unread posts; `forum: "announcements"` reads the announcements |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles only |
| `moodle_quizzes` | Quizzes with your best grade |
| `moodle_choices` | Choices and group choices (tutorial groups): options, taken and free places, your answer, whether they are open |
| `moodle_entries` | Read a glossary or a wiki, whole or by words |
| `moodle_quiz_review` | A finished quiz attempt, question by question: your answer, right or wrong, marks and feedback, as far as the quiz shows them |
| `moodle_course_resources` | Pages, files, links and folders as activities |
| `moodle_my_groups` | Your groups per course of the term |
| `moodle_recordings` | BigBlueButton recordings |
| `moodle_notifications` | Your own Moodle notifications (the bell); reading marks nothing read |

**Course files and search** (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_read_file` | One course file as text: PDF, Word, slides with speaker notes, spreadsheets, OpenDocument, HTML, code, LaTeX, notebooks, archives and more. Large files come as an outline first, then in parts; chosen PDF pages (diagrams, scans) can come as a small PDF to look at. See [docs/reading-files.md](docs/reading-files.md) |
| `moodle_search` | Words in your courses: descriptions, text blocks, sections, activities, pages, forum discussions and file names; with `includeFiles` also inside files. Case, accents and written-out umlauts do not matter |

**Sign-in** (stdio only): `moodle_login` opens Moodle's sign-in page in the
browser and takes the token from the link Moodle hands back, as
`moodlemcp login --browser` does; it never asks for a password, token or
link in the chat. It stays offered after a sign-in to renew an expired
token, also when Tools limits the list (only naming it in Denied tools
hides it). See
[docs/login.md](docs/login.md#from-the-chat-moodle_login).

**Discovery** (group `discovery`): `moodle_list_functions` shows the site,
your account, the setup and the Moodle functions you can use (every
function the token may call with `detail: "full"` or a `filter`).
`moodle_describe_function` explains one, and `moodle_call_readonly` runs
any allowlisted read-only function.

**Write tools** (only with writes allowed): `moodle_mark_activity_done`,
`moodle_choose` (an option or a tutorial group),
`moodle_save_submission` (online text), `moodle_save_submission_files`
(files from your data folder), `moodle_submit_assignment` and
`moodle_forum_post` (never in the announcements forum). Each shows a
preview and waits for your confirmation.

Every tool answers concisely unless you ask for `detail: "full"`. Times
are in your Moodle time zone, each with its offset. An answer that could
not read everything lists what is missing in `errors` instead of looking
empty. Your role per course (`student`, `tutor`, `teacher` or `unknown`)
comes from your own course profile. Details:
[docs/tools.md](docs/tools.md#fields-in-every-answer).

`moodlemcp tools` lists the tools with their groups. Removed tools and
their replacements: [docs/tools.md](docs/tools.md#removed-tools).

### Download course files

Over stdio the server offers `moodle_download` (group `local`). It writes
to your disk, never to Moodle, and is separate from `--allow-write`. It
saves into the data folder (`--data-dir`) without asking, or into a folder
you approve once in your client.

Files land as `downloads/<course>/<NN section>/<activity>/<file>`. You
pick them by course, semester, subject, kind (`sheet`, `solution`,
`script`, `slides`, `other`), section, `due: "week"` or `since`. A
manifest records what was saved, so only changed files are fetched again,
and a file you edited is never overwritten: the new version is saved next
to it. Beside each PDF, pptx and docx it writes the text as `<file>.md`
(`Blatt03.pdf.md`) with a `<!-- page N -->` marker per page; `markdown:
false` (`--no-markdown`) turns that off. The same works from the command
line:

```sh
moodlemcp download --to ~/Uni --semester "WiSe 2026/27" --kinds sheet,solution --dry-run
```

Limits, safe file names and every option:
[docs/tools.md](docs/tools.md#download-course-files).

### Course graph

With a data folder the server also offers four tools of group `graph`
(over stdio only). They keep a course knowledge graph in one SQLite file,
`graph/moodle.db` in the data folder: courses, sections, files, headings,
deadlines, exam-rule sentences and topics. Topics match across courses and
in German and English.

| Tool | What it does |
| --- | --- |
| `moodle_graph_sync` | Reads courses into the graph, only when asked |
| `moodle_graph_query` | Topics of a course, material on a topic, overlap between courses, exam practice, full-text search |
| `moodle_graph_write` | The agent's own topics, links and aliases, in the file only |
| `moodle_graph_export` | An Obsidian vault, GraphML, Cytoscape.js JSON and Mermaid diagrams |

What Moodle drops is marked stale, never deleted, and export files you
changed are never overwritten. You can open the file with any SQLite
tool.

```sh
moodlemcp graph sync --data-dir ~/Uni --semester "WiSe 2026/27"
moodlemcp graph export --data-dir ~/Uni --format obsidian
```

Details: [docs/tools.md](docs/tools.md#course-graph).

## Prompts

Prompts are study workflows you pick in your client (in Claude Code from
the `/` menu). They cost nothing in the tool list and only read Moodle
(the pattern prompts also write the local course graph). Each
tells the assistant which tools to call, how much to read, and to label
every statement as "from the course material" (with its source), "from
your notes" or "my inference". They never invent dates, rooms, points or
rules.

| Prompt | Arguments | What it does |
| --- | --- | --- |
| `exam_rules` | `course`* | Finds the exam rules of a course (form, date, aids, admission, bonus, registration, retake) in its material, announcements and calendar, each with its source |
| `exam_prep` | `course`* | Rules, topics ranked by the course's own signals, open gaps and a plan until the exam date |
| `lecture_prep` | `course`*, `lecture` | Prepares the next (or a named) lecture from its slides and script: topics, terms, prerequisites, questions |
| `lecture_review` | `course`*, `lecture`, `notes` | Reviews the latest (or a named) lecture against its material and your notes: summary, gaps, self-test questions |
| `exercise_help` | `course`*, `sheet`*, `exercise`*, `mode` (`hints`, the default, or `full`) | Helps with one exercise the way the course solves such problems (method and notation from its script, slides, tutorials and solutions); looks for the course's rules on collaboration and AI use |
| `exercise_solve` | `course`*, `sheet`*, `exercise`, `format` (`none`, `latex`, `typst`), `lang`, `solutionStyle` (`worked`, `compact`) | Solves one exercise or the whole sheet completely, in the course's method, with sources and checked results; in the chat (the default) or as a document compiled on your machine, Typst by default and LaTeX on request |
| `exercise_create` | `course`*, `topic`, `sections`, `kind` (`practice`, `exam`, `tutorial`), `count` (1 to 30), `difficulty`, `format`, `solutions` (`yes`, `no`, `separate`), `solutionStyle` | New exercises or a whole sheet in the course's style, for tutors and exam preparation; each task verified by an executed computation, test run or complete proof |
| `attempt_review` | `task`*, `attempt`*, `course`, `solution` | Compares your own attempt step by step with a worked solution (given, or made and verified first): where it agrees, where it first diverges and why, checkpoints, rubric points, one next step |
| `forum_digest` | `course`*, `forum` (a name, an id or `announcements`), `since` (`YYYY-MM-DD`) | Sums up a course's forums since a date (default the last 7 days): announcements, changed dates and rules, questions answered by staff (tutors and teachers, from the course's participant roles), open questions |
| `week_plan` | `semester` | Plans the coming week across your courses: lectures and events, deadlines with their status, new material linked to the deadline it feeds and placed by when it is used (not by when it was uploaded), suggested work blocks |
| `exercise_patterns` | `course`*, `term` (`current`, `all` or a semester) | Groups the course's exercise tasks by method across sheets and semesters: a method card per task type (when it appears, steps, traps, a worked example from the lecture), a practice plan (drill or understanding), the types recorded in the course graph; teaches open graded sheets, never solves them |
| `exam_patterns` | `course`*, `examDate` (`YYYY-MM-DD`) | Weights the task types by old exams, exam rules and exam-prep quizzes, compares them with the sheets, names the gaps, and builds a mock exam with time and points and a study plan up to the exam |

\* required.

`exercise_solve` and `exercise_create` can write a Typst or LaTeX
document from a template the server serves as an MCP resource
(`moodlemcp://templates/…`). The document is compiled on your machine,
never in the server. Typst is the default because it cannot read files
outside its folder; a LaTeX document is checked before every compile.
Executed checks run only code the assistant wrote itself, never code from
Moodle.

How the prompts work, the templates, and the LaTeX checks in detail:
[docs/prompts.md](docs/prompts.md). Each prompt and the worked solutions:
[docs/use-cases.md](docs/use-cases.md#prompts).

## Security model

The full version, with every limit:
[docs/security-model.md](docs/security-model.md).

- **The token is full Moodle access.** moodlemcp never logs or prints it,
  removes it from every answer, and refuses it in the config file. The
  keyring gets it on stdin, never as an argument.
- **Read-only by default.** The write tools exist only when you allow
  writes. The read path refuses every write function, so a read tool
  cannot write even by mistake.
- **Every write asks for confirmation.** The first call returns a preview
  and sends nothing. A confirmation is valid once, for 10 minutes, and
  only for the same arguments and preview.
- **Write results show Moodle's answer.** A write that Moodle accepted
  with warnings, or whose answer never came back, says so.
- **Allowlists.** The generic call runs only allowlisted read functions,
  only for your own user id, and strips e-mail address fields and other
  people's user ids. Each tool may call only the Moodle functions it
  declares.
- **Course files come only from the course.** A file must belong to the
  course you name. Files are read in memory with size limits. A few
  extracted texts stay in memory for ten minutes, for the same user and
  file version only, and are gone when the server stops
  ([Reading course files](docs/reading-files.md#the-text-cache)).
- **Tool filters pick tools, not data.** Use `--courses` to limit the data
  ([Configuration](#configuration)).
- **Network.** Only public addresses over HTTPS by default, no redirects,
  no proxy, and limits on size and time (SSRF protection). HTTP mode
  needs a bearer token and binds to loopback unless `--allow-remote` is
  given.
- **No answer is stored unless you choose a folder.** Every answer is read
  live. Only `moodle_download` and the graph tools write, and only into
  the data folder or a folder you approved.
- **People's e-mail addresses stay out.** Address fields are removed;
  in text only the addresses of the course's participants are, so example
  addresses of an exercise stay. File contents are never changed
  ([security model](docs/security-model.md#e-mail-addresses)).
- **Meeting passcodes stay out.** Answers remove passcodes from meeting
  links and text unless you ask for them (`includePasscode`, see
  [tools.md](docs/tools.md#meeting-passcodes)).
- **Teacher tools never widen access.** They rely on Moodle's own
  capability checks and show names only, no ids or e-mail addresses.

What the assistant receives reaches your AI provider and your client's
chat history; see [Responsible use](docs/responsible-use.md). To report a
security problem, see [SECURITY.md](SECURITY.md).

## Troubleshooting

moodlemcp and its launcher write their messages to stderr. In Claude Code,
`/mcp` shows whether `plugin:moodlemcp:moodle` runs; start
`claude --debug` to see the server's stderr. Standalone, run
`moodlemcp check` with the same settings: it shows the same startup errors
and tests the site and the token.

The most common messages:

| Message | Fix |
| --- | --- |
| `no Moodle site: …` | Set the site URL (`--site`, `MOODLE_URL` or the plugin setting) |
| `no Moodle token: …` | Store a token ([Get a Moodle token](#get-a-moodle-token)). When the keyring failed or the default token file was skipped, the reason follows in parentheses |
| `the token file … is readable by other users (mode …); run: chmod 600 …` | Run the `chmod` it names |
| `the Moodle address must use https:// …` | Use `https://` |
| `the Moodle site refused the token: it is wrong, was reset or has expired; …` | Copy the key again under Preferences, Security keys |
| `the Moodle site refused the token: the site has the mobile app service off …` | Use the key of the **Moodle mobile web service**, or ask the site's administrators |
| `this does not look like the Moodle base address …` | Use the address of the Moodle home page |
| `the address redirects; …` | moodlemcp follows no redirect. Use the address the browser shows after loading the site |
| `the Moodle site could not be found: …` | Check the spelling of the address and your network |
| `Moodle refused the user name or password. …` | Check both; with single sign-on, run `moodlemcp login --browser` |
| `the keyring could not be read: …` | Unlock the keyring (log in to the desktop session) and try again, or use `--store file` |
| `could not download … from GitHub; building from source instead …` | Only a note from the plugin launcher: no network, or the version is not released yet |
| `no prebuilt binary for … and no Go toolchain to build one: …` | Install Go 1.27.4 or later, set `MOODLEMCP_VERSION` to a released version, or set `MOODLEMCP_BIN` |

Every other message, grouped by startup, reaching Moodle, tool arguments,
files, prompts, login, HTTP mode and the plugin launcher:
[docs/troubleshooting.md](docs/troubleshooting.md).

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

moodlemcp does not use MCP sampling
([docs/prompts.md](docs/prompts.md#how-the-prompts-work)).

## Development

```sh
scripts/check.sh          # all checks: fmt, lint, tests, script linters, vulnerabilities, secrets, licenses, release age
scripts/check.sh doctor   # which programs the steps need, and which are missing
scripts/release.sh v1.1.0 # all release binaries into dist/
```

`scripts/check.sh` formats (shell syntax too), lints, runs the tests with
the race detector and the coverage floor, and runs the script linters and
the vulnerability, secret, license and release-age checks. Steps can run
alone: `scripts/check.sh fmt lint test`. CI runs the same script. The
coverage floor is in `scripts/go-coverage-min`; it is raised when coverage
rises and never lowered. Building needs Go 1.27.4 or later.

Bugs and ideas: [GitHub issues](https://github.com/isg0/moodlemcp/issues).
Contributions: [CONTRIBUTING.md](CONTRIBUTING.md). Security problems:
report them privately, see [SECURITY.md](SECURITY.md). Changes:
[CHANGELOG.md](CHANGELOG.md).

Tests never contact a real Moodle: `internal/testmoodle` is a fake Moodle
with synthetic data. Design notes are in
[docs/adr/0001-moodlemcp.md](docs/adr/0001-moodlemcp.md).

## Using moodlemcp with other servers and apps

moodlemcp is one MCP server among others, and its Go packages are a
library as well as a server.

- **In another Go app.** The packages `moodle` (the web service client),
  `tools` (the tool registry), `mcpserver` (MCP over stdio or Streamable
  HTTP), `netguard` (the SSRF-safe HTTP client), `admission` (exam
  admission rules) and `doctext` (text from PDF, Office and other
  documents) can be imported from the module
  `github.com/isg0/moodlemcp`. An app with its own UI can build a
  `tools.Registry`, call the tools itself or serve them with
  `mcpserver.HTTPHandler`, and decide per user which tools are offered
  through its own `tools.Policy`.
- **Host settings.** A host can name the user's time zone
  (`tools.ZoneSession`), set the file read budget
  (`tools.Options.FileReadBytes`, 64 MB by default), filter tools
  (`ToolFilterPolicy`), opt in to reads across every course
  (`UnscopedPolicy`), and share confirmations between replicas (one
  `tools.ConfirmStore` and one `ConfirmKey`). Pictures are scaled down
  only up to `doctext.MaxDecodedBytes` (200 MB decoded). See
  [docs/security-model.md](docs/security-model.md).
- **Next to other MCP servers.** A client can run moodlemcp together with
  other servers in the same session, so the assistant can combine them:
  for example, take the deadlines from `moodle_due` into a calendar
  server, or put a summary of a lecture script into a notes server.
- **Sharing the token.** A second Moodle-aware server or script on the
  same computer can read the same token: the token file (`chmod 600`; the
  token on the first line, the site on the second) or the keyring entry
  (service `moodlemcp`, the site's base address as `site` on Linux and the
  BSDs, as the account on macOS). It should keep its own allowlist of
  Moodle functions instead of relying on moodlemcp's, since the token
  grants everything the account may do.
- **Sharing the data folder.** With `--data-dir`, course files land in
  plain folders (`downloads/<course>/<section>/...`) next to a manifest
  (`.moodlemcp-download.json`). A notes, search or calendar server that
  reads the same folder can work on the files without asking Moodle
  again.

## License

Copyright 2026 Alexander Butenschön. Licensed under the Apache License
2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
