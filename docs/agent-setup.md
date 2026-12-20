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
- When a step fails, quote the message and look it up in
  [Troubleshooting](troubleshooting.md#for-agents-find-the-cause-before-you-fix)
  before you change anything. Don't guess a cause, and if a sandbox or a
  read-only folder blocks a step, hand the command to the user.

## 1. Install

**Claude Code:** run

```sh
claude plugin marketplace add isg0/moodlemcp
claude plugin install moodlemcp@moodlemcp
```

The plugin needs no binary. Tell the user to enter only `<site>` as the
site address in the plugin's settings (`/plugin`, Installed, moodlemcp,
Configure options) and to leave both token fields empty.

**Codex, GitHub Copilot CLI or Gemini CLI:** install moodlemcp as a
plugin; it needs no binary either:

```sh
# Codex
codex plugin marketplace add isg0/moodlemcp
codex plugin add moodlemcp@moodlemcp
# GitHub Copilot CLI
copilot plugin marketplace add isg0/moodlemcp
copilot plugin install moodlemcp@moodlemcp
# Gemini CLI: tell the user it asks for the site; the token fields stay empty
gemini extensions install https://github.com/isg0/moodlemcp
```

Codex and Copilot plugins have no settings: the site is given at the
sign-in (step 2).

**Any other agent:**

1. Download the binary for the user's system and CPU,
   `moodlemcp-<linux|darwin|windows>-<amd64|arm64>[.exe]`, and
   `SHA256SUMS` from the latest release at
   <https://github.com/isg0/moodlemcp/releases>.
2. Check the binary against `SHA256SUMS`.
3. Put it as `moodlemcp` into a folder on the user's PATH: `~/.local/bin`,
   or `%LOCALAPPDATA%\Programs\moodlemcp` on Windows.
4. Register it with this agent's own command as an MCP server named
   `moodle` that runs the binary with no arguments and `MOODLE_URL` set to
   `<site>`. Use the line for this agent, with the binary's full path:

   ```sh
   # Codex
   codex mcp add moodle --env MOODLE_URL=<site> -- <path>
   # Gemini CLI
   gemini mcp add -s user -e MOODLE_URL=<site> moodle <path>
   # GitHub Copilot CLI
   copilot mcp add moodle --env MOODLE_URL=<site> -- <path>
   # OpenCode
   opencode mcp add moodle --global --env MOODLE_URL=<site> -- <path>
   # Claude Code without the plugin
   claude mcp add moodle --scope user --env MOODLE_URL=<site> -- <path>
   # VS Code (Copilot Chat); Cursor takes the same with cursor --add-mcp
   code --add-mcp '{"name":"moodle","command":"<path>","env":{"MOODLE_URL":"<site>"}}'
   ```

   Claude Desktop has no command: add the entry to
   `claude_desktop_config.json` as the README's
   [Claude Desktop](../README.md#claude-desktop) section shows.

## 2. Sign in

Tell the user to restart the agent or reload its MCP servers, then to ask
"log me in to Moodle at <site>". The `moodle_login` tool takes the site
when none is set, opens Moodle's sign-in page in their browser, single
sign-on included, and stores the token and the site.

If it answers `use_terminal`, it says why and names a command: ask the
user to run that command in their own terminal. With the Claude Code
plugin, the binary is the plugin's own:
`~/.claude/plugins/data/moodlemcp-moodlemcp/bin/release-<version>/moodlemcp-<system>-<cpu>`;
with the other plugins it is under that agent's plugin data folder, or
download it as above.

## 3. Try it

Ask "what is due this week?".
