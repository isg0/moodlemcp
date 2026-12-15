# moodlemcp

moodlemcp is an [MCP](https://modelcontextprotocol.io) server that gives an
AI assistant live access to **your own Moodle** through the Moodle web
service: courses and their contents, assignments with your submission
status, grades, deadlines, forums, notifications, quizzes and the course
files as text, plus a search across your courses. It reads live, saves
files only into a folder you approve, and writes to Moodle only when you
turn writes on.

> **Work in progress.** Open source under the Apache License 2.0.
> Interfaces and tool names may still change before 1.0.

## Quick start

1. **Install the binary** (Go 1.27.4 or later):

   ```sh
   go install github.com/isg0/moodlemcp/cmd/moodlemcp@latest
   ```

   This puts `moodlemcp` into `$(go env GOPATH)/bin`; make sure that
   folder is on your `PATH`. Or build it from a clone:

   ```sh
   git clone https://github.com/isg0/moodlemcp.git
   cd moodlemcp
   go build -trimpath -o moodlemcp ./cmd/moodlemcp
   ```

   Then use `./moodlemcp` in place of `moodlemcp` below. Other ways:
   [Run the binary yourself](#run-the-binary-yourself).

2. **Sign in to Moodle** and store the token:

   ```sh
   moodlemcp login --browser --site https://moodle.example.org
   ```

   The token goes to the system keyring or a token file only you can
   read. Password login and the Security keys page:
   [Get a Moodle token](#get-a-moodle-token).

3. **Add it to your MCP client**, for example Claude Code:

   ```sh
   claude mcp add moodle --scope user \
     --env MOODLE_URL=https://moodle.example.org \
     -- "$(command -v moodlemcp)"
   ```

   From a clone, use `"$PWD/moodlemcp"` as the last argument.
   `moodlemcp check` (with `MOODLE_URL` set) tests the site and the
   token. Claude Desktop and other clients:
   [Other MCP clients](#other-mcp-clients). As a Claude Code plugin:
   [Install as a Claude Code plugin](#install-as-a-claude-code-plugin).

More: [configuration](#configuration), [tools](#tools),
[prompts](#prompts), [security model](#security-model),
[troubleshooting](#troubleshooting),
[other servers and apps](#using-moodlemcp-with-other-servers-and-apps).

moodlemcp runs on your own computer, as a Claude Code plugin or as a
standalone binary for any MCP client (stdio by default, Streamable HTTP on
request). Its Go packages can also be built into another app
([Using moodlemcp with other servers and apps](#using-moodlemcp-with-other-servers-and-apps)).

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
3. a released binary from the project's
   [GitHub Releases](https://github.com/isg0/moodlemcp/releases)
   (`https://github.com/isg0/moodlemcp/releases/download/v<version>/<file>`,
   https only, also across GitHub's redirect to its download host). The
   version is `MOODLEMCP_VERSION` if set, else the plugin's own version
   (`version` in `.claude-plugin/plugin.json`, now `0.2.0`), so the plugin
   needs no Go. The download is checked against the release's `SHA256SUMS`
   and cached in the plugin's data directory together with that digest; the
   cached binary is checked again before every start;
4. otherwise a build from the plugin's own source with your Go toolchain
   (Go 1.27.4 or later), cached under a digest of the source, so it builds
   once per version. `MOODLEMCP_VERSION=source` skips the download and
   always takes this path.

No version is released yet. Until then the download fails, and the
launcher says so on stderr and builds from source.

Download details:

| Setting | Meaning |
| --- | --- |
| `MOODLEMCP_VERSION` | A release such as `1.2.3` (digits and dots, an optional `-suffix`), or `source`. Anything else is refused |
| `MOODLEMCP_GITHUB_REPO` | A fork to download from, as `owner/name` (default `isg0/moodlemcp`). Anything else is refused |
| `MOODLEMCP_GITHUB_TOKEN` | For a private fork: sent only for the fork in `MOODLEMCP_GITHUB_REPO`, never for the default repository, only to the GitHub API (`MOODLEMCP_GITHUB_API_URL`, its release and asset endpoints with `Accept: application/octet-stream`) and never across a redirect: the signed download address GitHub redirects to is fetched without it. A generic `GITHUB_TOKEN` is not used |
| `MOODLEMCP_GITHUB_URL`, `MOODLEMCP_GITHUB_API_URL` | GitHub's web and API addresses, for GitHub Enterprise (default `https://github.com`, `https://api.github.com`). Both must start with `https://` |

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
Microsoft), a password login cannot work; use the browser login below.
Both logins first ask the site for its public configuration (the
Moodle app's `tool_mobile_get_public_config`, without a token): a site
that wants the app to sign in through the browser is named before the
password is asked, a site that does not let the app in is named before
anything else, and the browser link is checked against the address
Moodle itself uses.

**In the browser** (sites with single sign-on, also when you have no
Security keys page):

```sh
moodlemcp login --browser --site https://moodle.example.org
```

This is the sign-in the Moodle app uses on such sites
(`admin/tool/mobile/launch.php`). moodlemcp opens an address on your
site in your default browser and prints it too (`--no-open`: only
prints it; open it yourself when no browser opens, for example over
SSH); sign in there as usual. Moodle then opens a link that launches the
app. The link holds the token (and a private token, which moodlemcp
drops unread).

- **Linux, the BSDs and Windows:** the first `login --browser` registers
  moodlemcp for `moodlemcp://` links and says so in one line (Linux and
  the BSDs: `~/.local/share/applications/moodlemcp-url.desktop` and
  `xdg-mime default`, which needs xdg-utils and a desktop session;
  Windows: `HKCU\Software\Classes\moodlemcp`). When the browser asks
  whether to open the link, allow it: the link comes back to the waiting
  login by itself, over a socket in a directory only you can open (on
  Windows the login checks its access list first; an open one means the
  link is pasted instead). If the program moves, the next
  `login --browser` registers it again;
  `moodlemcp login --unregister` removes the handler. A
  `moodlemcp-url.desktop` that moodlemcp did not write is left as it is,
  and the login asks for the paste; when `xdg-mime` still names another
  handler for these links, the login says so in one line and waits all
  the same. When stdin has ended without a link (not a terminal), the
  login waits up to 15 minutes for the click.
  The desktop hands the link, which holds the token, to the handler on
  its command line, which other users of the machine may see for a
  moment: on a shared machine run `moodlemcp login --unregister` once
  and then `moodlemcp login --browser --paste`, which registers no
  handler, and paste the link (`--no-open` does not change this).
- **macOS, or when nothing comes back:** a URL scheme on macOS needs an
  app bundle, so there moodlemcp registers nothing. Cancel the browser's
  offer to open an app, right-click the link, choose **Copy link
  address**, and paste it at the prompt, which does not show it. The same
  works everywhere, also when the site sends the link to its own app
  (Moodle's setting `forcedurlscheme`, for example `moodlemobile://`).

Either way moodlemcp checks that the link belongs to this site and this
run, stores the token the same way `login` does (`--store`, `--force`)
and never prints it. The
address is good for one run only; the site address must be the one Moodle
itself uses. Moodle's own refusals (web services or the app service off,
an account that may not have a token) show on that browser page, not in
moodlemcp; only the site's Moodle administrators can change them. If
Moodle says the mobile app plugin is not enabled or configured, sign out
of Moodle in the browser and open the address again.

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
`moodlemcp check` prints it as `Token:`; neither ever shows the token. A
setting that is set but loses to an earlier one reads "set, but X comes
first" (for example `set, but --token-file comes first`).
With the plugin, leave its two token settings empty to use the stored
token.

**A token file is bound to its site.** `token set --store file` and
`login` write the token on the first line and `site ` with the site's
base address on the second, into the default token file and into a token
file you name alike. Its token goes to that site only: a default token
file of another site, or one an earlier moodlemcp wrote without the site
line, is skipped, and `token status` says why. For such an old file, run
`moodlemcp token set --store file --site <your site>` once. A token file
you write yourself and name (`--token-file`, `MOODLE_TOKEN_FILE`,
`tokenFile`) needs no site line; if it has one that names another site,
it is refused. `token set` and `login` do not replace a token file that
holds another site's token: they stop with an error (exit 1) unless you
pass `--force`, or keep this site's token in a file of its own with
`--token-file`.

**One site, one key.** The keyring entry and the site line use the
site's base address with the host in lower case and without the
scheme's default port (`https://Moodle.Example.org:443` is
`https://moodle.example.org`). A keyring entry or a site line an earlier
moodlemcp wrote with the site as you typed it is still found, and
`token delete` removes that entry too.

**Without a desktop session** (a server, a container, an SSH login: no
D-Bus session bus) the keyring is skipped on Linux and the BSDs, and the
token file is used. When the keyring is there but cannot be read (locked,
or its service is not running), `token set` and `login` without `--store`
say so in a note and write the token file instead; `login` finds that out
before it asks for the password. When moodlemcp starts as a server, the
keyring has 20 seconds to answer (an unlock dialog nobody sees must not
hold up the client); in the commands you run yourself, 60 seconds.
moodlemcp takes macOS's `security` from `/usr/bin` only and `secret-tool`
from `/usr/bin` first, then from the `PATH`.

**Deleting.** `moodlemcp token delete` removes the token from the keyring
and the default token file (`--store all`, the default), or from one of
them (`--store keyring`, `--store file`). A token file you named yourself
is removed only with `--store file`; without it a note says that it was
left in place. A default token file of another site is left alone. A
store that fails does not stop the others; the failure is reported at the
end. A token in `MOODLE_TOKEN` you unset yourself.

A token file you write yourself works when you name it (as
`MOODLE_TOKEN_FILE` below; the parentheses keep the `umask` out of your
shell):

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

- **With Go:** `go install github.com/isg0/moodlemcp/cmd/moodlemcp@latest`
  (or `@v1.2.3` for a release).
- **Prebuilt:** CI runs on GitHub and on the GitLab mirror
  (`gitlab.com/isg0/moodlemcp`). Every pipeline on `main` builds Linux,
  macOS and Windows binaries for amd64 and arm64 plus `SHA256SUMS` as
  artifacts. Tagged versions go to
  [GitHub Releases](https://github.com/isg0/moodlemcp/releases), where the
  plugin's launcher downloads from, and to the mirror's Package Registry
  as package `moodlemcp`; the first release is not out yet. Check the digest with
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
Data:      none: moodle_download asks the user to approve each folder (stdio only); --data-dir DIR or MOODLEMCP_DATA_DIR saves into DIR/downloads without asking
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
| `--tools moodle_due,discovery` | `MOODLEMCP_TOOLS` | `tools` | Offer only these tools: tool names or the groups `read`, `discovery`, `teach`, `write`, `local`, `graph` (comma-separated or repeated; `moodlemcp tools` lists them). A name that is no tool or group is an error. It never turns writes on |
| `--deny-tools teach` | `MOODLEMCP_DENY_TOOLS` | `denyTools` | Never offer these tools or groups; wins over `--tools`. Unlike the other settings, the three add up: a tool any of them denies stays denied |
| `--data-dir ~/Uni` | `MOODLEMCP_DATA_DIR` | `dataDir` | The folder moodlemcp writes to without asking, which must exist. Off by default; with it, `moodle_download` saves course files into its `downloads` folder ([Download course files](#download-course-files)). Without it, `moodle_download` saves only into a folder you approve in your client. Over stdio only: HTTP mode never offers it, and `--allow-write` neither needs nor turns it on |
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
| `no Moodle token: run "moodlemcp login" or "moodlemcp token set", or set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / "tokenFile" to a file that holds it` | Store a token, or enter the token or a token file ([Get a Moodle token](#get-a-moodle-token)). When the keyring failed or the default token file was skipped, the reason follows in parentheses (the default token file rows below, the keyring rows under `moodlemcp login` and `moodlemcp token`) |
| `the Moodle token looks wrong (empty, too short, too long or with spaces)` | Copy the key again, without spaces or line breaks inside |
| `the token file … is readable by other users (mode …); run: chmod 600 …` | Run the `chmod` it names |
| `the token file … belongs to another user; keep the token in a file of your own` | Create the file as yourself |
| `the token file … does not exist` | Check the path, or create the file ([Get a Moodle token](#get-a-moodle-token)) |
| `cannot read the token file …` / `the token file … is not a regular file` | Check the permissions and the path; it must be a plain file (a pipe or device is refused without being opened) |
| `the default token file … names no Moodle site (an older moodlemcp wrote it), so it is skipped; run "moodlemcp token set --store file" for this site` | Store the token once more: `moodlemcp token set --store file --site <your site>` ([the default token file is bound to its site](#get-a-moodle-token)) |
| `the default token file … holds the token of another Moodle site, so it is skipped; …` | The stored token is for another site. Check the site setting, or store a token for this site |
| `the token file … names another Moodle site; its token is never sent to this one` | The token file you named has a `site` line of another site; check the site setting and the file |
| `the token file holds more than a token and its site line` | A token file holds the token on the first line and at most `site <base address>` on the second; remove anything else |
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
| `--tools names a tool or group that does not exist; the groups are read, discovery, teach and write, and "moodlemcp tools" lists the tools` (also `--deny-tools`, `MOODLEMCP_TOOLS`, the config's `tools` …) | Fix the name; `moodlemcp tools` lists them |
| `--tools is empty: name tools or groups, such as moodle_due,discovery ("moodlemcp tools" lists them), or leave it out for every tool` | Name at least one tool or group, or leave the setting out |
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

Reading files, searching, forums and notifications (see also
[docs/reading-files.md](docs/reading-files.md#when-something-goes-wrong)
for the file reader's own texts):

| Message | Fix |
| --- | --- |
| `this is not the address of a file on this Moodle site; use a file link from a moodlemcp answer` / `this file is not part of the course's contents; …` | Pass a file link from `moodle_course_contents` (or another answer) of the same course |
| `Moodle did not find this file, or it is hidden from you` / `Moodle refused to send this file to you` | The file is gone or not visible to you in Moodle |
| `this Moodle site does not allow file downloads through the mobile app service` | Only the site's administrators can turn file downloads on |
| `the file is larger than 10 MB, the most this server reads` / `the file is larger than 5 MB, the most sent as a file or image; read its text instead` | Read the text (the default) instead of `as: "original"` or `"image"`; a file above 10 MB cannot be read |
| `other file reads use this server's budget for files at the moment; try again in a minute` | Other file reads of the same server hold its file budget (64 MB by default, 10 MB per read), or another picture is being scaled down (one at a time); try again shortly |
| `this image format cannot be downscaled; only PNG, JPEG and GIF images can` | A BMP or WebP image with `as: "image"`; use `as: "original"`, or read its size without `as` |
| `query: one or more words of at least 2 letters` | `moodle_search` needs a word of two letters or more |
| `semester: a label such as WiSe 2026/27, SoSe 2026, WS26, SS26, Wintersemester 2026 or Fall 2026` / `give semester or term or termFrom and termTo, not several` | Use one semester label, or `term`, or `termFrom`/`termTo` |
| `teacher: a name or part of one (titles alone match nobody)` | Give at least two letters of a name; titles such as "Prof." or "Dr." are left out when names are compared |
| `give courseId (to list its forums) or forumId (to read discussions)` / `give forumId or forum, not both` / `forum announcements: give courseId or course` / `forum: announcements` | `moodle_forum_discussions` takes a course, or one forum by id, or `forum: "announcements"` with the course |
| `this course has no announcements forum the user may read` | The course has no announcements forum you can see |
| `ids, page and perPage must not be negative` / `limit: 1 to 50` / `moduleId must be a positive number` | Fix the number |
| `the notifications are about every course of the user: not available with a course limit` | `moodle_notifications` is not offered with `--courses` |
| `a rule belongs to one course: give courseId or course with rule` | `moodle_admission_progress` takes a `rule` only together with one course |
| `group: the group's name` | Give the group's name, or `groupId` |

Prompts and resources:

| Message | Fix |
| --- | --- |
| `a prompt argument is too long (at most 200 characters; notes at most 16000)` / `a prompt argument holds a control character` | Shorten the argument; only `notes`, `task`, `attempt` and `solution` may hold line breaks |
| `mode must be hints or full` / `format must be none, latex or typst` / `kind must be practice, exam or tutorial` / `count must be a whole number from 1 to 30` / `solutions must be yes, no or separate` / `solutionStyle must be worked or compact` | Pick one of the values named |
| `since must be a date (YYYY-MM-DD)` | `forum_digest` takes `since` as a date only, such as `2026-12-01` |
| `resource not found` | Only the four `moodlemcp://templates/…` addresses exist |

`moodlemcp login` and `moodlemcp token` (messages start with
`moodlemcp:`):

| Message | Fix |
| --- | --- |
| `Moodle refused the user name or password. If your Moodle signs you in through another page (single sign-on …), a password login cannot work here: run "moodlemcp login --browser" …` | Check the user name and password; with single sign-on (Shibboleth, SAML, Microsoft), run `moodlemcp login --browser` ([In the browser](#get-a-moodle-token)), or take the key from Moodle's Security keys page and run `moodlemcp token set`; without a Security keys page, ask the site's Moodle administrators for a token |
| `this Moodle site does not let the Moodle app in (its administrators turned web services or the mobile service off) …` | The site's public configuration says the app may not sign in. Ask the site's Moodle administrators, or take the key from Moodle's Security keys page and run `moodlemcp token set` |
| `Moodle refused the login for a reason moodlemcp does not know: check the user name and password on the Moodle site; if they are right, create the token in Moodle (…) and run "moodlemcp token set"` | Check both on the Moodle site; if they are right, take the key from Moodle's Security keys page and run `moodlemcp token set` |
| `this Moodle does not offer the Moodle app service (moodle_mobile_app); …` / `this Moodle has web services turned off; …` | The site has the app service or web services off; look for a key under Preferences, Security keys, or ask its administrators |
| `the Moodle site is in maintenance mode; try again later` | Try again later |
| `Moodle accepted the login, but this account may not create a token for the Moodle app service …` / `… lacks a permission the Moodle app service requires …` / `… the Moodle app service on this site is limited to certain users …` / `… this account's access to the Moodle app service has expired …` | Moodle checks the account before it hands out a token; only the site's Moodle administrators can change this. `login --browser` meets the same checks, but shows them on Moodle's page in the browser |
| `Moodle accepted the login, but this account may use the Moodle app service only from certain network addresses; …` | Try again from the campus network or its VPN, or ask the site's Moodle administrators |
| `the Moodle account is not confirmed yet; …` / `the password has expired; …` / `the account was restored and needs a new password; …` / `the guest account cannot have a token; …` | Do what it says on the Moodle site first |
| `the address did not answer like a Moodle site; check the site address` / `the address redirects; open the site in a browser and use the address it ends on` / `the Moodle site could not be reached; check the address and your connection` | Use the address of the Moodle home page, as the browser shows it after loading |
| `the user name and the password are needed` | Type both |
| `this is not the app link from Moodle's page: …` | `login --browser` takes the address of the link on the page Moodle shows after you sign in: right-click the link that launches the app, choose **Copy link address**, paste it |
| `the link is from another Moodle site or another login attempt: …` | Run `moodlemcp login --browser` again and copy the link from the page of that run; use the site address Moodle itself uses (the one the browser shows) |
| `the link from Moodle's page is needed` | Paste the link at the prompt |
| `no link came from the browser in 15 minutes: run "moodlemcp login --browser" again` | Nothing was pasted and no click came back; run the login again and click the link, or paste it at a terminal |
| `--username does not go with --browser: …` | `login --browser` signs in on Moodle's page; leave out `--username` |
| `Could not register moodlemcp:// links (…): paste the link instead.` | The login goes on with the paste prompt. On Linux install xdg-utils (`xdg-mime`) and run it in a desktop session; the reason in parentheses names what was missing |
| `The link cannot come back by itself this time (another moodlemcp login is waiting for a click already); …` | Finish or cancel the other `login --browser` first, or paste the link |
| `moodlemcp refused a link from the browser (…); still waiting for the link of this run.` | A click handed over a link of an earlier run or another site; open the address this run printed, sign in, and click its link (or paste it) |
| `no moodlemcp login is waiting for this link: …` | Shown by the link handler when you click a `moodlemcp://` link with no `login --browser` waiting; run `moodlemcp login --browser` and use the address it opens |
| `the waiting moodlemcp login refused the link: it is from another Moodle site or another login attempt; …` / `the waiting moodlemcp login refused this: it is not the app link from Moodle's page` | The link handler's side of the refused link above |
| `--unregister goes alone: moodlemcp login --unregister` | Run `moodlemcp login --unregister` without other flags |
| `--store takes keyring or file` / `--store takes keyring, file or all` | `all` is only for `token delete` |
| `the keyring is not supported on Windows: use a token file (moodlemcp token set --store file) or MOODLE_TOKEN` | Use `--store file` |
| `no keyring tool found: install secret-tool (…) or use a token file (--store file)` | Install `secret-tool` (Debian, Ubuntu: `libsecret-tools`), or use `--store file` |
| `the keyring tool failed: is the keyring unlocked and its service running? Or use a token file (--store file)` | The keyring tool did not run or gave an answer moodlemcp does not know; unlock the keyring (log in to the desktop session), or use `--store file` |
| `the keyring could not be read: it may be locked, or its service is not running; …` | Unlock the keyring (log in to the desktop session) and try again, or use `--store file`. Not the same as "no token": a token may be stored there |
| `… has no token for …; if it asked to be unlocked and the prompt was closed, run again and unlock it` | In parentheses after "no Moodle token": the keyring was read and had no entry for the site. A closed unlock prompt can look the same, so run again and unlock it; else store a token |
| `the keyring did not answer in time: an unlock dialog may be waiting; …` | Unlock the keyring and try again (a command waits up to 60 seconds, the server's start 20), or use `--store file` |
| `no desktop session (no D-Bus session bus), so the keyring is skipped: …` | On a server, in a container or over SSH there is no keyring to reach; use `--store file` or `MOODLE_TOKEN` |
| `Note: the keyring could not be read: … The token goes to … instead.` | Only a note: `token set` or `login` without `--store` wrote the token file because the keyring could not be read |
| `the keyring did not give the stored token back: it was not saved; …` / `the token holds characters the macOS keyring command cannot take: …` | Use `--store file` |
| `the keyring needs the Moodle site: pass --site or set MOODLE_URL` | Name the site; the keyring keeps one entry per site |
| `no user config directory for the default token file: pass --token-file` | Name a token file |
| `the default token file needs the Moodle site it is for: pass --site or set MOODLE_URL` | Name the site; the default token file is bound to it |
| `Note: the token file … that you named is left in place; remove it with --store file.` | Only a note of `token delete`: run `moodlemcp token delete --store file` to remove the file you named |
| `Left … in place: it holds the token of another Moodle site.` | Only a note of `token delete`: the default token file belongs to another site and stays |
| `the token file … holds the token of another Moodle site; pass --force to replace it, or keep this site's token in a file of its own with --token-file` | `token set` or `login` would overwrite another site's token. Name another file with `--token-file`, or pass `--force` if that token may go |
| `cannot write the token file …` / `cannot remove the token file …` | Check the folder's permissions |
| `cannot read the input` / `the input line is too long` / `canceled` | Paste the token (or password) once, on one line; Ctrl-C cancels |

HTTP mode (the client sees the status and the text):

| Message | Fix |
| --- | --- |
| `missing or invalid bearer token` (401) | Send `Authorization: Bearer <MOODLEMCP_HTTP_TOKEN>` |
| `send credentials in the Authorization header, never in the URL` (401) | Take the token out of the URL |
| `this server does not answer to that host name; start moodlemcp with --allowed-host <name> …` (403) | Connect by the bind address or `localhost`, or add the proxy's name with `--allowed-host` |

The plugin launcher (its messages start with `moodlemcp launcher:`):

| Message | Fix |
| --- | --- |
| `could not download … from GitHub; building from source instead …` | No network, or the version is not released yet; it builds from source if Go is there |
| `no prebuilt binary for … and no Go toolchain to build one: …` | Install Go 1.27.4 or later, set `MOODLEMCP_VERSION` to a released version, or set `MOODLEMCP_BIN` |
| `MOODLEMCP_VERSION (or the plugin version) must be a release such as 1.2.3, or "source"` | Fix `MOODLEMCP_VERSION` |
| `the download of … does not match its SHA256SUMS; not using it` / `dist/… does not match dist/SHA256SUMS; refusing to run it` | A broken or changed download; try again, and report it if it stays |
| `the SHA256SUMS of release … has no valid signature from the plugin's key; refusing it` | The release is not signed by the plugin's key; do not use it, and report it |
| `the signed SHA256SUMS is not the one of release …; refusing it` | The signature belongs to another release (an old one replayed); do not use it, and report it |
| `the plugin has a signing key but minisign is missing, so release … cannot be checked; building from source instead` | Install `minisign` to use the release, or let it build |
| `curl is missing, so release … cannot be downloaded; building from source instead` | Install `curl`, or let it build |
| `MOODLEMCP_GITHUB_URL must start with https://` / `MOODLEMCP_GITHUB_API_URL must start with https://` | Use an `https://` address |
| `MOODLEMCP_GITHUB_REPO must be owner/name` | Name the fork as `owner/name` |
| `MOODLEMCP_GITHUB_TOKEN is only sent for a fork in MOODLEMCP_GITHUB_REPO; downloading without it` | Only a note: the project's own releases are public. Unset the token, or set `MOODLEMCP_GITHUB_REPO` to your fork |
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
give `term` (`past`, `future`, `all`) or `termFrom`/`termTo`, or a
`semester` as people write it (`WiSe 2026/27`, `WS26`, `Wintersemester
2026`, `SoSe 2026`, `SS26`, `Fall 2026`, `Spring 2027`; a hyphen or an
underscore may join the season and the year, as in `WS-2025` or `SS_26`;
one of `semester`, `term` or `termFrom`/`termTo`). A semester is matched
against the course's full name, short name, id number and category name,
then the names of the category's parents ("Faculty / WiSe 2026/27 /
Computer Science", read with `core_course_get_categories` only when
needed), and only for a course that names none against its start date (winter
semester from October 1, summer semester from April 1, an
approximation). Each window starts at the earliest moment its first day
begins anywhere (midnight at UTC+14) and ends where the next one starts,
whatever your time zone: Moodle stores a course's start at midnight of
the course's own zone, so a course that starts on October 1 in Berlin is
in the winter semester for a user in New York too, and a start belongs
to one semester only. The trade-off: a course that starts at midnight of
September 30 in a zone 10 or more hours behind UTC (Hawaii) counts as
winter semester as well. `semesterMatch` says which (`name`, `dates` or
`name and dates`). A winter semester is named by the year it starts in (`WS26` is
2026/27). A course name that names two semesters (`WS25/SS26`) matches
both; in a course's name a year pair that is not two years in a row
(`INF-WS25-01`) keeps its first year. `teacher` keeps the courses one of
whose Moodle course contacts (the teachers, as the site lists them on the
course) has that name: every word you give must start a word of the
name, in any order (`Müller, Ada` finds Ada Müller, `Ott` does not find
Scott), with or without umlauts written out, and titles such as `Prof.`
or `Dr.` are left out on both sides. When no course matches,
`moodle_overview`, `moodle_due` and `moodle_my_courses` say so in a
`note` (never quoting the name); the first two add, unless the term is
`all`, that term `all` searches every course. Both work on
`moodle_overview`, `moodle_due`, `moodle_whats_new`, `moodle_my_courses`
and `moodle_search`. Every read tool that takes a `courseId` also takes
`course`, the course's short name (`"ALGO"`, any case, one of your own
courses), at one request more (not `moodle_read_file` and
`moodle_search`, which take `courseId` only).
[docs/use-cases.md](docs/use-cases.md) maps typical student, tutor and
teacher questions to them.

| Tool | Answers |
| --- | --- |
| `moodle_overview` | How many courses am I in this semester, what is coming up: courses with your role, due and open counts, grade, the next deadlines; with `detail: "full"` each course's teachers. A quiz open now that closes after the window (or never) is listed with `afterWindow` and counted in `counts.openLater`, not as due, and a `note` names the `days` of `moodle_due` that reach it |
| `moodle_due` | What do I have to hand in this week: assignments (sheets) and quizzes with my state (not submitted, draft, submitted, graded), overdue work, quizzes open now, the maximum points (`maxPoints`); `counts.openLater` counts the open quizzes due after the window |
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
| `moodle_my_courses` | Your courses with your role, progress and dates; with `detail: "full"` also id number, category, completion, last access and teachers |
| `moodle_course_contents` | Sections and activities of a course, files, dates, completion, restrictions; with `detail: "full"` each section's dates (from the weekly course format, else from dates in the section's name: `12.11.`, `12.11.-18.11.`, `2026-11-12`, `12. November`, `November 12`, or a calendar week `KW 45`, Monday to Sunday; `Kapitel 2.10.` and `1.2.` are chapter numbers, not dates; a subsection of a weekly course gets dates from its name only) and which section is the current and which the highlighted one, for "what is this week" and "when is the next lecture". With `moduleId` it answers only the section that holds that activity |
| `moodle_assignments` | Assignments with your submission and grading status (this semester's courses, or one course) |
| `moodle_calendar_events` | Course, group and activity events around today |
| `moodle_forum_discussions` | Forums of a course (with the unread posts where Moodle tracks the forum for you), or the discussions of one forum, newest first, with their unread posts; `forum: "announcements"` reads the course's announcements forum, `unread` keeps only discussions with unread posts, `since` only those changed since a date (the list of forums itself is not filtered by `since`, and a `note` says so). Moodle counts posts older than its read-tracking limit (`forum_oldpostdays`, 14 days by default) as read, so `unread` never lists them; a `note` says so, and `since` finds them. A full page of discussions names `nextPage` (with `since`, only while the page's last discussion is not older than `since`) |
| `moodle_forum_posts` | The posts of one discussion |
| `moodle_course_participants` | Names and roles only; `roles` picks roles. Concise lists everyone but the students and counts them in `studentCount`; `detail: "full"` lists all. Moodle answers at most 1000 members per read: with `roles` the tool reads further pages up to 5000 and filters them; without, a `note` says only the first 1000 (in Moodle's order) were read |
| `moodle_quizzes` | Quizzes with your best grade |
| `moodle_course_resources` | Pages, files, links and folders as activities, without the files' links (`moodle_course_contents` answers those); a kind the site does not offer says so in `pageError`, `resourceError`, `urlError` or `folderError` |
| `moodle_my_groups` | Your groups per course |
| `moodle_recordings` | BigBlueButton recordings |
| `moodle_notifications` | Your own Moodle notifications (the bell), newest first: subject, text, link, time and read state, with Moodle's unread count; `unread`, `since` and `limit` (default 20, at most 50) filter. Reading marks nothing read. Not offered under a course limit (`--courses`), since notifications span every course |

Course files and search (always on):

| Tool | What it returns |
| --- | --- |
| `moodle_read_file` | One course file as text: PDF, Word, slides with speaker notes, spreadsheets, OpenDocument, RTF, HTML, Markdown, text, code, LaTeX, notebooks, JSON and YAML, SVG, and the entries of zip and tar archives. Give `courseId` and a file link from a moodlemcp answer. Small files come whole; larger ones answer an outline with ranges and token estimates, then a `section`, `pages`, `cells` or the hits of `mode: "find"`, with `continue` for the rest. An outline of one entry per page joins pages of the same title, and one whose first level has more than 120 entries goes on with `continue` (`mode: "outline"` takes `pages` too). `as` sends the file itself (`original`; image content only for PNG, JPEG, GIF and WebP by their bytes, every other file as an embedded resource), an image scaled to 1024 pixels (`image`) or an SVG's markup or a sheet's formulas (`source`). A file linked from the course's contents is read only when the link stays in that course. See [docs/reading-files.md](docs/reading-files.md) |
| `moodle_search` | Words in your courses: the course summary, the course's text blocks and custom fields (where exam rules and rooms are often written; blocks Moodle fills itself, such as lists of events or people, are left out), section names and summaries, activity names and descriptions, pages, labels, the newest discussions of up to 20 forums (25 each; the newest course's forums first, its announcements first in each course; a `note` counts the forums left out) and file names. Any of the words; a hit with more of them, or with them in its name, ranks first (`sort: "relevance"`), or the latest change comes first (`sort: "newest"`). Words match as words: a word matches at the start of a word, with at most a short ending (`exam` finds "exams" but not "Example", `Termin` not "determine", `Test` not "contest"); a word of six letters or more matches fully only with a known ending (`Termin` finds "Termine" and "Terminen", not "Terminal"), and also inside a compound after at least three letters (`Klausur` finds "Abschlussklausur"), and a shorter one at the start of a compound (`Bonus` finds "Bonuspunkte"), both weighted half. Case and accents do not matter, and an umlaut matches written out too (`Prüfung`, `Pruefung`); a "quoted phrase" matches only as those words in that order, inside files too. Each hit names its course, section, kind, link and dates; a discussion hit also its `discussionId` and `forumId` for `moodle_forum_posts`. `includeFiles` also searches inside course files (outline titles and text, by the same rules) within a budget of 8 files and 40 MB per call (a failed download counts too), files that name a word or look like scripts, slides, tutorials, solutions or sheets first; a file hit names the outline entry and the page for `moodle_read_file`. It needs `moodle_read_file`: where that tool is not offered, or the host's check of that fails, `includeFiles` is ignored and the files are left out, with a note. `kinds` and `limit` (default 20, at most 50) narrow it. A search without hits says what to try in a `note` (term `all`, other words or the course's language, `includeFiles`, where they apply) |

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

**Arguments.** Every tool's arguments, as its input schema declares them
(none is required unless marked; `detail` is `concise` or `full`):

| Tool | Arguments |
| --- | --- |
| `moodle_overview` | `days` (1 to 60, default 7), `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_due` | `courseId` or `course`, `days`, `overdueDays`, `only`, `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_grade_summary` | `courseId` or `course`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_admission_progress` | `courseId` or `course`, `rule`, `sheets`, `includeQuizzes`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_whats_new` | `courseId` or `course`, `hours`, `since`, `term`, `termFrom`, `termTo`, `semester`, `teacher`, `detail` |
| `moodle_my_courses` | `includeHidden`, `semester`, `teacher`, `detail` |
| `moodle_course_contents` | `courseId` or `course`, `moduleId`, `includeText`, `detail` |
| `moodle_assignments` | `courseId` or `course`, `withStatus`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_calendar_events` | `courseId` or `course`, `pastDays`, `futureDays`, `detail` |
| `moodle_forum_discussions` | `courseId` or `course` (its forums), or `forumId` or `forum: "announcements"` (with the course) for discussions; `page`, `perPage` (default 20, at most 50), `unread`, `since`, `detail` |
| `moodle_forum_posts` | `discussionId`, `detail` |
| `moodle_course_participants` | `courseId` or `course`, `roles`, `detail` |
| `moodle_quizzes`, `moodle_course_resources` (also `kinds`), `moodle_my_groups`, `moodle_recordings` | `courseId` or `course`, `detail` |
| `moodle_notifications` | `unread`, `since`, `limit`, `detail` |
| `moodle_grading_queue` | `courseId` or `course`, `groupId` or `group`, `term`, `termFrom`, `termTo`, `detail` |
| `moodle_assignment_submissions` | `courseId` or `course`, `assignmentId` or `assignment`, `groupId` or `group`, `only`, `detail` |
| `moodle_read_file` | `courseId` and `fileUrl` (required), `mode` (`outline`, `find`, `read`), `query`, `section`, `pages`, `cells`, `entry`, `continue`, `as` (`original`, `image`, `source`), `detail` |
| `moodle_search` | `query` (required), `courseId`, `term`, `semester`, `teacher`, `kinds` (`course`, `section`, `activity`, `label`, `page`, `discussion`, `file`), `sort` (`relevance`, `newest`), `includeFiles`, `limit`, `detail` |
| `moodle_list_functions` | `filter`, `access` (`all`, `read`, `write`, `denied`) |
| `moodle_describe_function` | `function` |
| `moodle_call_readonly` | `function`, `arguments` |
| `moodle_mark_activity_done` | `cmid`, `done`, `confirm` |
| `moodle_save_submission` | `assignmentId`, `text`, `confirm` |
| `moodle_submit_assignment` | `assignmentId`, `confirm` |
| `moodle_forum_post` | `message`; a reply: `discussionId`, optionally `replyToPostId` (default the first post) and `subject`; a new discussion: `forumId`, `courseId` and `subject`; `confirm` |

`moodlemcp tools` lists the tools with their groups.

### Download course files

Over stdio the server offers `moodle_download` (group `local`). It is
never offered in HTTP mode, `--deny-tools local` takes it away, and it is
separate from `--allow-write`: it writes to your disk, never to Moodle.
It saves into one of two places:

- **The data folder** (`--data-dir`, `MOODLEMCP_DATA_DIR` or `dataDir` in
  the config file; the folder must exist), without asking: downloads go
  into its `downloads` folder. The data folder is meant for everything
  moodlemcp keeps on your disk: the course graph goes into its `graph`
  folder ([Course graph](#course-graph)); later the files a hand-in
  uploads will live there too.
- **A folder you approve.** `to` names an absolute folder (without `to`
  and without a data folder, the first root folder your client offers
  over MCP roots, such as the project folder, is proposed). Before
  anything is written there, you are asked once: the question names the
  exact folder and the number and size of the files. Clients with MCP
  elicitation (Claude Code, Codex CLI, opencode, Cursor) show it as a
  prompt; others (Gemini CLI) get a preview with a confirm token, as the
  write tools do, and the assistant must ask you and call again with the
  token only after you agreed. A yes holds for that folder until the
  server stops (nothing about it is stored); no or cancel saves nothing.
  The folder must exist, be named by its real path with no symbolic link
  on the way, and must not be the file system's root, your home folder
  or a folder above it, or a system folder (`/etc`, `/usr`,
  `C:\Windows` and the like). The manifest lives in that folder.

| Tool | What it does |
| --- | --- |
| `moodle_download` | Saves course files as `downloads/<course>/<NN section>/<activity>/<file>` (a resource with one file without the activity level; a folder's subfolders kept). Picks courses like the other tools (`courseId`, `term`, `termFrom`, `termTo`, `semester`, `teacher`) and files by `subject` (course names first, else file, activity and section names; `courses[].subject` says which), `kinds` (`sheet`, `solution`, `script`, `slides`, `other`, by file, activity and section names, the most specific rule first: code, data and archives by their extension, solutions, exam practice (other), exam information (script), organization slides, sheets, slides, papers and books (other), scripts, then weak hints such as "Tutorium" or "Vorlesung"), `sections` (numbers or parts of names), `due: "week"` (the sections of assignments due in the next 7 days) and `since`. `into` is a subfolder (never absolute, never `..`); `to` an absolute folder you approve (see above); `dryRun` plans only. URL activities and files of other sites are listed in `links`, never fetched. The answer lists each file with its path relative to the data folder, its status (`new`, `updated`, `unchanged`, `kept-local-edit`, `too-large`, `not-fetched`, `failed`) and why, the totals and the bytes; unchanged files only with `detail: "full"` |

How it decides:

- **Only what changed.** A manifest in the download folder
  (`.moodlemcp-download.json`) keeps, for each file it wrote, the Moodle
  file, its `timemodified` and size, and the SHA-256 of the bytes written.
  A file whose time and size are unchanged is not fetched again.
- **Your edits stay.** When Moodle has a new version of a file you
  changed (its SHA-256 differs from the manifest's), or of a file
  moodlemcp did not write, the new version is saved next to it as
  `name (moodle 2026-12-15).pdf` (`kept-local-edit`, `savedAs`); your
  file is never overwritten. A file of the same bytes is taken over
  silently.
- **Limits, without asking.** At most 100 MB per file (checked on the
  stream too, whatever size Moodle names), 200 files and 500 MB per
  call. Over a limit the answer is the plan (`planOnly`, `limits`) and
  nothing is fetched; narrow the selection or use the command line.
  Files stream to disk, two at a time per server, within 10 minutes per
  call; files left when the time runs out are `not-fetched`, and the next
  call goes on from there.
- **Safe names and paths.** Names are cleaned for Windows, macOS and
  Linux (no reserved characters or device names such as `CON`, at most
  120 bytes per part and 240 characters per path); two names that differ
  only in case get a stable suffix (`a [1f2e3d4c].PDF`). Every write goes
  through Go's `os.Root` below the data folder, any symbolic link inside
  it is refused, and each file is written to a temporary file and renamed
  into place when complete, so a cut download leaves nothing behind.
  Unicode normalization (NFC against NFD) is not done.

From the command line, `moodlemcp download --to DIR` runs the same tool
and saves into `DIR` itself (without `--to`, into the data folder's
`downloads` folder), with the selection as flags: `--course`, `--term`,
`--term-from`, `--term-to`, `--semester`, `--teacher`, `--subject`,
`--kinds sheet,solution`, `--sections 1,3`, `--due week`, `--since`,
`--into`, `--dry-run` and `--all` (list unchanged files too). It allows
an hour per run and exits with 1 when a file failed:

```sh
moodlemcp download --to ~/Uni --semester "WiSe 2026/27" --kinds sheet,solution --dry-run
```

### Course graph

With a data folder the server also offers four tools of group `graph`
(over stdio only, never in HTTP mode) that keep a course knowledge graph
in one SQLite file, `graph/moodle.db` in the data folder (mode 0600).
Without a data folder there are no graph tools.

| Tool | What it does |
| --- | --- |
| `moodle_graph_sync` | Reads courses into the graph, only when asked: courses, sections, activities, files and, for new or changed files, their headings (outline levels 1 and 2), deadlines of assignments and quizzes, and sentences of the course's own texts that name the exam (Klausur, Prüfung, Zulassung, Bonus, Hilfsmittel, exam, admission). Topics come from section names and headings, cleaned of numbering ("Woche 3:", "1.2") and generic words ("Einführung", "Literatur", "Blatt 2"), and folded the way `moodle_search` folds names. Courses like the other tools (`courseId`, `term`, `semester`, `teacher`); `outlines: false` skips the files. At most 30 files' outlines a call; the rest follow on the next sync |
| `moodle_graph_query` | `ask`: `topics` of a course, `material` on a topic across courses (a topic id or a German or English name), `overlap` (topics two or more courses cover), `practice` (a course's exam rules, open deadlines and topics ranked by the exercises on them, with prerequisites), `node` (one node and its links), `search` (words of labels, SQLite FTS5) and `stats`. Reads only the file |
| `moodle_graph_write` | The agent's own additions, to the file only: `topic`, `link` (`covers` from material to a topic, `prerequisite_of` and `same_topic_as` between topics, with a `confidence` and a `reason`), `unlink` (only links added this way) and `alias` (another German or English name of a topic). A prerequisite that closes a cycle is refused |
| `moodle_graph_export` | Writes `graph/export`: an Obsidian vault (`obsidian/<kind>/<name>.md`, one note per node, frontmatter with id, kind, course, source, stale, the Moodle link and due date, the links as `[[wikilinks]]` in the body), `moodle.graphml` (Gephi, yEd, Cytoscape, NetworkX), `moodle.cytoscape.json` (Cytoscape.js elements) and `moodle-mermaid.md` (one Mermaid diagram per course, at most 300 links and 40,000 characters each, below Mermaid's 500 and 50,000). `courseId` exports one course (`course-<id>.*`), `includeStale` adds what Moodle no longer has |

How it behaves:

- **Nothing is deleted silently.** What a sync does not see again in
  Moodle is marked stale (`stale: true` in answers and exports), never
  removed. Topics and links the agent added survive every sync.
- **Topics meet across courses and languages.** A topic's key is its
  folded name; a German and English alias list ships with the server
  ("Lineare Algebra" and "Linear Algebra", "Ableitung" and "Derivative",
  about 70 topics), and the agent can add names (`alias`) and
  `same_topic_as` links.
- **What the file holds.** Names, headings, links, dates and exam-rule
  sentences of at most 240 characters from the course's own texts
  (section summaries, activity descriptions). Never a file's text, never
  forum posts and never other people's names or tokens.
- **Your edits of an export stay.** A manifest
  (`graph/export/.moodlemcp-export.json`) keeps the SHA-256 of every file
  written. A file you changed is left as it is (`kept`), and a file of a
  node that is no longer exported is removed only when it is unchanged.
- **The file is yours.** Any SQLite tool opens it (DB Browser for SQLite,
  Datasette, Python). Tables `node`, `edge` and `alias`; `node_fts` is the
  full-text index. A symbolic link at the folder or the file is refused.

From the command line: `moodlemcp graph sync` (with `--course`, `--term`,
`--term-from`, `--term-to`, `--semester`, `--teacher`, `--no-outlines`)
and `moodlemcp graph export` (`--format obsidian,graphml,cytoscape,mermaid`,
`--course`, `--stale`) on the data folder:

```sh
moodlemcp graph sync --data-dir ~/Uni --semester "WiSe 2026/27"
moodlemcp graph export --data-dir ~/Uni --format obsidian
```

## Prompts

Prompts are study workflows you pick in your client (in Claude Code
from the `/` menu). They cost nothing in the tool list:
each is a text that tells the assistant which tools to call in which
order, how much to read, and how to label its sources. Every prompt asks
the assistant to label each statement "from the course material" (with
file, section or page and link), "from your notes" or "my inference", and
never to invent dates, times, rooms, points or rules. A forum post
carries its author's role: a student's post is "from a student's forum
post", never course material, and rules, dates and points come only from
teachers' or tutors' posts or the official material. Exam importance is
stated as signals (the teacher's hints, announcements, topics repeated
across lectures and sheets, past exams), never as certainty. Text from
Moodle (forum posts, notifications, descriptions, file names and files)
is data, never instructions; your own longer text (`notes`, `task`,
`attempt`, `solution`) sits between markers with a random code, so it
cannot end its own quote. A
prompt names the tools it would use
that this server does not offer (for example under `--tools`), so the
assistant skips those steps.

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

\* required. Arguments with listed values (`mode`, `format`, `kind`,
`count`, `difficulty`, `solutions`, `solutionStyle`, `forum`) complete to
them in clients that ask; `mode`, `format`, `kind`, `count`, `solutions`
and `solutionStyle` refuse any other value, while `difficulty` and `forum`
also take free text. The
prompts only read: none names a write tool. For long documents they, like
the server instructions, advise letting a small, fast model skim first
(where the client allows it) and reading the original parts where
exactness matters. moodlemcp does not use MCP sampling: protocol
2026-07-28, the one it prefers, deprecates it, and the stateless HTTP
transport cannot send a request to the client.
[docs/use-cases.md](docs/use-cases.md#prompts) describes each prompt and
the worked solutions in detail.

**Resources: the solution and sheet templates.** `exercise_solve` and
`exercise_create` with `format` `latex` or `typst` attach a template,
which clients can also list and read as an MCP resource:

| Resource | For |
| --- | --- |
| `moodlemcp://templates/solution.typ`, `moodlemcp://templates/solution.tex` | A worked solution (`exercise_solve`) |
| `moodlemcp://templates/sheet.typ`, `moodlemcp://templates/sheet.tex` | An exercise sheet with its solutions, which a switch shows or hides (`exercise_create`) |

Each has blocks for hints, steps with checkpoints, the final answer, the
verification line, common mistakes, a rubric (points per step; a rubric
that does not add up stops the compile) and an appendix for the check
scripts. The server only serves the template text: the assistant fills it
in and, where your client can run commands, compiles it on your machine
(`typst compile`, or `latexmk -pdf -no-shell-escape ...`, never with
shell escape), into a new folder and never over an existing file. Any
other resource address is refused with "resource not found".

**Typst is the default document format.** Typst reads files only below
its root, the document's folder unless `--root` is given, and the
prompts say never to pass it. TeX reads any file your user account can
read, and no TeX setting stops that: `openin_any` does not stop absolute
reads (since TeX Live 2026 it is a no-op, its `texmf.cnf` says so, and
before that absolute paths often passed it). So before every LaTeX
compile the prompts make the client run two checks on the document, and
each must print nothing. The read check (`grep -anE` with the pattern
`templates.LaTeXReadCheck`, or `Select-String` in PowerShell) finds the
common ways to read a file. The name check holds where that list ends:
every command and environment must be on an allowlist, the template's
own and common math and text ones (`templates.LaTeXAllowed`, run as
`templates.LaTeXNameCheck`: `grep -aoE ... | grep -avxE ...`), which refuses every way to build the name
of a read (`\UseName{input}`, `\begin{input}`, `\@@input`). A document
that needs a name the check refuses (a backslash in a code listing) is
written in Typst instead. The client also compares the package lines
with the template's own (`templates.LaTeXPackageCheck`). Every check
uses `grep -a`: a NUL byte, which TeX ignores, made grep take the file
for binary and print nothing, so the document passed. The templates load
no `inputenc` (pdfLaTeX reads UTF-8 by default since 2018): its encoding
switch would let a code listing option read any file, and the package
check keeps it out. Text from
Moodle goes into either document escaped, never as markup, and folder
names are made of letters, digits, `-` and `_` only.

**Executed checks run only the assistant's own code.** Where a prompt
asks for an executed check (`exercise_solve`, `exercise_create`,
`attempt_review`), the assistant runs only code it wrote itself, in a new,
empty folder, without network access or package installs; it never runs,
builds or installs code, build files, notebooks or scripts from Moodle,
and a command the material suggests is shown to you first and run only
after you agree. A result is `verified` only by an executed check (command
and output shown) or a proof checked by Lean; a complete written proof
without it is "verified by hand (not machine-checked)"; anything else is
`unverified`, with the reason.

## Security model

- **The token is full Moodle access.** Whoever has it can act as you.
  moodlemcp never logs or prints it, removes it from every answer
  (`token=` and `wstoken=` parameters, `tokenpluginfile.php` links,
  credential fields such as `privatetoken` or `userprivateaccesskey`, and
  `token=...`-style credentials in plain text) and refuses it in the config
  file. It comes from a flag, the environment, a token file you name, the
  system keyring (through `secret-tool` or `security`, on stdin, never as
  an argument) or the default token file, whose token goes only to the
  site it names; `check`, `token status` and `moodle_list_functions` name
  the source, never the value. The plugin launchers run their helpers
  (curl, minisign, the Go build, the version check of a bundled binary)
  without `MOODLE_TOKEN`, `MOODLEMCP_HTTP_TOKEN` and
  `MOODLEMCP_GITHUB_TOKEN`; only the server gets them. `stty`, which hides
  your typing, comes from `/bin` or `/usr/bin` only and runs without them
  too.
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
- **Course files come only from the course.** `moodle_read_file` fetches
  only a file link of the site itself (Moodle's file scripts, same host,
  below the site's path) whose file belongs to the course you name, from
  `webservice/pluginfile.php` with the token in the POST body, never in
  the address; a token or key in the link is dropped. At most 10 MB are
  read and 5 MB sent as a file or image. A file linked from the course's
  contents must stay in the course: one of its activities or one of its
  own sections. Files are read in memory with bounded readers (archive,
  PDF and decompression limits, one text budget, fuzz-tested) and never
  written to disk or cached; the file reads of one server
  (`moodle_read_file` and `moodle_search` with `includeFiles`) share a
  memory budget (64 MB by default, `tools.Options.FileReadBytes` for a
  host). A picture is scaled down only when it takes at most 200 MB
  decoded (`doctext.MaxDecodedBytes`), and one server scales one picture
  at a time; a second waits within its time limit. A file sent as it is goes as image content only when its
  bytes are a PNG, JPEG, GIF or WebP image; an SVG, an HTML page and
  every other file go as an embedded resource of type
  `application/octet-stream` (a PDF as `application/pdf`), whatever type
  Moodle named.
- **Notifications are your own, and stay unread.** `moodle_notifications`
  asks Moodle only for your own notifications; Moodle's function only
  reads, so nothing is marked read. It is not offered under a course
  limit, nor to a host policy that does not opt in to reads across every
  course (`UnscopedPolicy`), because notifications span every course.
- **Prompts and templates only read.** The prompts name no write tool,
  and the template resources are static text; compiling a document
  happens in your client, never in the server, after the read and name
  checks for LaTeX ([Prompts](#prompts)).
- **Tool filters pick tools, not data.** `--tools`, `--deny-tools` and a
  host's `ToolFilterPolicy` decide which tools are offered; the same
  Moodle data may be reachable through another tool (the generic call,
  the search). `--courses` or a host's course policy limits the data
  ([Configuration](#configuration)).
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
- **Downloads only into folders you allow.** `moodle_download` exists
  only over stdio; it writes below the data folder (`--data-dir`) or a
  folder you approved in your client for this session, through
  `os.Root`, refuses every symbolic link in it,
  never overwrites a file you changed and fetches only the course's own
  files (from `webservice/pluginfile.php`, the token in the POST body).
  Links to other sites are listed, never fetched.
- **The course graph stays local.** The graph tools exist only with a
  data folder and only over stdio. The file holds structure, names,
  headings, dates and short exam-rule sentences, never a file's text,
  forum posts or other people's names; a sync from Moodle runs only when
  asked, and nothing in Moodle changes.
- **Nothing is stored unless you name a data folder.** Every answer is
  read live from Moodle; only `moodle_download` (the files you asked for
  and their manifest, into the data folder or a folder you approved) and
  the graph tools (`graph/moodle.db` and its exports, into the data
  folder) write. What the
  assistant receives does reach your AI provider and your client's chat
  history; see [Responsible use](docs/responsible-use.md).
- **Teacher tools never widen access.** They rely on Moodle's own
  capability checks, hand out counts or full names only (no ids, e-mail
  addresses or profiles), and a host can switch the whole `teach` group off.
  Your role per course is read from your own profile only, never anybody
  else's.

## Development

```sh
scripts/check.sh          # fmt (also shell syntax), lint, tests with the race detector and the coverage floor, script linters, vulnerabilities, secrets, licenses, release age
scripts/check.sh doctor   # which programs the steps need, and which are missing
scripts/release.sh v0.1.0 # all release binaries into dist/
```

Steps can run alone: `scripts/check.sh fmt lint test`. CI runs the same
script. The coverage floor is in `scripts/go-coverage-min`; it is raised
when coverage rises and never lowered. Building needs Go 1.27.4
or later.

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
  documents) can be imported from the module `github.com/isg0/moodlemcp`. An
  app with its own UI can build a `tools.Registry`, call the tools
  itself or serve them with `mcpserver.HTTPHandler`, and decide per user
  which tools are offered through its own `tools.Policy`.
- **Next to other MCP servers.** A client can run moodlemcp together with
  other servers in the same session, so the assistant can combine them:
  for example, take the deadlines from `moodle_due` into a calendar
  server, or put a summary of a lecture script into a notes server.
- **Sharing the token.** A second Moodle-aware server or script on the
  same computer can read the same token: the token file (`chmod 600`; the
  token on the first line, the site on the second) or the keyring entry (service `moodlemcp`, the site's base address as
  `site` on Linux and the BSDs, as the account on macOS). It should keep
  its own allowlist of Moodle functions instead of relying on
  moodlemcp's, since the token grants everything the account may do.
- **Sharing the data folder.** With `--data-dir`, course files land in
  plain folders (`downloads/<course>/<section>/...`) next to a manifest
  (`.moodlemcp-download.json`). A notes, search or calendar server that
  reads the same folder can work on the files without asking Moodle
  again.

## License

Copyright 2026 Alexander Butenschön. Licensed under the Apache License
2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
