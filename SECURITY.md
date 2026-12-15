# Security policy

## Reporting a vulnerability

Please report security problems privately, not in a public issue. Use
GitHub's private vulnerability reporting:
<https://github.com/isg0/moodlemcp/security/advisories/new>.

Please include:
- the version (`moodlemcp version` or the commit);
- how to reproduce it;
- what an attacker gains.

Never include real tokens, passwords or other people's Moodle data. A
synthetic example is enough.

You will get an answer as soon as possible. Once a fix is released, the
advisory is published, crediting you if you want.

## Supported versions

moodlemcp is a work in progress. Only the latest release and `main` get
security fixes.

## Scope

**In scope:** moodlemcp itself, including:
- token handling and redaction, including where `moodlemcp login` and
  `moodlemcp token` store the token (the system keyring through
  `secret-tool` or `security`, or a token file of mode 600, by default
  `token` in the `moodlemcp` folder of your user config directory, whose
  token goes only to the site it names);
- the link handoff of `moodlemcp login --browser`: the socket lies in a
  directory only you can open (mode 0700; on Windows an access list of
  you, SYSTEM and the administrators, checked before each use). The
  desktop starts the handler (`moodlemcp handle-url`) with the app link,
  which holds the token, on its command line, so for the moment it runs
  other users of the machine who can see its process list
  (`/proc/<pid>/cmdline`) could read it. On a shared machine run
  `moodlemcp login --unregister` once and then
  `moodlemcp login --browser --paste`, which registers no handler, and
  paste the link at the prompt (`--no-open` does not change this);
- the SSRF-safe HTTP client (`netguard`);
- the function allowlists, the generic call's own-user-id check and the
  write confirmation (including a shared `ConfirmStore`);
- HTTP mode (bearer token, loopback bind, `Host` header check);
- the plugin launcher and its release checks (downloads from GitHub
  Releases over https only, digests, the optional minisign signature, and
  a private fork's `MOODLEMCP_GITHUB_TOKEN` going only to the GitHub API);
- the file reader (`moodle_read_file`, the `doctext` package): fetching
  only the course's own files, and its limits against damaged files and
  compression bombs;
- the scope of `moodle_notifications` (the user's own only, not offered
  under a course limit) and of `moodle_search`;
- the safety rules of the prompts: the read and name checks before a
  LaTeX compile and the rule that executed checks run only the model's own code.
- `moodle_download` and `moodlemcp download`: writing only below the data
  folder (`--data-dir`) or a folder the user approved in the client
  (`to`, through MCP elicitation or the confirm token, bound to that
  folder, session and token, held in memory only), through `os.Root`,
  refusing every symbolic link in it and on the way to an approved
  folder, and refusing the file system's root, the home folder or one
  above it and system folders; never overwriting a file the user changed,
  fetching only the course's own files, its limits, and that it is
  offered over stdio only and never in HTTP mode.
- the course graph (`moodle_graph_*`, `moodlemcp graph`): the SQLite file
  and its exports only below the data folder, refusing symbolic links,
  never overwriting an export file the user changed, storing no file
  text, forum posts or other people's names, the agent's writes reaching
  only the local file, and that it is offered over stdio only.

**Out of scope:** problems in Moodle itself, or in your institution's Moodle
site. Report those to the Moodle project (<https://moodle.org/security>) or
to your institution.
