# Security model in detail

The [README](../README.md#security-model) has the short version. This page
has the details. To report a security problem, see
[SECURITY.md](../SECURITY.md).

## The token

The token is full Moodle access: whoever has it can act as you.

- moodlemcp never logs or prints it.
- It removes the token from every answer: `token=` and `wstoken=`
  parameters, `tokenpluginfile.php` links, credential fields such as
  `privatetoken` or `userprivateaccesskey`, and `token=...`-style
  credentials in plain text.

## Meeting passcodes

Every answer removes meeting passcodes by default: link parameters such as
`pwd`, `passwd`, `pw` and `passcode`, `pwd=...` in text, and a value after
a label such as "Passcode:", "Kenncode:" or "Passwort:". Anyone with a
link and its passcode can join the meeting, and the answer goes to your AI
provider. `moodle_course_resources` and `moodle_recordings` take
`includePasscode: true` for an explicit request; only those answers keep
the passcodes, and tokens still go.
- The config file may not hold it.
- It comes from a flag, the environment, a token file you name, the
  system keyring (through `secret-tool` or `security`, on stdin, never as
  an argument) or the default token file, whose token goes only to the
  site it names. `check`, `token status` and `moodle_list_functions` name
  the source, never the value. See [login.md](login.md).
- The plugin launchers run their helpers (curl, minisign, the Go build,
  the version check of a bundled binary) without `MOODLE_TOKEN`,
  `MOODLEMCP_HTTP_TOKEN` and `MOODLEMCP_GITHUB_TOKEN`; only the server
  gets them. `stty`, which hides your typing, comes from `/bin` or
  `/usr/bin` only and runs without them too.

## E-mail addresses

People's e-mail addresses stay out of answers, while addresses that only
serve as examples stay in the text:

- **Fields.** The address fields of people (users, authors, participants,
  teachers) are always removed, in the curated tools and in
  `moodle_call_readonly`.
- **Free text** (course and activity descriptions, pages, labels, forum
  posts, `moodle_call_readonly` answers): an address is removed only when
  it equals, case aside, an address the server saw in such a field for
  that course: the answer's own person fields, or the course's
  participant list (`core_enrol_get_enrolled_users`, read once per course
  while the server runs, and only when the text holds an address). There
  is no matching by name or local part, no domain rule and no list of
  providers: `alice@mail.com`, `bob@flow.org` or `bob@hu-berlin.de` used
  in an exercise or a lecture stay, and so does an address a lecturer
  uses as an example when it is not a participant's.
- **When in doubt it stays.** If the participant list cannot be read, the
  text keeps its addresses and the answer says so in `emailNote`.
- **File contents are never changed** (`moodle_read_file`, Markdown
  sidecars, downloads).
- **On request.** `moodle_course_participants` with
  `includeContacts: true` answers each participant's address as Moodle
  shows it, for "how do I reach my tutor"; that answer keeps them.

## Writes

**Read-only by default.** The write tools exist only when you allow writes
(`--allow-write`, `MOODLEMCP_ALLOW_WRITE` or the plugin setting). The
client's read path itself refuses every function on the write allowlist
or with a write verb in its name, so a read tool cannot write even by
mistake.

**Every write asks for confirmation.** The first call returns a preview of
exactly what would be sent and sends nothing.

- On protocol 2026-07-28 with a client that can ask the user, the server
  asks through the client (`input_required`).
- Otherwise it returns a one-time confirm token, valid 10 minutes and only
  for the same arguments and the same preview, and the assistant must call
  again with it.
- If Moodle's data changed so that the preview would differ, the
  confirmation is refused and a new preview is needed.
- A confirmation is bound to your token too, so on a shared host one user
  can never confirm another's write.
- Write tools are marked `destructiveHint`, so clients ask before each
  call too.

**Files leave only from the data folder.** `moodle_save_submission_files`
reads files inside `--data-dir` and nowhere else, never hidden files and
never through a symbolic link. The preview names each file with its size
and SHA-256; one that changed since is not saved. The files go into a
draft area only you can see before the submission is saved.

**Write results show Moodle's answer.** A write answers `sent: true` and
`accepted: false` with Moodle's warning codes (`moodleWarnings`) when
Moodle answered with warnings or `status: false`. When the request left
but no readable answer came back (a timeout, a cut answer), it says "the
write may have been applied; check Moodle before trying again".

**Confirmations are single-use.** Pending confirmations live in a
`tools.ConfirmStore`, in memory by default. A host that runs several
replicas must give them one shared store and one `ConfirmKey`, or a
confirmation used on one replica would verify once more on another.

## Allowlists

The generic call (`moodle_call_readonly`) only runs functions on a
read-only allowlist. It refuses anything that writes, sends messages, logs
in or reads other people's data.

- It refuses any user id argument (`userid`, `userids[...]`, any case)
  other than your own, and 0, empty or null ones, which Moodle reads as
  every user.
- The grade report functions (`gradereport_user_get_grade_items`,
  `gradereport_user_get_grades_table`) get your own id when none is given.
- It strips e-mail address fields (such as `email`) and, inside a text,
  the addresses of the course's people (see [E-mail
  addresses](#e-mail-addresses)), profile picture links and other
  people's user ids from its answers. Names stay, as Moodle shows them to
  you.
- The `core_user_` functions (profiles and roles, including
  `core_user_get_course_user_profiles`) stay off the generic call; only
  the overview and my courses read your own role.
  `moodle_describe_function` (and `moodle_list_functions` with a filter
  or `detail: "full"`, where the site offers it) gives the reason: "other people's profiles and roles;
  moodle_overview and moodle_my_courses show the user's own role per
  course".

Writes go through a separate, short write allowlist and never through the
generic call.

**Each tool is limited to its functions.** Every tool's Moodle session
allows only the functions the tool declares (plus the site info); anything
else is refused before it is sent. Only the generic call is not limited
this way; the read-only allowlist bounds it.

**Arguments are checked.** Every call's arguments are checked against the
tool's input schema before anything is sent. The error names the field,
never its value.

## Course files

`moodle_read_file` fetches only a file link of the site itself (Moodle's
file scripts, same host, below the site's path) whose file belongs to the
course you name.

- It fetches from `webservice/pluginfile.php` with the token in the POST
  body, never in the address. A token or key in the link is dropped.
- At most 10 MB are read, and 5 MB sent as a file or image.
- A file linked from the course's contents must stay in the course: one
  of its activities or one of its own sections.
- Files are read in memory with bounded readers (archive, PDF and
  decompression limits, one text budget, fuzz-tested) and never written
  to disk. A small in-memory cache keeps a few extracted texts for ten
  minutes and a file's course check for a minute, keyed by a keyed hash
  of the site, the connection and the user's token, so it never answers
  another user or site; it is gone when the server stops.
- The file reads of one server (`moodle_read_file`, and `moodle_search`
  with `includeFiles`) share a memory budget: 64 MB by default,
  `tools.Options.FileReadBytes` for a host.
- A picture is scaled down only when it takes at most 200 MB decoded
  (`doctext.MaxDecodedBytes`). One server scales one picture at a time; a
  second waits within its time limit.
- A file sent as it is goes as image content only when its bytes are a
  PNG, JPEG, GIF or WebP image. An SVG, an HTML page and every other file
  go as an embedded resource of type `application/octet-stream` (a PDF as
  `application/pdf`), whatever type Moodle named.

More: [reading-files.md](reading-files.md).

## Notifications

`moodle_notifications` asks Moodle only for your own notifications.
Moodle's function only reads, so nothing is marked read. The tool is not
offered under a course limit, nor to a host policy that does not opt in to
reads across every course (`UnscopedPolicy`), because notifications span
every course.

## Prompts and templates

The prompts name no write tool, and the template resources are static
text. Compiling a document happens in your client, never in the server,
after the read and name checks for LaTeX
([prompts.md](prompts.md#typst-is-the-default-document-format)).

## Tool filters

`--tools`, `--deny-tools` and a host's `ToolFilterPolicy` decide which
tools are offered. The same Moodle data may be reachable through another
tool (the generic call, the search). `--courses` or a host's course policy
limits the data
([Configuration](../README.md#configuration)).

## Network

- Only public addresses over HTTPS by default, no redirects, no proxy,
  and size and time limits on every request (SSRF protection).
- `HTTPS_PROXY` and the like are ignored. moodlemcp needs a direct
  connection to the site, so on a network that only lets a proxy out it
  cannot reach Moodle. There is no proxy setting.

**HTTP mode stays local.** It needs a bearer token of at least 32
characters, binds only to loopback unless `--allow-remote` is given, and
checks the `Host` header against DNS rebinding.

## What is stored on your disk

No answer is stored unless you name a data folder or approve a folder: every
answer is read live from Moodle. Only these write answers or files:

- `moodle_download`: the files you asked for and their manifest, into the
  data folder or a folder you approved;
- the graph tools: `graph/moodle.db` and its exports, into the data
  folder.

Next to the config file moodlemcp keeps your settings, the last site
([login.md](login.md#the-site-and-the-data-folder-are-saved-too)) and
`config.drift.json`: the site's address, its Moodle versions, and names,
types and counts of the fields it sent, to notice what an update changes
([moodle-versions.md](moodle-versions.md#when-the-site-is-updated)). It
holds nothing an answer said.

What the assistant receives does reach your AI provider and your client's
chat history; see [responsible-use.md](responsible-use.md).

**Downloads only into folders you allow.** `moodle_download` exists only
over stdio. It writes below the data folder (`--data-dir`) or a folder you
approved in your client for this session, through `os.Root`, and refuses
every symbolic link in it. It never overwrites a file you changed and
fetches only the course's own files (from `webservice/pluginfile.php`,
the token in the POST body). Links to other sites are listed, never
fetched. The text it writes beside PDF, pptx and docx files (`<file>.md`)
follows the same rules, and never replaces a file moodlemcp did not
write.

**The course graph stays local.** The graph tools exist only with a data
folder and only over stdio. The file holds structure, names, headings,
dates and short exam-rule sentences, never a file's text, forum posts or
other people's names. A sync from Moodle runs only when asked, and nothing
in Moodle changes.

## Teacher tools

Teacher tools never widen access. They rely on Moodle's own capability
checks, hand out counts or full names only (no ids, e-mail addresses or
profiles), and a host can switch the whole `teach` group off. Your role
per course is read from your own profile only, never anybody else's.
