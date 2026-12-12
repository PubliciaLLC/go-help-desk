---
title: "Review: pkg-version"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-version

Accuracy review of [[pkg-version]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

Eleven of twelve sampled claims are true. One sentence in the Responsibility section calls the MCP use the implementation "name"; it is the implementation version, as the note's own caller list says. The open question about CI can be closed: the backend job does not fetch tags.

Counts: 12 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `backend/internal/version/version.go`, `version_test.go`, `backend/internal/server/server.go`, `handler_admin_settings.go`, `backend/internal/mcp/server.go`, `CONTRIBUTING.md`, `backend/Dockerfile`, `scripts/screenshots.sh` at the pinned commit (`git show HEAD:`; the working copy of that script is modified), `.github/workflows/ci.yml` at the pin and at `origin/v1.3.0-beta`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `Version` is `"1.3.0"` | key table | TRUE | `var Version = "1.3.0"` | none |
| 2 | The file imports nothing | Imports | TRUE | no import block | none |
| 3 | The server reports it in `GET /api/v1/site` | Responsibility, callers | TRUE | `server.go` line 1102, in `handleGetSiteConfig`, key `"version"` | none |
| 4 | The server reports it "in the MCP server's implementation name" | Responsibility | IMPRECISE | `mcp/server.go` line 502: `mcpserver.NewMCPServer("go-help-desk", version.Version, ...)`. The name is the fixed string `go-help-desk`; `Version` is the implementation version. The Who calls it section says this correctly | see fix 1 |
| 5 | It is passed to `updatecheck.Notice` in the security-warnings handler | Who calls it | TRUE | `handler_admin_settings.go` line 1562, in `handleGetSecurityWarnings` | none |
| 6 | `TestVersion_MatchesTheLatestTag` runs `git tag --list "v*"` and fails when the newest tag is ahead | Tests | TRUE | `exec.Command("git", "tag", "--list", "v*", "--sort=-v:refname")`; `require.Truef(isNewer(Version, latest))` only when they differ | none |
| 7 | It skips when git is unavailable or no tag exists | Tests | TRUE | two `t.Skip` calls | none |
| 8 | `TestVersion_IsNotAPlaceholder`: no `dev`, not `0.0.0` | Tests | TRUE | `require.NotContains(..., "dev")`, `require.NotEqual("0.0.0", ...)` | none |
| 9 | The package comment and `CONTRIBUTING.md` line 79 show an `-ldflags -X` override | Open questions | TRUE | `version.go` lines 1 to 4; `CONTRIBUTING.md` line 79 | none |
| 10 | The variable comment says no build overrides it, "not backend/Dockerfile, not the CI image job" | Open questions | TRUE | `version.go`, comment on `Version` | none |
| 11 | The Dockerfile has no `ldflags` | Open questions | TRUE | `grep ldflags backend/Dockerfile` finds nothing | none |
| 12 | `scripts/screenshots.sh` passes `-ldflags -X ...Version=` for the screenshot rig | Open questions | TRUE | at the pinned commit: lines 193, 326 and 341 (`SHOTS_VERSION`) | none |

## Gaps a rebuilder would have to guess

- The comparison rule of the tag test is not stated: components are compared as numbers, so `1.10.0` is newer than `1.9.0` (`isNewer`).
- The note's last open question ("Whether CI fetches tags was not read") has an answer. At the pinned commit the `backend` job in `.github/workflows/ci.yml` checks out with the default depth and no tags; only the `formatting` job sets `fetch-depth: 0`. So `TestVersion_MatchesTheLatestTag` skips in CI. That is unchanged at `origin/v1.3.0-beta` after the test sharding of #722: there too only `formatting` sets `fetch-depth: 0`.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

All sampled citations support their sentences.

## Open questions in the note

Both are real. The second can be closed with the gap above. The first records a real disagreement between two comments in one file and `CONTRIBUTING.md`; see the report to the coordinator.

## Required fixes

1. Responsibility (claim 4).

Old:

````text
The server reports it in `GET /api/v1/site`, in the MCP server's implementation name, and as the version the update check compares a release against.
````

New:

````text
The server reports it in `GET /api/v1/site`, as the MCP server's implementation version (the name is the fixed string `go-help-desk`), and as the version the update check compares a release against.
````

2. Open questions, second callout: state what CI does.

Old:

````text
Whether CI fetches tags was not read.
````

New:

````text
CI does not fetch tags for the Go tests: at the pinned commit only the `formatting` job in `.github/workflows/ci.yml` sets `fetch-depth: 0`, so the test skips in the `backend` job.
````

## What could not be checked

No test was run. `release-process` was not re-read.
