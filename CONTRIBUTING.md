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
scripts/check.sh   # formatting, lint, tests with the coverage floor, vulnerabilities, licenses, release age
```

It has to pass. New behavior needs a test. A new dependency must have a
license on the allowlist that `scripts/check.sh` checks.

- **Write in American English:** code, comments, docs and commit messages.
- **Use Conventional Commits:** `feat(moodle): …`, `fix(netguard): …`,
  `docs: …`.
- **Add a line to the "Unreleased" section of [CHANGELOG.md](CHANGELOG.md)**
  for anything a user would notice.
