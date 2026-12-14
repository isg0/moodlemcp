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
| Tools | Offer only these tools: tool names or the groups `read`, `discovery`, `teach`, `write`, comma-separated. Empty: every tool |
| Denied tools | Never offer these tools or groups. Wins over Tools. Empty: none |

Leave both token settings empty to use the token that `moodlemcp login` or
`moodlemcp token set` stored ([Get a Moodle token](#get-a-moodle-token)).

The server shows up in `/mcp` as `plugin:moodlemcp:moodle`.

**Where the binary comes from.** The plugin's command is
`scripts/launch.sh`, which writes nothing to stdout (the MCP channel) and
never sees your Moodle token as an argument. It uses the first of:

1. `MOODLEMCP_BIN`, a binary you name yourself;
2. a prebuilt binary for your OS and CPU in the plugin's `dist/`, checked
   against `dist/SHA256SUMS` (it refuses one that does not match), and only
   when its `version` is the wanted one (the version of step 3, also in the
   `vX.Y.Z` form of a tag build). A leftover build of another version is
   passed over with a note on stderr, and so is every `dist/` binary when
   `MOODLEMCP_VERSION=source` or no version is named;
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
| `MOODLEMCP_GITLAB_URL`, `MOODLEMCP_GITLAB_PROJECT` | Another GitLab and project, for a private fork (default `https://gitlab.com`, `isg0%2Fmoodlemcp`). The URL must start with `https://` |
| `MOODLEMCP_GITLAB_TOKEN` | Sent only to the GitLab in `MOODLEMCP_GITLAB_URL`, never to the default one and never across a redirect. A generic `GITLAB_TOKEN` is not used |

**Signed releases (optional).** When the plugin holds a public key in
`scripts/minisign.pub`, the launcher also downloads `SHA256SUMS.minisig`
and refuses a release whose `SHA256SUMS` has no valid signature from that
key (it needs the `minisign` tool then; without it, it builds from source).
The signature's trusted comment must name the release it downloads
(`moodlemcp 1.2.3 SHA256SUMS`), so an older signed `SHA256SUMS` cannot
stand in for a newer release. Without a key it checks the digests only
and says so on stderr. The project does not ship a key yet. CI signs every
tagged release with `scripts/sign.sh` and fails the release without the
key (see [CONTRIBUTING.md](CONTRIBUTING.md#releases)).

On Windows the plugin needs `sh`, which Git for Windows provides. Clients
that start PowerShell instead can use `scripts/launch.ps1`, which follows
the same order. The tests run `launch.ps1` under PowerShell 7 on Linux
with the cases of `launch.sh`, a stdio round trip included; it is not
tested on Windows itself yet (Windows paths, the execution policy,
Windows PowerShell 5.1).

## Get a Moodle token

moodlemcp uses the token of the Moodle mobile web service, the one the
Moodle app uses. The token is **full access to your Moodle account** for as
long as it is valid. Treat it like your password. You can reset it on the
Security keys page in Moodle.

**With your password** (sites where you log in on Moodle's own login
page):

```sh
moodlemcp login --site https://moodle.example.org
```

It asks for your user name and password (the password is not shown as you
type and never stored), asks Moodle's `login/token.php` for a token of the
`moodle_mobile_app` service, the way the Moodle app does, and stores the
token. It prints where the token went, never the token. If your Moodle
signs you in through another page (single sign-on: Shibboleth, SAML,
Microsoft), a password login cannot work; take the token from Moodle
instead.

**From Moodle's Security keys page** (every site):

1. In Moodle, open your profile menu, **Preferences**, **Security keys**
   (on some sites: **Manage security keys**).
2. Copy the key of the **Moodle mobile web service**. If there is none,
   open the Moodle app (or the site's mobile login page) once, then look
   again; some sites only allow the mobile service and no other.
3. Store it; `token set` reads it from stdin without showing it, so it
   never lands in your shell history or the process list:

   ```sh
   moodlemcp token set --site https://moodle.example.org
   ```

**Where the token is stored.** `login` and `token set` take `--store`:

| `--store` | Where |
| --- | --- |
| `keyring` (the default where there is one) | The system keyring through its own tool: on Linux and the BSDs the Secret Service (GNOME Keyring, KWallet) with `secret-tool` (Debian, Ubuntu: package `libsecret-tools`), on macOS the login Keychain with `security`. One entry per site. The token goes to the tool on stdin, never as an argument. Not on Windows: `cmdkey` can store a credential but not read it back |
| `file` (the default without a keyring) | A token file only you can read (written with mode 600): the configured token file, else the default one, `token` in the `moodlemcp` folder of your user config directory (`~/.config/moodlemcp/token` on Linux) |

**Which token is used.** The first of these that holds one:

1. `--token-file`
2. `MOODLE_TOKEN`
3. `MOODLE_TOKEN_FILE`
4. the config file's `tokenFile`
5. the keyring entry for the site
6. the default token file

`moodlemcp token status` lists each of them and the one in use, and
`moodlemcp check` prints it as `Token:`; neither ever shows the token.
`moodlemcp token delete` removes the stored token (`--store keyring`,
`file` or `all`, the default); a token in `MOODLE_TOKEN` you unset
yourself. With the plugin, leave its two token settings empty to use the
stored token.

A token file you write yourself works as before (the parentheses keep the
`umask` out of your shell):

```sh
(
  umask 077
  mkdir -p ~/.config/moodlemcp
  printf '%s\n' 'paste-the-token-here' > ~/.config/moodlemcp/token
  chmod 600 ~/.config/moodlemcp/token
)
```

On Unix moodlemcp refuses a token file that group or others can read or
that belongs to another user. On Windows it does not check this and warns;
keep the file in your own profile folder. On Windows the password and the
token you type show on the screen: moodlemcp cannot hide them without code
beyond the standard library.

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
Site:      Example University (moodle.example.org), Moodle 4.5.17 (Build: 20261207)
Support:   Moodle 4.5.17: supported (LTS 4.5)
User:      Alex Example (alex, id 1234)
Functions: 412 available: 160 readable by the generic call, 5 writable by the write tools, 247 denied
Batching:  on
Writes:    off (turn on with --allow-write, MOODLEMCP_ALLOW_WRITE=true or the plugin's Allow writes setting)
Token:     the keyring
```

`Batching: off (slower)` means the site lacks
`tool_mobile_call_external_functions`, so each tool sends single requests.
A `Missing:` line names a Moodle function the token cannot call and the
tools that then answer with less or not at all, for example:

```text
Missing:   core_user_get_course_user_profiles (the token cannot call it; moodle_overview, moodle_my_courses, moodle_grading_queue, moodle_assignment_submissions answer with less or not at all)
Missing:   core_user_get_users_by_field (the token cannot call it; times are in the site's time zone or UTC, not the user's own)
```

The `Support:` line says whether moodlemcp supports the site's Moodle
release ([Supported Moodle versions](#supported-moodle-versions)).

With the plugin, run the same check through its launcher, which finds or
builds the binary as for the server (the plugin root is the folder Claude
Code installed the plugin into, under `~/.claude/plugins/`):

```sh
MOODLE_URL=https://moodle.example.org MOODLE_TOKEN_FILE=~/.config/moodlemcp/token \
  sh <plugin root>/scripts/launch.sh check
```

### Configuration

Settings are read from flags, then the environment, then the config file;
the first one that sets a value wins.

| Flag | Environment | Config file key | Meaning |
| --- | --- | --- | --- |
| `--site` | `MOODLE_URL` | `site` | Moodle base URL (required). `https://` only; a bare host gets it. The address of a Moodle page (`/my`, `/login/index.php`, `/course/view.php?id=5`, `/index.php`) is cut back to the base address |
| `--token-file` | `MOODLE_TOKEN_FILE` | `tokenFile` | File with the token; refused if group or others can read it or another user owns it (Unix) |
| | `MOODLE_TOKEN` | | The token itself (wins over a token file from the environment or config file; `--token-file` wins over it) |
| `--allow-write` | `MOODLEMCP_ALLOW_WRITE` | `allowWrite` | Offer the write tools (default off). The variable takes `true`, `false`, `1` or `0`; anything else is an error |
| `--tools moodle_due,discovery` | `MOODLEMCP_TOOLS` | `tools` | Offer only these tools: tool names or the groups `read`, `discovery`, `teach`, `write` (comma-separated or repeated; `moodlemcp tools` lists them). A name that is no tool or group is an error. It never turns writes on |
| `--deny-tools teach` | `MOODLEMCP_DENY_TOOLS` | `denyTools` | Never offer these tools or groups; wins over `--tools` |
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
requests, and is stateless. Behind a reverse proxy with its own name,
add that name with `--allowed-host`. Anyone who reaches the port and has the bearer
token can use your Moodle.

## Troubleshooting

**Where the messages are.** moodlemcp and its launcher write their
messages to stderr (stdout is the MCP channel). In Claude Code, `/mcp`
shows whether `plugin:moodlemcp:moodle` runs and its details; start
`claude --debug` to see the server's stderr. Standalone, run
`moodlemcp check` with the same settings (with the plugin:
`sh <plugin root>/scripts/launch.sh check`, see
[Run the binary yourself](#run-the-binary-yourself)): it shows the same
startup errors and tests the site and the token. When moodlemcp runs from
the plugin and the value came from a plugin setting, startup errors name
that setting in parentheses, such as "(plugin: the Moodle site URL
setting)".

Starting up:

| Message | Fix |
| --- | --- |
| `no Moodle site: pass --site, set MOODLE_URL or put "site" in the config file` | Set the site URL |
| `no Moodle token: set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / "tokenFile" to a file that holds it` | Enter the token or a token file ([Get a Moodle token](#get-a-moodle-token)) |
| `the Moodle token looks wrong (empty, too short, too long or with spaces)` | Copy the key again, without spaces or line breaks inside |
| `the token file … is readable by other users (mode …); run: chmod 600 …` | Run the `chmod` it names |
| `the token file … belongs to another user; keep the token in a file of your own` | Create the file as yourself |
| `the token file … does not exist` | Check the path, or create the file ([Get a Moodle token](#get-a-moodle-token)) |
| `cannot read the token file …` / `the token file … is not a regular file` | Check the permissions and the path; it must be a plain file (a pipe or device is refused without being opened) |
| `the Moodle address must be the site's base URL, such as https://moodle.example.org` | Use the address of the Moodle home page, without a query |
| `the Moodle address must use https:// (use --allow-private-site only for a local test site)` | Use `https://` |
| `MOODLEMCP_ALLOW_WRITE must be true or false (or 1 or 0)` | Fix the value (the plugin sets it from Allow writes) |
| `course ids are positive whole numbers, such as --courses 12,345` / `the course list is empty: …` | Name course ids, or leave the course setting out for every course |
| `--rate must be at least 1 (tool calls per minute)` | Use 1 or more |
| `the log level must be debug, info, warn or error (--log-level, config logLevel)` | Use one of these |
| `the config file … does not exist (--config)` | Fix the `--config` path |
| `config file … must not hold a token (…)` | Move the token into a token file and name it in `"tokenFile"` |
| `config file … is not valid JSON` / `… is not a JSON object` / `… has an unknown key; the keys are …` | Fix the file; only the keys listed are allowed |
| `--max-output must be at least 10000 (bytes)` | Use 10000 or more, or leave it out |
| `--allowed-host takes a host name or IP address without scheme or port, such as mcp.example.org` | Give the bare name, such as `mcp.example.org` |
| `--http must be host:port, such as 127.0.0.1:8765` / `cannot listen on …` | Fix the address, or pick a port nothing else uses |
| `unknown command "…"` / `unexpected argument "…"` | Run `moodlemcp help` for the commands and flags |
| `HTTP mode needs MOODLEMCP_HTTP_TOKEN, a bearer token of at least 32 characters (for example: openssl rand -hex 32)` | Set a long bearer token |
| `--http on an address other computers can reach needs --allow-remote; use 127.0.0.1:port to stay on this computer` | Bind `127.0.0.1`, or add `--allow-remote` if you mean it |

Reaching Moodle (`check` and every tool):

| Message | Fix |
| --- | --- |
| `the Moodle site refused the token: it is wrong, was reset or has expired; copy the key again under Preferences, Security keys` | Copy the key again |
| `the Moodle site refused the token: the site has the mobile app service off or the token is not one for it; …` | Use the key of the **Moodle mobile web service**, or ask the site's administrators |
| `the Moodle site refused the token: your Moodle profile is not complete; sign in to Moodle in a browser and complete it` | Complete your profile in Moodle |
| `the Moodle site refused the token: it may be wrong, reset or expired, or the site has the mobile app service off; …` | Moodle gave no reason: copy the key again; if that does not help, ask the site's administrators about the mobile service |
| `this does not look like the Moodle base address (use the address of the Moodle home page)` | The address is not Moodle's base address, or a web page (HTML) answered instead of the web service, such as a login, portal or proxy page in front of the site; use the home page address |
| `the address redirects; open the site in a browser and use the address it ends on` | The site moved or sends you elsewhere (another host, `www.`, a path); moodlemcp follows no redirect. Use the address the browser shows after loading the site |
| `the Moodle site is unavailable right now (maintenance mode); try again later` | The site's administrators turned on maintenance mode; try again later |
| `the Moodle site is unavailable right now (HTTP 503: maintenance, overload or a failing proxy); try again later` | The site answered with a server error (5xx, the number in parentheses), for example during maintenance; try again later |
| `the site refused the request (HTTP …); a firewall or login page may be in front of Moodle` | A web page answered with an error status (such as 403). Use the address of the Moodle home page; from outside the campus network you may need its VPN |
| `Moodle answered …` | Another HTTP status (the number); try again later, and report it if it stays |
| `the Moodle site could not be found: check the address and your connection` | Check the spelling of the address and your network |
| `the Moodle address points to a private or reserved network address, which is not allowed (…)` / `the Moodle address is not allowed` | moodlemcp only talks to public addresses; `--allow-private-site` is for a local test site |
| `Moodle sent too much data` / `the answer is too large; narrow the request (one course, a smaller page)` | Ask for less: one course, a shorter window, `detail: "concise"` |
| `Moodle sent an unreadable answer to …` / `Moodle's answer to … was about another item than the one asked for; it was left out` | Moodle's answer did not fit its declared shape or the request; try again, and report it with your Moodle release if it stays |
| `Moodle did not answer in time` / `Moodle could not be reached; try again later` | The site is slow or down; try again later. The task tools keep what they read before the time ran out (see `errors` below) |
| `argument … (in name order) has an invalid name: use letters, digits and underscores, up to 60` / `an argument name inside argument … (in name order) is invalid: …` | An argument name of `moodle_call_readonly`; arguments are counted in name order, and the name itself is never repeated |
| `this Moodle site does not offer … to this token` / `Moodle refused … (code)` | The site or your role does not allow that function; `check` lists what is missing |
| `this Moodle function is not on the read-only allowlist` / `this Moodle function changes data; only a confirmed write tool may call it` | `moodle_call_readonly` runs only allowlisted read functions; `moodle_describe_function` gives the reason |
| `arguments may name only your own user id (see moodle_list_functions); use the teach tools for other people` | `moodle_call_readonly` got another user's id, or 0, an empty or a null user id (Moodle reads those as every user); leave the user id out or give your own |
| `the tool access check failed; try again later` | The host app (not the standalone binary) could not decide whether you may use the tool; try again |
| `this tool may not call this Moodle function` | A tool asked for a function it does not declare: a bug in moodlemcp; please report it |
| `too many Moodle calls; try again in … seconds` | The `--rate` limit; wait, or raise it |
| `this Moodle course is not part of this connection's access` | The course is outside `--courses` |
| `Moodle refused: the token's user may not see other participants' submissions here (a teacher or tutor role in this course is needed)` | Teacher tools need a teacher or tutor role in that course |
| `the write may have been applied; check Moodle before trying again` | Look in Moodle before you repeat the write |
| `this confirmation is unknown, used or expired; …` / `the preview changed since the confirmation …` / `this confirmation belongs to another call: …` | Call the write tool again without `confirm` for a new preview, with exactly the same arguments when you confirm |
| `too many pending confirmations; try again later` / `confirmation storage is unavailable; try again` | Wait a little; unconfirmed previews expire after 10 minutes |
| `the call was canceled` | The client stopped the call; ask again |

Tool arguments (the assistant usually corrects these itself):

| Message | Fix |
| --- | --- |
| `give courseId or course (the course's short name)` / `give courseId or course (its short name), not both` | Name the course once, by id or by short name |
| `no course of the user has this short name; moodle_overview lists them` | Check the short name in `moodle_overview` |
| `several courses of the user have this short name: …; give courseId` | Use one of the course ids listed |
| `give groupId or group (its name), not both` / `groupId and group need courseId` | Name the group once, together with the course |
| `no group of this activity has this name; …` / `several groups of this activity match this name; …` | Give more of the group's name, or its id (`moodle_my_groups` lists a tutor's groups) |
| `give assignmentId or assignment (a part of its name)` / `give assignmentId or assignment, not both` | Name the assignment once |
| `since: YYYY-MM-DD or a date and time with a zone (2026-12-14T09:30+01:00)` | Use a date or a stamp as the answers show times |
| `… has the wrong form: use YYYY-MM-DD` / `… has the wrong form: use a date YYYY-MM-DD or a date-time such as …` | `termFrom` and `termTo` take a date, `since` a date or a date-time |
| `moodlemcp does not post to the announcements forum; post it in Moodle` | Announcements are for teachers in Moodle itself |

HTTP mode (the client sees the status and the text):

| Message | Fix |
| --- | --- |
| `missing or invalid bearer token` (401) | Send `Authorization: Bearer <MOODLEMCP_HTTP_TOKEN>` |
| `send credentials in the Authorization header, never in the URL` (401) | Take the token out of the URL |
| `this server does not answer to that host name; start moodlemcp with --allowed-host <name> …` (403) | Connect by the bind address or `localhost`, or add the proxy's name with `--allowed-host` |

The plugin launcher (its messages start with `moodlemcp launcher:`):

| Message | Fix |
| --- | --- |
| `could not download … from GitLab; building from source instead …` | No network, or the version is not released yet; it builds from source if Go is there |
| `no prebuilt binary for … and no Go toolchain to build one: …` | Install Go 1.27.4 or later, set `MOODLEMCP_VERSION` to a released version, or set `MOODLEMCP_BIN` |
| `MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or "source"` | Fix `MOODLEMCP_VERSION` |
| `the download of … does not match its SHA256SUMS; not using it` / `dist/… does not match dist/SHA256SUMS; refusing to run it` | A broken or changed download; try again, and report it if it stays |
| `the SHA256SUMS of release … has no valid signature from the plugin's key; refusing it` | The release is not signed by the plugin's key; do not use it, and report it |
| `the signed SHA256SUMS is not the one of release …; refusing it` | The signature belongs to another release (an old one replayed); do not use it, and report it |
| `the plugin has a signing key but minisign is missing, so release … cannot be checked; building from source instead` | Install `minisign` to use the release, or let it build |
| `curl is missing, so release … cannot be downloaded; building from source instead` | Install `curl`, or let it build |
| `MOODLEMCP_GITLAB_URL must start with https://` | Use an `https://` address |
| `dist/… is not version …; not using it` / `dist/…: no release version is named …; not using it` | Only a note: a leftover build in `dist/` is skipped. Remove it, or ignore the note |
| `the build failed (it needs Go 1.27.4 or later; …)` | Update Go, or set `MOODLEMCP_VERSION` to a released version or `MOODLEMCP_BIN` |
| `unsupported system …` / `unsupported CPU …` | No build for your platform; build it yourself and set `MOODLEMCP_BIN` |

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
give `term` (`past`, `future`, `all`) or `termFrom`/`termTo`. Every read
tool that takes a `courseId` also takes `course`, the course's short name
(`"ALGO"`, any case, one of your own courses), at one request more.
[docs/use-cases.md](docs/use-cases.md) maps typical student, tutor and
teacher questions to them.

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with your role, due and open counts, grade, the next deadlines |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state (not submitted, draft, submitted, graded), overdue work, quizzes open now, the maximum points (`maxPoints`) |
| `moodle_grade_summary` | My points per course so far against the maximum, course total and rank; with `detail: "full"` every grade item with range, letter, weight, average, rank, feedback and graded date |
| `moodle_admission_progress` | How many points I still need for the exam admission, under the rule you state (or the host app's saved rule; never an invented one) |
| `moodle_whats_new` | What changed since yesterday (or any time): files, settings, my new grades, new forum discussions |

Teacher and tutor tools (group `teach`; they only work where Moodle gives
your account the grading capability, and show other people by name only,
live, never stored):

| Tool | Answers |
| --- | --- |
| `moodle_grading_queue` | Ungraded submissions across my courses, most urgent first; a participation overview per assignment with `detail: "full"`. Moodle's own capability filter decides which assignments you may grade (also through a role above the course); a course where you are surely a student and Moodle lists nothing is counted in `skipped` (named with a note in `skippedCourses` with `detail: "full"`). With `group`, `truncated` says when a group's participant list reached Moodle's cap |
| `moodle_assignment_submissions` | Who has (not) submitted sheet 5, drafts, extensions, needs grading; per group (`groupId`, or `group`: the group's name, matched exactly, as a whole word, then as a part, and passed to Moodle as the group's id). In a course where every role of yours is student it answers with a `note` and lists nobody |

Detail tools (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_my_courses` | Your courses with your role, progress and dates |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions |
| `moodle_assignments` | Assignments with your submission and grading status (this semester's courses, or one course) |
| `moodle_calendar_events` | Course, group and activity events around today |
| `moodle_forum_discussions` | Forums of a course, or the discussions of one forum |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles only; `roles` picks roles. Concise lists everyone but the students and counts them in `studentCount`; `detail: "full"` lists all. Moodle answers at most 1000 members per read: with `roles` the tool reads further pages up to 5000 and filters them; without, a `note` says only the first 1000 (in Moodle's order) were read |
| `moodle_quizzes` | Quizzes with your best grade |
| `moodle_course_resources` | Pages, files, links and folders; a kind the site does not offer says so in `pageError`, `resourceError`, `urlError` or `folderError` |
| `moodle_my_groups` | Your groups per course |
| `moodle_recordings` | BigBlueButton recordings |

Every tool above answers concisely unless you ask for `detail: "full"`, and
declares an output schema (structured content, with the same JSON as text).
A few fields can appear in any answer:

| Field | Meaning |
| --- | --- |
| `timezone`, `timezoneNote` | Every answer with times names the zone they are in: your Moodle time zone (an IANA name such as `Europe/Berlin`). Each time is to the minute with its offset (`2026-12-15T00:00+01:00`; UTC ends in `Z`). `timezoneNote` says why it is not your own zone when that could not be read (hidden by the site, not a zone name, an old offset Moodle maps to no zone): then the site's zone, else UTC (also when the site keeps the server's own zone, which Moodle does not show). Old numeric profile offsets ("2", "-5.0") map to a zone as Moodle maps them |
| `errors`, `incomplete` | A part could not be read (Moodle refused it, a function the site lists failed, time ran out). The answer lists what is missing instead of looking empty. When the time runs out, `moodle_due`, `moodle_overview`, `moodle_grade_summary`, `moodle_admission_progress` and `moodle_whats_new` answer what they read so far, with "Moodle did not answer in time; the answer is incomplete" in `errors` (and each read it cut short, followed by "Moodle did not answer in time"); they fail only if nothing was read yet |
| `completeUntil` | `moodle_due` and `moodle_overview` read two timeline pages (100 events) in the batch they send anyway. When both are full, everything before this time is complete (events at exactly this time may be missing); a `note` says to ask with a shorter `days` window, or, when the time lies before now, with fewer `overdueDays` or a `courseId` |
| `course` | Calendar events, quizzes, assignments, groups and recordings name the course by its short name next to `courseId` (write previews name it in their summary) |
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
are whole days of that zone (where summer time starts at midnight, a
day starts at its first real instant). A host app that knows the zone can name it
instead (`tools.ZoneSession`); then nothing is read. The zone database is
built into the binary (Go's `time/tzdata`, about 420 KB), so zones resolve
on Windows and minimal systems too.

**Your role per course.** `moodle_overview` and `moodle_my_courses` show
`role` for each course: `student`, `tutor` (non-editing teacher), `teacher`
(editing teacher, manager or course creator) or `unknown` (no role, a role
the site made itself, or the role could not be read, as for a course hidden
from students). Several roles give the highest standard teaching role;
`student` only when every role in the course is student, so a student
assistant with a role of the site's own making reads `unknown`. Roles
given above the course (in a category or the whole site) are not seen. The role comes from your own
course profile (`core_user_get_course_user_profiles`, asked only for your
own user id), read in a batch the tool sends anyway. On a site without
that function, the overview shows `tutor` for a course where Moodle's
grading summary shows you grade, and `unknown` elsewhere. `moodle_my_courses`
reads the roles of at most 60 courses (the ones that started last); the
others show `unknown`. The teacher tools leave the decision to Moodle's
own capability checks; only `moodle_assignment_submissions` answers a
course where your role is surely `student` with a note instead of asking.

Discovery: `moodle_list_functions` starts with the site (name, address,
Moodle release and whether moodlemcp supports it, `support`), you (name and user id), how many functions the token may
call and whether batching is on, the setup (`setup`: your time zone,
whether writes are on, how many tools are offered and where the token came
from as `credentialSource`, never the token), then lists those functions, each marked
read, write or denied (`read (curated tools only)` when this connection has
the generic call off, as with `--courses`). `moodle_describe_function`
explains one function and `moodle_call_readonly` runs any allowlisted
read-only function. Its answer counts dropped credential fields in
`redactedKeys`; an answer above the output cap is cut, with the bytes left
out in `omittedBytes` and a `note`.

Write tools (only with writes allowed): `moodle_mark_activity_done`,
`moodle_save_submission` (online text), `moodle_submit_assignment`,
`moodle_forum_post` (reply or new discussion; never in the announcements
forum). The preview warns when you posted the same text in that place in
the last 24 hours (a send with an unknown outcome may have gone through),
and when saving a submission hands it in at once (an assignment without a
separate hand-in step). A sent write answers Moodle's ids and status only.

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
  needed. A confirmation is bound to your token too, so on a shared host
  one user can never confirm another's write. Write tools are marked
  `destructiveHint`, so clients ask before each call too.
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
  (`userid`, `userids[...]`, any case) other than your own, and 0, empty
  or null ones, which Moodle reads as every user; the grade report
  functions (`gradereport_user_get_grade_items`,
  `gradereport_user_get_grades_table`) get your own id when none is
  given. It strips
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
  `HTTPS_PROXY` and the like are ignored: moodlemcp needs a direct
  connection to the site, so on a network that only lets a proxy out it
  cannot reach Moodle (there is no proxy setting).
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
scripts/check.sh          # fmt (also shell syntax), lint, tests with the race detector and the coverage floor, vulnerabilities, secrets, licenses, release age
scripts/release.sh v0.1.0 # all release binaries into dist/
```

Steps can run alone: `scripts/check.sh fmt lint test`. CI runs the same
script. The coverage floor is in `scripts/go-coverage-min` (now 93.7%); it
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
