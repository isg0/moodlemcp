# Setting up moodlemcp: instructions for a coding agent

You are a coding agent (Claude Code, Codex, Cursor or another) setting up
moodlemcp, an MCP server for the user's own Moodle, for the agent and the
system you run in now. The user gave you their Moodle's address; call it
`<site>` below. Do every step yourself and stop only for the sign-in.

## Rules

- Never ask the user for their Moodle password, their token or the
  sign-in link in the chat, and never read moodlemcp's token file or the
  keyring.
- Leave write tools off unless the user asks for them.

## 1. Install

**Claude Code:** run

```sh
claude plugin marketplace add isg0/moodlemcp
claude plugin install moodlemcp@moodlemcp
```

The plugin needs no binary. Tell the user to enter only `<site>` as the
site address in the plugin's settings (`/plugin`, Installed, moodlemcp,
Configure options) and to leave both token fields empty.

**Any other agent:**

1. Download the binary for the user's system and CPU,
   `moodlemcp-<linux|darwin|windows>-<amd64|arm64>[.exe]`, and
   `SHA256SUMS` from the latest release at
   <https://github.com/isg0/moodlemcp/releases>.
2. Check the binary against `SHA256SUMS`.
3. Put it as `moodlemcp` into a folder on the user's PATH: `~/.local/bin`,
   or `%LOCALAPPDATA%\Programs\moodlemcp` on Windows.
4. Register it with this agent as an MCP server named `moodle` that runs
   the binary with no arguments and the environment variable `MOODLE_URL`
   set to `<site>`. Codex: `codex mcp add moodle --env MOODLE_URL=<site> --
   <path>`. Other clients: the README's
   [Other MCP clients](../README.md#other-mcp-clients).

## 2. Sign in

Tell the user to restart the agent or reload its MCP servers, then to ask
"log me in to Moodle". The `moodle_login` tool opens Moodle's sign-in page
in their browser, single sign-on included, and stores the token and the
site.

If it answers `use_terminal`, it says why and names a command: ask the
user to run that command in their own terminal. With the Claude Code
plugin, the binary is the plugin's own:
`~/.claude/plugins/data/moodlemcp-moodlemcp/bin/release-<version>/moodlemcp-<system>-<cpu>`.

## 3. Try it

Ask "what is due this week?".
