# Changelog

All notable changes to moodlemcp are listed here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

The first public version. It has not been released yet.

### Added

- An MCP server for Moodle, over stdio and HTTP, using the Moodle mobile
  web service with your own token.
- Read tools for courses, contents, assignments and submission status,
  grades, the calendar, forums and participants (counts and full names
  only).
- Use-case tools that answer common student and teacher questions in one
  call: deadlines this week, admission progress, term overview.
- Writes only through an allowlist, and only after an explicit
  confirmation.
- Admission and grade-item rules, ported from the host app.
- Every batched Moodle answer is checked against the request it answers:
  ids, the shape of the answer, and a check request at the end of each
  batch. An answer that doesn't match is asked for again on its own, and
  never used.
- An SSRF-safe HTTP client (`netguard`), and redaction of tokens in every
  answer and log.
- A Claude Code plugin and marketplace, with a launcher that runs a
  checked prebuilt binary, a checked GitLab release, or a build from
  source.
- Cross-compiled release binaries with `SHA256SUMS` (`scripts/release.sh`).
- Documentation: responsible use, security policy, contributing guide and
  design notes (ADR 0001).
