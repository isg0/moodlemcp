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

## Before you open a merge request

```sh
scripts/check.sh            # formatting and shell syntax, lint, tests with the race detector and the coverage floor, vulnerabilities, licenses, release age
scripts/check.sh fmt lint test   # the offline steps only
```

It has to pass; CI runs the same script. You need Go 1.27.4 or later. New
behavior needs a test. The coverage floor is in `scripts/go-coverage-min`:
raise it when coverage rises, never lower it. A new dependency must have a
license on the allowlist that `scripts/check.sh` checks.

- **Write in American English:** code, comments, docs and commit messages.
- **Use Conventional Commits:** `feat(moodle): …`, `fix(netguard): …`,
  `docs: …`.
- **Add a line to the unreleased section at the top of
  [CHANGELOG.md](CHANGELOG.md)** for anything a user would notice.
