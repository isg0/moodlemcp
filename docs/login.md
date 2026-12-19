# Signing in and storing the token

moodlemcp uses the token of the Moodle mobile web service, the one the
Moodle app uses. The token is **full access to your Moodle account** for as
long as it is valid. Treat it like your password. You can reset it on the
Security keys page in Moodle.

There are three ways to get it: [with your password](#with-your-password),
[in the browser](#in-the-browser) for sites with single sign-on, and
[from Moodle's Security keys page](#from-moodles-security-keys-page).
Error messages and fixes:
[Troubleshooting](troubleshooting.md#login-and-token-commands).

## With your password

For sites where you log in on Moodle's own login page:

```sh
moodlemcp login --site https://moodle.example.org
```

It asks for your user name and password. The password is not shown as you
type and is never stored. moodlemcp then asks Moodle's `login/token.php`
for a token of the `moodle_mobile_app` service, the way the Moodle app
does, and stores the token. It prints where the token went, never the
token.

If your Moodle signs you in through another page (single sign-on:
Shibboleth, SAML, Microsoft), a password login cannot work. Use the
browser login below.

Both logins first ask the site for its public configuration (the Moodle
app's `tool_mobile_get_public_config`, without a token). This has three
effects:

- A site that wants the app to sign in through the browser is named before
  the password is asked.
- A site that does not let the app in is named before anything else.
- The browser link is checked against the address Moodle itself uses.

## In the browser

For sites with single sign-on, and also when you have no Security keys
page:

```sh
moodlemcp login --browser --site https://moodle.example.org
```

This is the sign-in the Moodle app uses on such sites
(`admin/tool/mobile/launch.php`). moodlemcp opens an address on your site
in your default browser and prints it too. With `--no-open` it only prints
the address; open it yourself, for example over SSH where no browser
opens. Sign in there as usual. Moodle then opens a link that launches the
app. The link holds the token (and a private token, which moodlemcp drops
unread).

How the link gets back to moodlemcp depends on the system.

### Linux, the BSDs and Windows

The first `login --browser` registers moodlemcp for `moodlemcp://` links
and says so in one line:

- Linux and the BSDs: `~/.local/share/applications/moodlemcp-url.desktop`
  and `xdg-mime default`, which needs xdg-utils and a desktop session.
- Windows: `HKCU\Software\Classes\moodlemcp`.

When the browser asks whether to open the link, allow it. The link comes
back to the waiting login by itself, over a socket in a directory only you
can open. On Windows the login checks the directory's access list first;
if it is open to others, you paste the link instead.

Other details:

- One handler serves every moodlemcp on the computer: any moodlemcp's
  `handle-url` hands the link to whichever login waits, the Claude Code
  plugin's `moodle_login` or `moodlemcp login --browser` in a terminal.
  So a handler another moodlemcp registered stays as long as its program
  is there; with the plugin and an installed binary, both sign in either
  way.
- If that program is gone (moved, or an older plugin version removed),
  the next `login --browser` or `moodle_login` registers its own.
- When the handler cannot be written (a read-only applications
  directory), the login says so and you paste the link; `moodle_login`
  names the reason and the terminal command.
- `moodlemcp login --unregister` removes the handler.
- A `moodlemcp-url.desktop` that moodlemcp did not write is left as it is,
  and the login asks you to paste the link.
- When `xdg-mime` still names another handler for these links, the login
  says so and keeps waiting.
- When stdin has ended without a link (not a terminal), the login waits up
  to 15 minutes for the click.

**Shared machines.** The desktop hands the link, which holds the token, to
the handler on its command line, which other users of the machine may see
for a moment. On a shared machine run `moodlemcp login --unregister` once,
then `moodlemcp login --browser --paste`, which registers no handler, and
paste the link. `--no-open` does not change this.

### macOS, or when nothing comes back

A URL scheme on macOS needs an app bundle, so there moodlemcp registers
nothing. Cancel the browser's offer to open an app, right-click the link,
choose **Copy link address**, and paste it at the prompt, which does not
show it. This works on every system, also when the site sends the link to
its own app (Moodle's setting `forcedurlscheme`, for example
`moodlemobile://`).

### After the link

Either way moodlemcp checks that the link belongs to this site and this
run, stores the token the same way `login` does (`--store`, `--force`) and
never prints it. The address is good for one run only, and the site
address must be the one Moodle itself uses.

Moodle's own refusals (web services or the app service off, an account
that may not have a token) show on that browser page, not in moodlemcp.
Only the site's Moodle administrators can change them. If Moodle says the
mobile app plugin is not enabled or configured, sign out of Moodle in the
browser and open the address again.

## From Moodle's Security keys page

This works on every site.

1. In Moodle, open your profile menu, **Preferences**, **Security keys**
   (on some sites: **Manage security keys**).
2. Copy the key of the **Moodle mobile web service**. If there is none,
   open the Moodle app (or the site's mobile login page) once, then look
   again. Some sites allow only the mobile service.
3. Store it. `token set` reads it from stdin without showing it, so it
   never lands in your shell history or the process list:

   ```sh
   moodlemcp token set --site https://moodle.example.org
   ```

## Where the token is stored

`login` and `token set` take `--store`:

| `--store` | Where |
| --- | --- |
| `keyring` (the default where there is one) | The system keyring, through its own tool. One entry per site. The token goes to the tool on stdin, never as an argument |
| `file` (the default without a keyring) | A token file only you can read (written with mode 600): the configured token file, else the default one, `token` in the `moodlemcp` folder of your user config directory (`~/.config/moodlemcp/token` on Linux) |

The keyring tools:

- Linux and the BSDs: the Secret Service (GNOME Keyring, KWallet) with
  `secret-tool` (Debian, Ubuntu: package `libsecret-tools`).
- macOS: the login Keychain with `security`.
- Windows: no keyring. `cmdkey` can store a credential but not read it
  back.

moodlemcp takes macOS's `security` from `/usr/bin` only, and `secret-tool`
from `/usr/bin` first, then from the `PATH`.

## The site is saved too

When the config file (`config.json` in the `moodlemcp` folder of your user
config directory, or the one `--config` names) has no `"site"` yet,
`login` and `token set` add it, making the file (mode 600) if there is
none. Later runs, the Claude Code plugin with its site setting left empty
among them, then find the site and the token stored for it without
`--site` or `MOODLE_URL`. They add only `"site"` and keep every other key
and the file's layout. A file that names a site already is left alone,
also when you log in to another site; that site then needs `--site` or
`MOODLE_URL` on each run, or its own `--config`.

## Finding the site

With no site setting at all (no `--site`, `MOODLE_URL`, plugin setting
or `"site"` in the config file), moodlemcp takes the site a stored login
is for, when there is exactly one:

- A token file you named (`--token-file`, `MOODLE_TOKEN_FILE`, the config
  file's `tokenFile`) that names its site on its second line: that site.
- Otherwise the default token file's site line and the keyring entries.
  On Linux and the BSDs moodlemcp runs `secret-tool search --all service
  moodlemcp` and reads only the site of each entry; the tokens that
  command prints go unread. It never asks to unlock the keyring for this.

When it finds the site, it says so on stderr and saves it in the config
file as `login` does. Tokens for several sites are an error that lists
them; pick one with `--site`, `MOODLE_URL` or the plugin's site setting.
moodlemcp never guesses where a token goes, so nothing is looked up while
`MOODLE_TOKEN` or a token file without a site line gives the token. The
macOS Keychain is not searched, because `security` returns only the first
matching entry; there, and on Windows, set the site once or log in with
`--site`, which saves it.

## From the chat: moodle_login

Serving over stdio (the Claude Code plugin, Codex, any local client),
moodlemcp starts without a token too. Every tool then answers "no Moodle
token … sign in with moodle_login", and the `moodle_login` tool signs in
exactly like `moodlemcp login --browser`: it opens Moodle's sign-in page
in your browser, and the `moodlemcp://` link Moodle opens after you signed
in comes back through the link handler
([Linux, the BSDs and Windows](#linux-the-bsds-and-windows)). The call
returns at once with status `waiting`; a later call reports `signed_in`
or `failed`. The token is stored as `login` stores it (keyring or token
file), the site is saved, and every tool works at once, without a
restart.

With no site set anywhere (the Codex and Copilot plugins have no
settings), the server starts all the same: `moodle_login` answers
`needs_site`, and the agent asks for your Moodle's address and passes it
as `site` ("log me in to Moodle at https://moodle.example.org"). The site
is saved in the config file once the sign-in worked. A server that has a
site refuses another one; change the setting for that.

It never asks for your password, the token or the link in the chat: the
link holds the token. The site's address is no secret. Where the link cannot come back by itself (macOS,
or no link handler), it answers `use_terminal` with the
`moodlemcp login --browser --site …` command to run in a terminal; the
next tool call then reads the stored token. `moodle_login` stays offered
after a sign-in, so it can renew a token Moodle no longer takes. The
Tools setting and a denied group never hide it; only naming it in Denied
tools (`MOODLEMCP_DENY_TOOLS`, `--deny-tools`) does. It is not offered over HTTP, where the
browser is not the server's.

## Which token is used

The first of these that holds one:

1. `--token-file`
2. `MOODLE_TOKEN`
3. `MOODLE_TOKEN_FILE`
4. the config file's `tokenFile`
5. the keyring entry for the site
6. the default token file

`moodlemcp token status` lists each of them and the one in use, and
`moodlemcp check` prints it as `Token:`. Neither ever shows the token. A
setting that is set but loses to an earlier one reads "set, but X comes
first" (for example `set, but --token-file comes first`). With the plugin,
leave its two token settings empty to use the stored token. A token that
`moodle_login` stores while the server runs is used at once.

## A token file is bound to its site

`token set --store file` and `login` write the token on the first line and
`site ` with the site's base address on the second. They do this for the
default token file and for a token file you name.

- The token goes to that site only. A default token file of another site
  is skipped, and so is one an earlier moodlemcp wrote without the site
  line. `token status` says why.
- For such an old file, run
  `moodlemcp token set --store file --site <your site>` once.
- A token file you write yourself and name (`--token-file`,
  `MOODLE_TOKEN_FILE`, `tokenFile`) needs no site line. If it has one that
  names another site, it is refused.
- `token set` and `login` do not replace a token file that holds another
  site's token. They stop with an error (exit 1) unless you pass `--force`.
  Or keep this site's token in a file of its own with `--token-file`.

## How the site is written

The keyring entry and the site line use the site's base address with the
host in lower case and without the scheme's default port
(`https://Moodle.Example.org:443` is `https://moodle.example.org`). A
keyring entry or a site line that an earlier moodlemcp wrote with the site
as you typed it is still found, and `token delete` removes that entry too.

## Without a desktop session

On a server, in a container or over SSH there is no D-Bus session bus.
There the keyring is skipped on Linux and the BSDs, and the token file is
used.

When the keyring is there but cannot be read (locked, or its service is
not running), `token set` and `login` without `--store` say so in a note
and write the token file instead. `login` finds that out before it asks
for the password.

When moodlemcp starts as a server, the keyring has 20 seconds to answer
(an unlock dialog nobody sees must not hold up the client). In the
commands you run yourself it has 60 seconds.

## Deleting the token

`moodlemcp token delete` removes the token from the keyring and the
default token file (`--store all`, the default), or from one of them
(`--store keyring`, `--store file`).

- A token file you named yourself is removed only with `--store file`.
  Without it, a note says that the file was left in place.
- A default token file of another site is left alone.
- A store that fails does not stop the others. The failure is reported at
  the end.
- `MOODLE_TOKEN` is not touched: unset it yourself.

## Writing a token file yourself

A token file you write yourself works when you name it (as
`MOODLE_TOKEN_FILE`, for example). The parentheses keep the `umask` out of
your shell:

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
keep the file in your own profile folder.

On Windows the password and the token you type show on the screen:
moodlemcp cannot hide them without code beyond the standard library.
