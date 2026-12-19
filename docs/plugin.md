# The plugins in detail

Installing the plugin and its settings: see the
[README](../README.md#install-as-a-claude-code-plugin). This page covers
how the plugin finds the moodlemcp binary. Launcher messages and fixes:
[Troubleshooting](troubleshooting.md#plugin-launcher).

## Other agents

The repository is also a plugin for Codex and GitHub Copilot CLI (the
Agent Plugins format: `plugin.json` and `mcp.json` at its root, listed by
`.claude-plugin/marketplace.json`, which both read) and a Gemini CLI
extension (`gemini-extension.json`). All three run the same launcher, so
the binary comes from the same place as for Claude Code (below); Codex
and Copilot give it a data folder of their own (`PLUGIN_DATA`).

| Agent | Install | Settings |
| --- | --- | --- |
| Codex | `codex plugin marketplace add isg0/moodlemcp`, then `codex plugin add moodlemcp@moodlemcp` | none |
| GitHub Copilot CLI | `copilot plugin marketplace add isg0/moodlemcp`, then `copilot plugin install moodlemcp@moodlemcp` | none |
| Gemini CLI | `gemini extensions install https://github.com/isg0/moodlemcp` | site, token, data folder; asked at install, all optional; change them with `gemini extensions config moodlemcp` |

Codex and Copilot plugins cannot ask for settings and do not pass your
shell's variables to the server. So the server starts without a site
there, and `moodle_login` takes it: ask "log me in to Moodle at
https://moodle.example.org". The site is saved in moodlemcp's config file,
like the token, and later runs need nothing. Writes stay off; to allow
them, or to set a data folder, use moodlemcp's config file
([Configuration](../README.md#configuration)). A `moodlemcp login` or
config file from before works in every agent at once.

## Where the binary comes from

The plugin's command is `scripts/launch.sh`. It writes nothing to stdout
(the MCP channel) and never sees your Moodle token as an argument. It uses
the first of:

1. `MOODLEMCP_BIN`, a binary you name yourself.
2. A prebuilt binary for your OS and CPU in the plugin's `dist/`, checked
   against `dist/SHA256SUMS`. The launcher refuses one that does not
   match. It uses the binary only when its `version` is the wanted one:
   the version of step 3, also in the `vX.Y.Z` form of a tag build. A
   leftover build of another version is passed over with a note on
   stderr. So is every `dist/` binary when `MOODLEMCP_VERSION=source` or
   no version is named.
3. A released binary from the project's
   [GitHub Releases](https://github.com/isg0/moodlemcp/releases), at
   `https://github.com/isg0/moodlemcp/releases/download/v<version>/<file>`.
   Only https is used, also across GitHub's redirect to its download host.
   The version is `MOODLEMCP_VERSION` if set, else the plugin's own version
   (`version` in `.claude-plugin/plugin.json`, now `1.0.5`), so the plugin
   needs no Go. The download is checked against the release's `SHA256SUMS`
   and cached in the plugin's data directory together with that digest.
   The cached binary is checked again before every start.
4. Otherwise a build from the plugin's own source with your Go toolchain
   (Go 1.27.4 or later), cached under a digest of the source, so it builds
   once per version. `MOODLEMCP_VERSION=source` skips the download and
   always takes this path.

A version without a release (a pre-release, or no network) makes the
download fail; the launcher says so on stderr and builds from source.

## Download settings

| Setting | Meaning |
| --- | --- |
| `MOODLEMCP_VERSION` | A release such as `1.2.3` (digits and dots, an optional `-suffix`), or `source`. Anything else is refused |
| `MOODLEMCP_GITHUB_REPO` | A fork to download from, as `owner/name` (default `isg0/moodlemcp`). Anything else is refused |
| `MOODLEMCP_GITHUB_TOKEN` | For a private fork. See below |
| `MOODLEMCP_GITHUB_URL`, `MOODLEMCP_GITHUB_API_URL` | GitHub's web and API addresses, for GitHub Enterprise (default `https://github.com`, `https://api.github.com`). Both must start with `https://` |

`MOODLEMCP_GITHUB_TOKEN` is sent only:

- for the fork in `MOODLEMCP_GITHUB_REPO`, never for the default
  repository;
- to the GitHub API (`MOODLEMCP_GITHUB_API_URL`), its release and asset
  endpoints, with `Accept: application/octet-stream`;
- never across a redirect: the signed download address GitHub redirects to
  is fetched without it.

A generic `GITHUB_TOKEN` is not used.

## Signed releases

The plugin holds the project's public key in `scripts/minisign.pub`. It
is an SLH-DSA key, a post-quantum signature that minisign reads from 2.0
on. When such a minisign is installed, the launcher also downloads
`SHA256SUMS.minisig` and refuses a release whose `SHA256SUMS` has no
valid signature from that key. Without minisign, or with an older one,
it says why on stderr and checks the digests only, so the plugin
installs without extra tools.

The signature's trusted comment must name the release it downloads
(`moodlemcp 1.2.3 SHA256SUMS`), so an older signed `SHA256SUMS` cannot
stand in for a newer release.

CI signs every release with `scripts/sign.sh` and fails the release
without the key (see [CONTRIBUTING.md](../CONTRIBUTING.md#releases)).

## Windows

On Windows the plugin needs `sh`, which Git for Windows provides. Clients
that start PowerShell instead can use `scripts/launch.ps1`, which follows
the same order.

The tests run `launch.ps1` under PowerShell 7 on Linux with the cases of
`launch.sh`, a stdio round trip included. It is not tested on Windows
itself yet (Windows paths, the execution policy, Windows PowerShell 5.1).

## Running `check` through the launcher

The launcher finds or builds the binary as it does for the server. The
plugin root is the folder Claude Code installed the plugin into, under
`~/.claude/plugins/`:

```sh
MOODLE_URL=https://moodle.example.org MOODLE_TOKEN_FILE=~/.config/moodlemcp/token \
  sh <plugin root>/scripts/launch.sh check
```
