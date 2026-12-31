# Contributing

Thank you for helping. Please open an
[issue](https://github.com/isg0/moodlemcp/issues) to discuss a larger
change before you build it.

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
- **Security problems** go through GitHub's private vulnerability
  reporting, not a public issue or a pull request; see
  [SECURITY.md](SECURITY.md).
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
uses (golangci-lint, govulncheck, osv-scanner, go-licenses, gremlins) are
pinned in `devtools/go.mod`, `devtools/golangci/go.mod` and
`devtools/mutation/go.mod` and run through `go tool`:
Go downloads and builds them on first use, so you do not install them
yourself.

| You need | For | Install |
|---|---|---|
| Go 1.27.4 or later | everything | [go.dev/dl](https://go.dev/dl/), or your package manager if it has 1.27.4 or later. With the default `GOTOOLCHAIN=auto`, Go fetches 1.27.5 (the `toolchain` line in `go.mod`) by itself. |
| A C compiler (gcc or clang) | `test` with the race detector (it needs cgo) | Arch: `pacman -S gcc`; Debian/Ubuntu: `apt install gcc`; Fedora: `dnf install gcc`; macOS: `xcode-select --install`. Without one, `test` runs without the race detector and says so; `GO_RACE=off` skips it on purpose. |
| [gitleaks](https://github.com/gitleaks/gitleaks) and [trivy](https://trivy.dev) | `secrets` (secrets in every commit; secrets and misconfigurations in the tree) | Arch: `pacman -S gitleaks trivy`; macOS: `brew install gitleaks trivy`; Debian/Ubuntu and Fedora: the release packages from each project's page; Windows: `winget install Gitleaks.Gitleaks AquaSecurity.Trivy`. A made-up secret in a test is listed by fingerprint in `.gitleaksignore`, never allowlisted by path. |
| git | the repo, `go mod` downloads | your package manager |
| Network access | the first run (Go modules and tools), `vuln` (vulnerability databases) | — |
| [minisign](https://jedisct1.github.io/minisign/) | signing releases only (`scripts/sign.sh`, maintainers) | Arch: `pacman -S minisign`; Debian/Ubuntu: `apt install minisign`; macOS: `brew install minisign`; Windows: `winget install jedisct1.minisign`. |
| [ShellCheck](https://www.shellcheck.net) | `scripts` (lints `scripts/*.sh`; skipped with a line without it) | Arch: `pacman -S shellcheck`; Debian/Ubuntu: `apt install shellcheck`; macOS: `brew install shellcheck`; Windows: `winget install koalaman.shellcheck`. |
| [PowerShell 7](https://learn.microsoft.com/powershell/scripting/install/installing-powershell) (`pwsh`) | `scripts` (parse check of `scripts/launch.ps1`) and `test` (the `launch.ps1` tests); both skip it with a line without it | macOS: `brew install powershell`; Windows: `winget install Microsoft.PowerShell`; Linux: the packages on Microsoft's install page (Arch: `powershell-bin` from the AUR). |
| [Typst](https://typst.app) and a TeX distribution with `latexmk` (TeX Live or MiKTeX) | `test` (the `templates` tests compile the solution and sheet templates, and a canary test compiles a LaTeX document that reads a file from outside its folder); each test skips with a line without its program | Typst: your package manager (Arch: `pacman -S typst`; macOS: `brew install typst`) or its release page. TeX: TeX Live with `latexmk` and the packages the templates load (German babel among them), or MiKTeX. |
| [PSScriptAnalyzer](https://github.com/PowerShell/PSScriptAnalyzer) 1.25.0 (exactly; `PSSA_VERSION` in `scripts/check.sh`) | `scripts` (lints `launch.ps1` with `scripts/PSScriptAnalyzerSettings.psd1`; skipped with a line without it) | `pwsh -Command 'Install-Module PSScriptAnalyzer -RequiredVersion 1.25.0 -Scope CurrentUser'` |

The LaTeX tests run `latexmk` one at a time, in `.cache/latex-test` of
the repository (ignored by git), not in the system's temp directory: TeX
finds its working directory by reading every parent directory, and fails
when an entry there vanishes in between, which happens all the time in a
temp directory during a test run. The `launch.ps1` tests also run one at
a time, since several `pwsh` processes at once have died by a signal on a
small machine; a `pwsh` that dies by a signal is run once more, and a
second death fails the test as a crash, not as a refusal. So the
`cmd/moodlemcp` tests take noticeably longer with `pwsh` installed.

`scripts/check.sh doctor` lists each of these programs except Typst and
`latexmk`: found or missing, its version, the step that needs it and how
to install it. It never fails.

The first full run downloads and builds the pinned tools, which takes a few
minutes and about 1 GB in Go's caches. When the disk gets low,
`go clean -cache -testcache` frees that space; it is rebuilt on the next run.

## Before you open a pull request

```sh
scripts/check.sh            # formatting and shell syntax, lint, tests with the race detector and the coverage floor, script linters, vulnerabilities, secrets, licenses, release age
scripts/check.sh fmt lint test scripts   # the offline steps only
scripts/check.sh doctor     # which programs the steps need, and which are missing
scripts/check.sh mutation   # mutation testing (slow, not a default step); MUTATION_PACKAGES=tools for one package
```

Mutation testing keeps a ledger in `.cache/mutation/ledger.json`, so a
rerun only tests what is still open. Results are kept per package, file
and mutant type, and a package's results hold while its source files,
the packages of this module its tests import (the fake Moodle
included), `go.mod`, `go.sum`, the gremlins module and the Go version
are unchanged and its test files only gained files. A file and type
whose mutants were all found is not run again, nor one with survivors
until a test file is added: so put tests written against survivors in
a new test file, and the rest of the package keeps its results.
`MUTATION_FRESH=1` measures the packages from scratch.

A change in `moodle` or the fake Moodle makes the results of every package
that uses them out of date. Before a release, `MUTATION_SINCE=main` tests
only the lines changed since `main` (or another commit), which takes a
fraction of the time; its results are kept apart from the full ones.

A survivor no test can tell from the code (an equivalent mutant) goes
into `devtools/mutation/equivalent.txt` with its reason; the entry holds
while its line is unchanged. Each package's open survivors are listed in
`.cache/mutation/<pkg>.report`.

Each mutant leaves about 11 MB in Go's build cache, which gremlins only
frees between runs, so a package is split into runs of at most
`MUTATION_CHUNK` mutants (default 150). Before each run the step clears
the build cache if needed and stops when the run would still leave less
than `MUTATION_MIN_FREE_KB` free; starting again goes on where it
stopped.

It has to pass. CI runs the same script, step by step, on GitHub
(`.github/workflows/ci.yml`) and, when started by hand, on the GitLab mirror
(`.gitlab-ci.yml`), with the same pinned images; run it yourself before you push. What it needs is in
[Development setup](#development-setup); a step whose tool is missing fails
and says so, so leave such a step out by naming the others, for example
`scripts/check.sh fmt lint test vuln licenses age`. New
behavior needs a test. The coverage floor is in `scripts/go-coverage-min`:
raise it when coverage rises, never lower it. A new dependency must have a
license on the allowlist that `scripts/check.sh` checks, and every Go module
must be at least 14 days old. An early upgrade, such as a security fix, goes
into `scripts/release-age-exceptions.txt` with the day the rule would allow
it anyway and the reason.

- **Write in American English:** code, comments, docs and commit messages.
- **Use Conventional Commits:** `feat(moodle): …`, `fix(netguard): …`,
  `docs: …`.
- **Add a line to the unreleased section at the top of
  [CHANGELOG.md](CHANGELOG.md)** for anything a user would notice.

## Releases

A release is started by hand on GitHub and makes its own tag: GitHub's
workflow publishes the GitHub release the plugin's launcher downloads
from (its secrets `MINISIGN_SECRET_KEY`, the key file's content, and
`MINISIGN_PASSWORD` live in the environment `release`). Nobody pushes a
`v*` tag to GitHub. Before you start it:

1. Set `"version": "X.Y.Z"` in `.claude-plugin/plugin.json`. The launcher
   downloads the plugin's own version, so the tag and this field must agree.
2. Give the release its date in `CHANGELOG.md`: `## [X.Y.Z] - YYYY-MM-DD`
   (not `Unreleased`).
3. Push this to `main` and wait for its pipeline to pass.

Then, under Actions, ci, "Run workflow" on `main` with the version
`X.Y.Z`. The run checks and builds that commit (`release-build`:
`scripts/release.sh`), waits for a reviewer's approval of the environment
`release`, and publishes (`release-publish`). The tag `vX.Y.Z` comes into
being only when the release is published, on the commit that was built,
so a failed run leaves neither tag nor release and can simply be run
again. Once it has passed, `git fetch github --tags` and push the tag to
the GitLab mirror. Pushing starts nothing there. For a copy in its Package
Registry, start a pipeline on the tag (Build, Pipelines, "New pipeline"):
`release:build` and `release:publish` go through the same checks and
signing. No launcher reads that copy.

Both publish jobs go through these steps:

- `scripts/release-check.sh vX.Y.Z` fails unless the version is `vX.Y.Z`, the
  plugin version is `X.Y.Z`, `CHANGELOG.md` has the dated heading and
  `scripts/minisign.pub` is in the repository.
- `scripts/get-minisign.sh` installs minisign 2 (the official static
  build, pinned by its SHA-256): the key is SLH-DSA, which Alpine's older
  minisign cannot read.
- `scripts/sign.sh X.Y.Z` signs `dist/SHA256SUMS` into
  `dist/SHA256SUMS.minisig` with the trusted comment
  `moodlemcp X.Y.Z SHA256SUMS`. On a tag it fails without the key. When
  `scripts/minisign.pub` is in the repository, the new signature must
  verify with it.
- `scripts/publish-check.sh X.Y.Z`, run where the upload runs, fails
  unless every file in `dist/` is readable and not empty, `SHA256SUMS`
  lists exactly the other files and matches them, and the signature
  names release X.Y.Z. A published release cannot be changed, and GitHub
  keeps the tag name of a release attempt for good, so the GitHub release
  is made as a draft and published, which creates its tag, only once
  every file is uploaded; a failed run deletes its draft.
- Only then does `dist/` become the GitHub release `vX.Y.Z` (its files
  are what the launcher fetches from
  `https://github.com/isg0/moodlemcp/releases/download/vX.Y.Z/`), and on
  the mirror the files go into its Generic Package Registry.

The launcher checks the signature when the plugin holds
`scripts/minisign.pub` and a minisign that can read the key is installed
(2.0 or later for the SLH-DSA key), and accepts it only when the trusted
comment names the release it downloads, so an older signed `SHA256SUMS`
cannot stand in for a newer one. Without such a minisign it says why and
checks `SHA256SUMS` alone, so the plugin installs without extra tools.

Only versions `X.Y.Z` are published. A pre-release (a version such as
`1.2.0-rc1`, in the plugin or as a tag on the mirror) is never uploaded:
a plugin at such a version finds no release, so its launcher builds from
source (Go 1.27.4 or later), as it does with `MOODLEMCP_VERSION=source`.
A `dist/` directory in a checkout is used only when its binary reports the
wanted version (`moodlemcp version`), so a leftover build of another
version is passed over with a note.

Some checks run only in CI: the GitLab SAST and Secret Detection templates
and `trivy` (secrets and misconfigurations). The fmt step runs `sh -n` on
the POSIX scripts. The `scripts` step runs in a digest-pinned shellcheck
image (`SHELLCHECK_IMAGE` in `.gitlab-ci.yml`), which follows the same
14-day rule as the Go modules. CI has no PowerShell: there the `scripts`
step runs shellcheck only and skips the `launch.ps1` parse check and
PSScriptAnalyzer, and the `launch.ps1` tests skip; they run on a machine
with `pwsh`. `launch.ps1` is saved as UTF-8 with a BOM, which Windows
PowerShell 5.1 needs for the non-ASCII letter in its header.

### Project settings (once, by a maintainer)

CI cannot set these; the release relies on them. On GitHub:

- **Protected tags:** a tag ruleset for `v*` that blocks moving and
  deleting them (admins may bypass). Creating stays allowed: the release
  workflow creates the tag, a repository ruleset cannot exempt GitHub
  Actions alone, and a tag pushed by hand starts nothing.
- **The signing key:** the secrets `MINISIGN_SECRET_KEY` and
  `MINISIGN_PASSWORD` in the environment `release`, which only the
  `release-publish` job uses; limit the environment to the branch `main`
  and give it a required reviewer.
- **No replaced files:** turn on immutable releases (Settings, General,
  Releases), so a published release's files can never be swapped.

On the GitLab mirror:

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
password and minisign 2.0 or later, which makes an SLH-DSA key (a
post-quantum signature) by default:

```sh
minisign -G -p scripts/minisign.pub -s /path/outside/the/repo/moodlemcp.key
```

Commit `scripts/minisign.pub`; from then on every launcher that has it and
finds minisign 2 requires a valid signature. Put the secret key
file's content into `MINISIGN_SECRET_KEY` and its password into
`MINISIGN_PASSWORD`, and keep an offline backup of both: a lost key means
a new `scripts/minisign.pub` in a new plugin version, and the old plugin
versions cannot check releases signed with the new key.
