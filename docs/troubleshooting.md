# Troubleshooting

Every message moodlemcp shows, and what to do about it. The
[README](../README.md#troubleshooting) lists the most common ones.

## For agents: find the cause before you fix

Rules for an AI agent that sets up or repairs moodlemcp for a user:

- **Quote the message, then look it up here.** moodlemcp's messages say
  what failed and why. Search this page for the message text and do what
  its row says. Don't invent a cause the message doesn't give.
- **Check before you change.** First find out which moodlemcp runs and
  which settings reached it (the checks below). Most "it doesn't work"
  reports come from an old version, a setting that never arrived, or a
  second server with the same name.
- **Never ask for or read secrets.** Don't ask the user for their
  password, their token or the `moodlemcp://` link. Don't print token
  files, keyring entries or environment variables with their values.
  The site's address is no secret; asking for it is fine.
- **Ask before you delete or rewrite.** Config files, token files, link
  handlers and other MCP entries belong to the user. Name the file and
  the change, and wait for a yes.
- **If the environment blocks a step, hand it to the user.** When a
  sandbox, a container or a read-only folder stops a step, don't work
  around it with another tool. Tell the user the command and where to run
  it (their own terminal).

### Checks

| Question | How to answer it |
| --- | --- |
| Does the client start moodlemcp? | The client's MCP list: `/mcp` in Claude Code, `claude mcp list`, `codex mcp list`, `copilot mcp list`, `gemini mcp list` |
| Is it the plugin or a server added by hand? | The same list: the command column shows `launch.sh` (plugin) or the binary's path (added by hand). `copilot mcp get moodle` also names the source plugin |
| Which version runs? | The `serverInfo.version` in the MCP handshake; `moodlemcp version`; with a plugin, the binary's folder in the plugin data folder is named `release-<version>`, or `src-…` for a source build |
| Do the site and token work? | `moodlemcp check` with the same settings (with a plugin: `sh <plugin root>/scripts/launch.sh check`). It reads the same settings as the server and tests both |
| Which settings reached the server? | The start log on stderr: "no Moodle site yet" means the server has no site. With a plugin, startup errors name the plugin setting a wrong value came from |

### Symptoms

| Symptom | Likely cause | What to do |
| --- | --- | --- |
| No Moodle tools at all | The client did not start the server, or the launcher failed | Check the client's MCP list and the launcher's messages under [Plugin launcher](#plugin-launcher) |
| The tools behave like an older version | Two servers named `moodle` (one added by hand, one from a plugin), and the client shows one; or the plugin was not updated | Compare the command column in the MCP list. Ask the user before removing the hand-added entry (`<client> mcp remove moodle`). Update a plugin through the client's plugin manager (Claude Code: `/plugin marketplace update`, then `/reload-plugins`) |
| Only `moodle_login` works; the other tools say there is no token | No token stored for this site, or it expired | Call `moodle_login`. The other tools work right after the sign-in; no restart needed |
| `moodle_login` answers `needs_site` | The server has no site: the user set none, or the client passed no settings (Codex and Copilot plugins have none) | Ask the user for their Moodle's address and call `moodle_login` with it as `site` |
| The user set the site in the plugin settings, yet the server has none | The setting did not reach the running server, for example because it was saved after the server started | Reload the plugins or restart the client, then check again. If it stays empty, have the user open the plugin settings again and save them. Once a start reached the site, or a sign-in worked, moodlemcp keeps it and no longer needs the setting (unless the token comes from `MOODLE_TOKEN` or a token file without a `site` line: then the site must be set too). Plugins never pass the user's shell variables such as `MOODLE_URL` |
| `moodle_login` answers `use_terminal` with "read-only, or not yours" | The server cannot write the `moodlemcp://` link handler into the applications folder (Linux): the agent runs in a sandbox or container, or the folder belongs to another user | Give the user the `command` from the answer to run in their own terminal, outside the sandbox. A handler registered there is used later by every moodlemcp on that computer |
| `moodle_login` answers `use_terminal` with "macOS, or no graphical session" | No link handler is possible here: macOS, or a server or SSH session without a desktop | The user runs the `command` in a terminal and pastes the link from Moodle's page at its prompt |
| `moodle_login` stays `waiting` | The user hasn't signed in, or the browser did not open the link | Ask whether they signed in and allowed the browser to open the moodlemcp link. If no browser opened, give them the `address` from the answer |
| `moodle_login` answers `failed` with "This server is set up for …" | The site named differs from the server's site | Use the server's site, or have the user change the site setting and restart the server |
| `moodle_login` answers `failed` with "… the token file … holds the token of another Moodle site …" | The keyring cannot be used, and the default token file belongs to another site, which a sign-in would overwrite | Give this site an account of its own ([Several logins](login.md#several-logins-other-sites-and-other-accounts)), or have the user sign in from their terminal |
| The launcher builds from source | The version isn't released yet, or there is no network | Normal for an unreleased version; it needs Go. Otherwise check the network |
| Two servers for two logins show the same account's data, or one sign-in replaces the other's | Both run without an account name, so they share the config file, token file and keyring entry | Give each further server its own account (`MOODLEMCP_ACCOUNT`), then sign in on each ([Several logins](login.md#several-logins-other-sites-and-other-accounts)) |
| The user asks for "the tutor account" or another login | Several moodlemcp servers run | Use the server whose instructions and `moodle_login` answers name that account; ask the user when unclear |
| A build stops with "no space left on device" | The Go build cache filled the disk | Ask the user to free space; `go clean -cache` removes the build cache |

## Where the messages are

moodlemcp and its launcher write their messages to stderr (stdout is the
MCP channel).

- In Claude Code, `/mcp` shows whether `plugin:moodlemcp:moodle` runs and
  its details. Start `claude --debug` to see the server's stderr.
- Standalone, run `moodlemcp check` with the same settings (with the
  plugin: `sh <plugin root>/scripts/launch.sh check`, see
  [the plugin page](plugin.md#running-check-through-the-launcher)). It
  shows the same startup errors and tests the site and the token.
- When moodlemcp runs from the plugin and the value came from a plugin
  setting, startup errors name that setting in parentheses, such as
  "(plugin: the Moodle site URL setting)".

## Starting up

| Message | Fix |
| --- | --- |
| `no Moodle site: pass --site, set MOODLE_URL or put "site" in the config file` | Set the site URL. `serve` over stdio starts without one (below) |
| `the account name … may hold only lowercase letters, digits, - and _ (at most 32, starting with a letter or digit)` / `the account name … is a name Windows reserves for a device: pick another` | Fix `--account`, `MOODLEMCP_ACCOUNT` or the plugin's Account setting |
| `no Moodle site: … (the token from … does not say which site it is for, so it is not sent to the site used last; set MOODLE_URL next to it)` / `the last site is not used` | Set `MOODLE_URL` (or `"site"` in the config file) for the client that brings this token. moodlemcp does not send it to a site another client used ([The site is saved too](login.md#the-site-and-the-data-folder-are-saved-too)) |
| `the token file … is for the config file's site; its token is never sent to another one` | The config file's `tokenFile` goes with its `site`. For another site store a token of its own (`moodlemcp login --account NAME --site …`), or name the site on the token file's second line (`site https://…`) if it is for that one |
| `the site is not saved (the config file's "site" names another one, which moodlemcp never changes)` | Only a note: the token is stored. To use this site without naming it, change `"site"` in the config file |
| `saved settings in the config file for starts whose settings arrive empty` / `the settings are not saved in the config file` / `saved the site for starts whose settings arrive empty` / `the site is not saved for later starts` | Only a note: the data folder or the site was kept for later starts, or could not be (the reason follows); the server runs either way |
| `no Moodle site yet: moodle_login takes the address and signs in` | Only a note: the server runs, and `moodle_login` asks for the site ([Signing in from the chat](#signing-in-from-the-chat)) |
| `no Moodle token: run "moodlemcp login" or "moodlemcp token set", or set MOODLE_TOKEN, or MOODLE_TOKEN_FILE / --token-file / "tokenFile" to a file that holds it` | Store a token, or enter the token or a token file ([Signing in](login.md)). When the keyring failed or the default token file was skipped, the reason follows in parentheses (the default token file rows below, the keyring rows under [Login and token commands](#login-and-token-commands)) |
| `the Moodle token looks wrong (empty, too short, too long or with spaces)` | Copy the key again, without spaces or line breaks inside |
| `the token file … is readable by other users (mode …); run: chmod 600 …` | Run the `chmod` it names |
| `the token file … belongs to another user; keep the token in a file of your own` | Create the file as yourself |
| `the token file … does not exist` | Check the path, or create the file ([Writing a token file yourself](login.md#writing-a-token-file-yourself)) |
| `cannot read the token file …` / `the token file … is not a regular file` | Check the permissions and the path; it must be a plain file (a pipe or device is refused without being opened) |
| `the default token file … names no Moodle site (an older moodlemcp wrote it), so it is skipped; run "moodlemcp token set --store file" for this site` | Store the token once more: `moodlemcp token set --store file --site <your site>` ([a token file is bound to its site](login.md#a-token-file-is-bound-to-its-site)) |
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

## Reaching Moodle

These apply to `check` and every tool.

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

## Tool arguments

The assistant usually corrects these itself.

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

## Reading files, searching, forums and notifications

The file reader's own texts are in
[reading-files.md](reading-files.md#when-something-goes-wrong).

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

## Prompts and resources

| Message | Fix |
| --- | --- |
| `a prompt argument is too long (at most 200 characters; notes at most 16000)` / `a prompt argument holds a control character` | Shorten the argument; only `notes`, `task`, `attempt` and `solution` may hold line breaks |
| `mode must be hints or full` / `format must be none, latex or typst` / `kind must be practice, exam or tutorial` / `count must be a whole number from 1 to 30` / `solutions must be yes, no or separate` / `solutionStyle must be worked or compact` | Pick one of the values named |
| `since must be a date (YYYY-MM-DD)` | `forum_digest` takes `since` as a date only, such as `2026-12-01` |
| `resource not found` | Only the four `moodlemcp://templates/…` addresses exist |

## Login and token commands

These messages of `moodlemcp login` and `moodlemcp token` start with
`moodlemcp:`.


| Message | Fix |
| --- | --- |
| `Moodle refused the user name or password. If your Moodle signs you in through another page (single sign-on …), a password login cannot work here: run "moodlemcp login --browser" …` | Check the user name and password; with single sign-on (Shibboleth, SAML, Microsoft), run `moodlemcp login --browser` ([In the browser](login.md#in-the-browser)), or take the key from Moodle's Security keys page and run `moodlemcp token set`; without a Security keys page, ask the site's Moodle administrators for a token |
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

## Signing in from the chat

`moodle_login` answers with a `status` and a `message`.

| Status and message | Fix |
| --- | --- |
| `waiting`: `Opened Moodle's sign-in page in the browser: …` | The user signs in and allows the browser to open the moodlemcp link; then call `moodle_login` again for the result |
| `waiting`: `Could not open a browser: …` | Give the user the `address` from the answer to open |
| `needs_site`: `No Moodle site is set: …` | Ask the user for their Moodle's address and call again with it as `site` |
| `failed`: `That is not a Moodle address moodlemcp can use: …` | Ask for the address as the browser shows it on the Moodle home page |
| `failed`: `This server is set up for …, not …` | One server serves one site; change the site setting (or `MOODLE_URL`) and restart it |
| `use_terminal`: `… cannot write the link handler into the applications directory (read-only, or not yours) …` | The applications folder can't be written, as in a sandbox. The user runs the `command` in their own terminal |
| `use_terminal`: `… this system has no moodlemcp:// link handler (macOS, or no graphical session) …` | The user runs the `command` in a terminal and pastes the link at its prompt |
| `use_terminal`: `… Could not register moodlemcp:// links (…) …` | The reason in parentheses names what was missing (for example `xdg-mime`); see the row of the same message under [Login and token commands](#login-and-token-commands) |

## HTTP mode

The client sees the status and the text.

| Message | Fix |
| --- | --- |
| `missing or invalid bearer token` (401) | Send `Authorization: Bearer <MOODLEMCP_HTTP_TOKEN>` |
| `send credentials in the Authorization header, never in the URL` (401) | Take the token out of the URL |
| `this server does not answer to that host name; start moodlemcp with --allowed-host <name> …` (403) | Connect by the bind address or `localhost`, or add the proxy's name with `--allowed-host` |

## Plugin launcher

Its messages start with `moodlemcp launcher:`.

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
