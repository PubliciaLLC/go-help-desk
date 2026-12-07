---
title: "Review: pkg-updatecheck"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-updatecheck

Accuracy review of [[pkg-updatecheck]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS.**

All seventeen sampled claims are true, and the flowchart matches `Checker.Check` and `Checker.fetch` branch for branch. One gap: the two version functions are not equally strict.

Counts: 17 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `updatecheck.go`, `semver.go`, test names in `backend/internal/updatecheck`; `backend/cmd/server/main.go`; `backend/internal/database/setupstore/setupstore.go`; `backend/internal/domain/admin/settings.go`. `go list` for the imports.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `ReleasesURL` is the GitHub latest-release endpoint for the repository | key table | TRUE | constant as quoted | none |
| 2 | `Interval` is seven days | key table | TRUE | `7 * 24 * time.Hour` | none |
| 3 | `DefaultTimeout` is ten seconds | key table | TRUE | `10 * time.Second` | none |
| 4 | `Record`: `CheckedAt` and `Latest` | key table | TRUE | struct with JSON names `checked_at`, `latest` | none |
| 5 | `Load`: an unreadable record is the zero value; a read error is returned | key table | TRUE | `ListAll` error is wrapped; a missing key or bad JSON returns `Record{}, nil` | none |
| 6 | `Notice` needs the setting on, a canonical stored value, and a newer version; the URL is built from the version | key table | TRUE | `latest != rec.Latest` refuses a non-canonical value; `releasePage + "v" + latest` | none |
| 7 | `New`: real URL, client with the default timeout, `time.Now` | key table | TRUE | body of `New` | none |
| 8 | `Run` checks at once, then every hour | key table | TRUE | `time.NewTicker(time.Hour)`; `c.Check(ctx)` at the top of the loop | none |
| 9 | `Check` asks only when the setting is on, the record reads, and the last attempt is at least `Interval` ago or in the future | key table, flow | TRUE | `since >= 0 && since < Interval` returns false | none |
| 10 | The claim is saved before the request and the answer after | key table, flow | TRUE | `rec.CheckedAt = now; c.save(...)` precedes `c.fetch` | none |
| 11 | `save` runs under `context.WithoutCancel` | Open questions | TRUE | `c.Settings.SetRaw(context.WithoutCancel(ctx), ...)` | none |
| 12 | `fetch` sends `User-Agent: go-help-desk` and `Accept: application/vnd.github+json`, reads at most 1 MiB, returns the empty string for a draft or prerelease | key table | TRUE | headers set; `maxBody = 1 << 20`; `if body.Draft \|\| body.Prerelease { return "", nil }` | none |
| 13 | `Canonical` allows an optional `v` and at most nine digits per part | key table | TRUE | `tagPattern`: `(0\|[1-9][0-9]{0,8})` three times | none |
| 14 | `Newer`: either value that is not a version is an error | key table | TRUE | both `parse` errors are wrapped | none |
| 15 | `main.go` starts the checker in a goroutine at about line 569 | Who calls it | TRUE | line 569 | none |
| 16 | The setup store writes `update_check_enabled` | Who calls it | TRUE | `setupstore.go` line 90 | none |
| 17 | No test needs a database | Tests | TRUE | no `testutil` or `TEST_DATABASE_URL` reference in the three test files | none |

## Gaps a rebuilder would have to guess

- `Canonical` and `Newer` are not equally strict. `Canonical` refuses anything but `MAJOR.MINOR.PATCH`. `Newer` uses `parse`, which accepts a prerelease and build suffix (it must, because the running version was `1.3.0-beta` during the beta) and orders a prerelease below its release. The Responsibility sentence "compares versions strictly" is true of `Canonical` only.
- A response that is not `200` is an error ("GitHub answered ..."), logged at INFO. The flowchart folds it into "error".

## Diagram check

Checked branch by branch against `Check` and `fetch`. Setting off or unreadable: no request. Record unreadable: INFO log, skip. Inside the window: no request. Otherwise save `CheckedAt`, request, and on error log and keep `Latest`; on a draft or prerelease save nothing more; else save the canonical tag. All correct.

## Citations and uncited statements

All sampled citations support their sentences.

## Open questions in the note

Both are real. The first (no `safehttp`, constant URL) is accurate.

## Required fixes

None.

## What could not be checked

No test was run. The test bodies were not read beyond their names.
