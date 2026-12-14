# Contributing

Thank you for helping. moodlemcp is a work in progress, so please open an
issue to discuss a larger change before you build it.

## License of contributions

moodlemcp is licensed under the Apache License 2.0. By submitting a
contribution, you agree that it is licensed under the same terms
(section 5 of the [license](LICENSE)). You also confirm that you have the
right to submit it: it is your own work, or you may contribute it under
Apache-2.0.

## Ground rules

- **No real data.** Tests, fixtures, examples, screenshots and issues use
  synthetic data only: never real Moodle tokens, passwords, names, emails,
  grades or course material. Tests never contact a real Moodle site; use the
  fake Moodle in `internal/testmoodle`.
- **No course material.** Don't add slides, exercise sheets, exams or
  solutions from any course, not even as test files.
- **Security problems** go through a confidential issue, not a public one or
  a pull request; see [SECURITY.md](SECURITY.md).
- **Tools and AI assistants** are fine to use. You stay responsible for what
  you submit: review it, test it and make sure you may license it.

## The fake Moodle

Tests run against the fake Moodle in `internal/testmoodle`. It models both
supported Moodle lines: `testmoodle.New` gives the 4.5 line (`Line45`),
`testmoodle.NewLine(t, testmoodle.Line53)` the 5.3 line, and
`MOODLEMCP_TEST_MOODLE=5.3` makes `New` give 5.3 too. `scripts/check.sh
test` runs the tests that talk to the fake a second time with it, so both
lines are covered. It is strict where Moodle is: each function takes the
parameters its line declares (the `signatures` in `params.go`), and an unknown or missing required
parameter, or an integer that is not one, gets Moodle's
`invalid_parameter_exception`. A test fails when the code under test sent
such a call. A test that sends bad parameters on purpose sets
`AllowInvalid`. When you teach the fake a new function, add its
signature as Moodle declares it in both lines. Before the code decodes a
new answer field, read it in the source of both lines and add it to
`moodle/declared_test.go`; Moodle sends only declared fields
([docs/moodle-versions.md](docs/moodle-versions.md)).

Modes make the site fail as real ones do:

- `Outage` answers with an HTTP status and an HTML page instead of the web
  service (`Maintenance()` is a 503, `ProxyError()` a 502), for the
  functions it names or for all.
- `Debug` adds Moodle's `debuginfo` (with `DebugSecret` in it) to every
  exception; no answer may carry it.
- `Stall` names functions whose requests get no answer until the client
  gives up, alone or in a batch.

## Development setup

`scripts/check.sh` needs a few programs on your machine. The Go tools it
uses (golangci-lint, govulncheck, osv-scanner, go-licenses) are pinned in
`devtools/go.mod` and `devtools/golangci/go.mod` and run through `go tool`:
Go downloads and builds them on first use, so you do not install them
yourself.

| You need | For | Install |
|---|---|---|
| Go 1.27.4 or later | everything | [go.dev/dl](https://go.dev/dl/), or your package manager if it has 1.27.4 or later. With the default `GOTOOLCHAIN=auto`, Go fetches 1.27.5 (the `toolchain` line in `go.mod`) by itself. |
| A C compiler (gcc or clang) | `test` with the race detector (it needs cgo) | Arch: `pacman -S gcc`; Debian/Ubuntu: `apt install gcc`; Fedora: `dnf install gcc`; macOS: `xcode-select --install`. Without one, `test` runs without the race detector and says so; `GO_RACE=off` skips it on purpose. |
| [bun](https://bun.sh) | `age` (release-age policy, part of `deps`) | `curl -fsSL https://bun.sh/install \| bash`, or your package manager (macOS: `brew install oven-sh/bun/bun`; Windows: `winget install Oven-sh.Bun`). |
| [gitleaks](https://github.com/gitleaks/gitleaks) and [trivy](https://trivy.dev) | `secrets` (secrets in every commit; secrets and misconfigurations in the tree) | Arch: `pacman -S gitleaks trivy`; macOS: `brew install gitleaks trivy`; Debian/Ubuntu and Fedora: the release packages from each project's page; Windows: `winget install Gitleaks.Gitleaks AquaSecurity.Trivy`. A made-up secret in a test is listed by fingerprint in `.gitleaksignore`, never allowlisted by path. |
| git | the repo, `go mod` downloads | your package manager |
| Network access | the first run (Go modules and tools), `vuln` (vulnerability databases) | — |
| [minisign](https://jedisct1.github.io/minisign/) | signing releases only (`scripts/sign.sh`, maintainers) | Arch: `pacman -S minisign`; Debian/Ubuntu: `apt install minisign`; macOS: `brew install minisign`; Windows: `winget install jedisct1.minisign`. |

The first full run downloads and builds the pinned tools, which takes a few
minutes and about 1 GB in Go's caches. When the disk gets low,
`go clean -cache -testcache` frees that space; it is rebuilt on the next run.

## Before you open a merge request

```sh
scripts/check.sh            # formatting and shell syntax, lint, tests with the race detector and the coverage floor, vulnerabilities, secrets, licenses, release age
scripts/check.sh fmt lint test   # the offline steps only
```

It has to pass; CI runs the same script, step by step. You need Go 1.27.4
or later (CI and `go.mod`'s `toolchain` line use 1.27.5), and
[bun](https://bun.sh) for the release-age step (`age`, part of `deps`):
without bun that step fails; leave it out with
`scripts/check.sh fmt lint test vuln licenses`. New
behavior needs a test. The coverage floor is in `scripts/go-coverage-min`:
raise it when coverage rises, never lower it. A new dependency must have a
license on the allowlist that `scripts/check.sh` checks.

- **Write in American English:** code, comments, docs and commit messages.
- **Use Conventional Commits:** `feat(moodle): …`, `fix(netguard): …`,
  `docs: …`.
- **Add a line to the unreleased section at the top of
  [CHANGELOG.md](CHANGELOG.md)** for anything a user would notice.

## Releases

A release is a tag `vX.Y.Z` on `main`. Before you tag:

1. Set `"version": "X.Y.Z"` in `.claude-plugin/plugin.json`. The launcher
   downloads the plugin's own version, so the tag and this field must agree.
2. Give the release its date in `CHANGELOG.md`: `## [X.Y.Z] - YYYY-MM-DD`
   (not `Unreleased`).

The tag pipeline builds the binaries (`release:build`, `scripts/release.sh`)
and then `release:publish`:

- `scripts/release-check.sh vX.Y.Z` fails unless the tag is `vX.Y.Z`, the
  plugin version is `X.Y.Z`, `CHANGELOG.md` has the dated heading and
  `scripts/minisign.pub` is in the repository (until the signing key is
  made, every release fails here).
- `scripts/sign.sh X.Y.Z` signs `dist/SHA256SUMS` into
  `dist/SHA256SUMS.minisig` with the trusted comment
  `moodlemcp X.Y.Z SHA256SUMS`. On a tag it fails without the key. When
  `scripts/minisign.pub` is in the repository, the new signature must
  verify with it.
- Only then is `dist/` uploaded to the Generic Package Registry.

The launcher checks the signature when the plugin holds
`scripts/minisign.pub`, and accepts it only when the trusted comment names
the release it downloads, so an older signed `SHA256SUMS` cannot stand in
for a newer one.

Only `vX.Y.Z` tags are published. A pre-release (a tag such as
`v1.2.0-rc1`, or a plugin version such as `1.2.0-rc1`) is never uploaded:
a plugin at such a version finds no release, so its launcher builds from
source (Go 1.27.4 or later), as it does with `MOODLEMCP_VERSION=source`.
A `dist/` directory in a checkout is used only when its binary reports the
wanted version (`moodlemcp version`), so a leftover build of another
version is passed over with a note.

Some checks run only in CI: the GitLab SAST and Secret Detection
templates and `trivy` (secrets and misconfigurations). The fmt step runs
`sh -n` on the POSIX scripts; `scripts/launch.ps1` has no syntax check or
test (no PowerShell in CI).

### Project settings (once, by a maintainer)

CI cannot set these; the release relies on them:

- **Protected tags:** Settings, Repository, Protected tags: protect `v*`,
  allowed to create: Maintainers. Only a protected tag gets protected
  variables, so only a maintainer's tag can sign a release.
- **The signing key:** Settings, CI/CD, Variables:
  - `MINISIGN_SECRET_KEY`, type **File**, **Protected**, the content of the
    minisign secret key file. GitLab cannot mask it (it has more than one
    line and spaces), so give the key a password.
  - `MINISIGN_PASSWORD`, type Variable, **Protected** and **Masked**, the
    key's password.
  - Turn off "Expand variable reference" for both.
- **No replaced packages:** Settings, Packages and registries, Package
  registry: do not allow duplicate generic packages, so a published
  version can never be uploaded again with other files.

### Making the signing key

Make it once, on your own machine and outside the repository, with a
password:

```sh
minisign -G -p scripts/minisign.pub -s /path/outside/the/repo/moodlemcp.key
```

Commit `scripts/minisign.pub`; from then on every launcher that has it
requires a valid signature (and the `minisign` tool). Put the secret key
file's content into `MINISIGN_SECRET_KEY` and its password into
`MINISIGN_PASSWORD`, and keep an offline backup of both: a lost key means
a new `scripts/minisign.pub` in a new plugin version, and the old plugin
versions cannot check releases signed with the new key.
