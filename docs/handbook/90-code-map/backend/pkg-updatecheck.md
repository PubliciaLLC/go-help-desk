---
title: "Code map: backend/internal/updatecheck"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/updatecheck/**
design_sections:
  - "Update check (opt-in, #170)"
migrations: []
openapi_tags: []
aliases: [updatecheck package, update check code map]
---
# Code map: backend/internal/updatecheck

`backend/internal/updatecheck`

## Responsibility

This package is the opt-in weekly check for a newer release. When the `update_check_enabled` setting is true, the checker asks GitHub for the latest release at most once every seven days, stores the answer and the time it asked, and never asks again within the window, even after a restart. The rest of the server reads the stored answer only: rendering a page never causes a request (src: backend/internal/updatecheck/updatecheck.go#Notice). The package also parses the tag strictly: a tag must be `MAJOR.MINOR.PATCH` with an optional `v`, and the value stored and shown is rebuilt from the numbers. The comparison itself (`Newer`) is looser than that: it accepts a prerelease and build suffix, so the running version `1.3.0-beta` can be compared, and it orders a prerelease below its release.

## Imports

- Used, per `go list` at the pinned sha: `internal/domain/admin` (the settings service and its keys). Standard library otherwise (`net/http`, `log/slog`, `encoding/json`).
- Allowed by [[layering-and-dependencies]]: it reads settings through the domain service it is given.
- Forbidden: `internal/database`. The settings store is reached through `admin.Service`.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `ReleasesURL` | const | `https://api.github.com/repos/PubliciaLLC/go-help-desk/releases/latest`, GitHub's latest-release endpoint (src: backend/internal/updatecheck/updatecheck.go#ReleasesURL). |
| `Interval` | const | Seven days, the shortest time between two requests (src: backend/internal/updatecheck/updatecheck.go#Interval). |
| `DefaultTimeout` | const | Ten seconds for one request (src: backend/internal/updatecheck/updatecheck.go#DefaultTimeout). |
| `Record` | type | The stored answer: `CheckedAt` (set when a request is attempted, successful or not) and `Latest` (kept across a failed check) (src: backend/internal/updatecheck/updatecheck.go#Record). |
| `Load` | func | Reads the record. An unreadable record is the zero value; a read error is returned so that a database outage is not read as "never checked" (src: backend/internal/updatecheck/updatecheck.go#Load). |
| `Available` | type | What an administrator is told: current, latest and the release page URL (src: backend/internal/updatecheck/updatecheck.go#Available). |
| `Notice` | func | Returns an `Available` only when the setting is on, the stored latest is canonical, and it is newer than the running version. It builds the URL from the version, never from the response (src: backend/internal/updatecheck/updatecheck.go#Notice). |
| `Checker` | type | The settings service, the HTTP client, the URL, the timeout, the clock and the logger. Tests replace the URL and the clock (src: backend/internal/updatecheck/updatecheck.go#Checker). |
| `New` | func | The checker the server runs, with the real URL, a `http.Client` with the default timeout, and `time.Now` (src: backend/internal/updatecheck/updatecheck.go#New). |
| `Checker.Run` | method | Checks at once, then once an hour. Each tick does nothing unless a week has passed (src: backend/internal/updatecheck/updatecheck.go#Checker.Run). |
| `Checker.Check` | method | Makes a request if and only if the setting is on, the record can be read, and the last attempt is at least `Interval` ago (or lies in the future). It saves the claim before the request and saves the answer after it (src: backend/internal/updatecheck/updatecheck.go#Checker.Check). |
| `Checker.fetch` | method | Sends the request with `User-Agent: go-help-desk` and `Accept: application/vnd.github+json`, reads at most 1 MiB, and returns "" for a draft or a prerelease. A response that is not `200` is an error ("GitHub answered ..."), logged at INFO; the flowchart shows that as its error branch (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch). |
| `Canonical` | func | Parses a tag strictly and rebuilds `MAJOR.MINOR.PATCH`, with at most nine digits per part (src: backend/internal/updatecheck/semver.go#Canonical) (src: backend/internal/updatecheck/semver.go#tagPattern). |
| `Newer` | func | Reports whether `latest` is greater than `current`. Either value that is not a semantic version is an error (src: backend/internal/updatecheck/semver.go#Newer). |

## Flows

The check's decision order, as `Checker.Check` runs it:

```mermaid
flowchart TD
    A[Check] --> B{update_check_enabled true?}
    B -- no or read error --> Z[no request]
    B -- yes --> C{record readable?}
    C -- no --> Y[log INFO, skip this tick]
    C -- yes --> D{last attempt less than 7 days ago and not in the future?}
    D -- yes --> Z
    D -- no --> E[save CheckedAt = now]
    E --> F[GET releases/latest]
    F -- error --> G[log INFO, Latest kept]
    F -- ok --> H{draft or prerelease?}
    H -- yes --> J[fetch returns empty, nothing saved, no log]
    H -- no --> I[Canonical tag, save Latest]
```

Caption: the order of the checks and the one request, as `Checker.Check` and `Checker.fetch` run them. (src: backend/internal/updatecheck/updatecheck.go#Checker.Check) (src: backend/internal/updatecheck/updatecheck.go#Checker.fetch)

## Who calls it

- `cmd/server/main.go` starts `updatecheck.New(adminSvc, slog.Default()).Run(sweepCtx)` in a goroutine (about line 569).
- `internal/server/handler_admin_settings.go` calls `updatecheck.Notice` in the security-warnings handler (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSecurityWarnings), so the answer is shown from the stored record.
- The setup wizard writes `update_check_enabled` from its answer (`database/setupstore/setupstore.go`).

## Configuration

- `update_check_enabled` (setting, boolean, read with `admin.Service.GetBool`). Off means no request ever (src: backend/internal/updatecheck/updatecheck.go#Checker.Check). The settings table is in [[settings-keys]].
- `update_check_result` (setting, the JSON `Record`). Written by the checker and read by `Load` (src: backend/internal/domain/admin/settings.go#KeyUpdateCheckResult).
- No environment variable is read by this package.

## Tests

The tests use a fake GitHub server and an in-memory settings store (`admin.NewService` over a `memStore`). None needs a database.

- (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_RequestIsExactlyTheFixedOne): the request is a GET to the release endpoint path with no query, the `User-Agent` and `Accept` headers, no `Authorization` or `Cookie`, and nothing beyond Go's own headers. Read in full for this note.
- (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_PrereleaseAndDraftAreIgnored) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TagIsCanonicalisedAndStrict) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_OffMeansNoRequestEver) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_AtMostOncePerInterval_AcrossRestarts) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_WindowIsClaimedBeforeTheRequest) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_ClaimSurvivesACancelledContext) (test: backend/internal/updatecheck/updatecheck_test.go#TestNotice_DoesNotTrustWhatIsStored) (test: backend/internal/updatecheck/updatecheck_test.go#TestNotice_HiddenWhenTheCheckIsTurnedOff): named for the behaviours in the Responsibility section. Bodies not read.
- (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_FailureIsLoggedAtInfoOnce) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_UnreadableRecordSkipsTheTick) (test: backend/internal/updatecheck/updatecheck_test.go#TestCheck_TimeoutIsQuiet): failure handling. Bodies not read.
- (test: backend/internal/updatecheck/new_test.go#TestNew_IsWiredToTheRealEndpoint): the constructor points at the real endpoint. Body not read.
- (test: backend/internal/updatecheck/semver_test.go#TestNewer): version ordering. Body not read.

## Chapters it serves

- [[update-check]]: the setting, the notice, the security-warnings page and the wizard step.
- [[post-upgrade-wizard]]: the wizard step that turns the check on.
- [[settings]]: where the setting is listed.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] Outbound request shape: `GET`, the fixed URL, two headers, no credentials (C2 for the external call; the one request is listed in the flow above)
- [ ] Settings keys linked in [[settings-keys]] (C4)

## Open questions

> [!question] This package makes its request with a plain `http.Client`, not with `internal/safehttp`. The URL is a constant, so the address guard is not needed, but the code does not say why. [[ssrf-and-outbound]] and [[adr-0027-outbound-address-checks]] do not name this request.

> [!question] `Checker.Check` claims the window before the request, and `Checker.save` runs under `context.WithoutCancel`. The answer is saved after the request with the same detached context. A process killed mid-request therefore does not ask again on the next start; that is the intent in the comment, and `TestCheck_ClaimSurvivesACancelledContext` is named for it.
