---
title: Review of update-check
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of update-check

Accuracy review of [[update-check]] at the pinned commit. Reviewer: Fable. The outbound request
and what guards it were treated as zero tolerance: every numbered rule and edge case was checked.

## Summary verdict

**PASS.** No WRONG claim. The request (method, address, the two headers, no version, no query,
body, cookie or credential), the 7-day window, the claim written before the request on a
detached context, the strict tag pattern, the canonical rebuild, the link built from numbers and
the writer classes of the two keys are all as the note says. The statement that the checker does
not use the `safehttp` guard is true. One sentence in Concepts is loose.

Counts: 52 claims checked (20 rules, 10 edge cases, 2 data claims, 3 REST rows, 4 UI bullets,
3 configuration bullets, 1 events paragraph, 5 security notes, 4 open questions), 0 wrong,
1 imprecise, 1 unverifiable.

Method: read `backend/internal/updatecheck/updatecheck.go` and `semver.go` whole, the three test
files, `cmd/server/main.go` near line 569, `handler_admin_settings.go` (`securityWarnings`,
`handleGetSecurityWarnings`, the boolean loop of the PATCH), `internal/version/version.go`,
`settings.go` policy rows, `frontend/src/lib/updateCheck.ts`, `InsecureConfigBanner.tsx`,
`adminHealth.ts`, `UpdatesSection.tsx`. Ran `go test ./internal/updatecheck/` (no database):
passed. Searched the backend for importers of `internal/safehttp`.

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: any `GetBool` error is off | TRUE | `Checker.Check` first statement | none |
| 2 | Rule 2: one goroutine; `Run` checks at start, then hourly | TRUE | `main.go` line 569; `Run` calls `Check` before the first `select` | none |
| 3 | Rule 3: a request only when on and the claim is at least 7 days old; a future time does not block | TRUE | `since >= 0 && since < Interval` returns | none |
| 4 | Rule 4: unreadable settings skip the tick with one INFO line | TRUE | exact message matches | none |
| 5 | Rule 5: damaged record reads as zero | TRUE | `Load` | none |
| 6 | Rule 6: claim first, detached | TRUE | `rec.CheckedAt = now; c.save(ctx, rec)` before `fetch`; `context.WithoutCancel` in `save` | none |
| 7 | Rule 7: the request, exactly | TRUE | `ReleasesURL`; two `Header.Set` calls; `TestCheck_RequestIsExactlyTheFixedOne` asserts the header set is `User-Agent`, `Accept`, `Accept-Encoding`, an empty query, no `Authorization`, no `Cookie`, zero content length | none |
| 8 | Rule 8: 10 seconds, twice | TRUE | `New`: `Client: &http.Client{Timeout: DefaultTimeout}`; `fetch`: `context.WithTimeout` | none |
| 9 | Rule 9: non-200 fails; 1 MiB reader; three fields | TRUE | `fetch`, `maxBody = 1 << 20` | none |
| 10 | Rule 10: draft or prerelease is no answer, no log | TRUE | returns `"", nil`; the `switch` has no case for it | none |
| 11 | Rule 11: the tag pattern | TRUE | `tagPattern`, character for character | none |
| 12 | Rule 12: stored value rebuilt with `%d.%d.%d` | TRUE | `Canonical` | none |
| 13 | Rule 13: one INFO line, exact text, previous `latest` kept, window used | TRUE | message matches; three tests read | none |
| 14 | Rule 14: failed write logs "recording the update check failed" | TRUE | `save` | none |
| 15 | Rule 15: `Notice` reads only the record; four ways to answer nothing | TRUE | `Notice` | none |
| 16 | Rule 16: precedence | TRUE | `version.cmp`, `cmpIdent`, `Newer` | none |
| 17 | Rule 17: the link | TRUE | `releasePage + "v" + latest`; `html_url` is not in the decoded struct | none |
| 18 | Rule 18: `update` only when `Notice` answers; `current` is `version.Version` | TRUE | pointer field with `omitempty`; handler lines 1561 to 1564 | none |
| 19 | Rule 19: writer classes; record refused and hidden | TRUE | policy rows; `TestUpdateCheckKeys` run | none |
| 20 | Rule 20: non-boolean refused `400`, whole body | TRUE | `update_check_enabled` is first in the `unmarshalSetting` loop | none |
| 21 | Edge case 1: off or absent, no request ever | TRUE | test read and run | none |
| 22 | Edge case 2: 6 days 23 hours, then one hour | TRUE | test read and run | none |
| 23 | Edge case 3: 503, 403, HTML, `{}` | TRUE | four cases | none |
| 24 | Edge case 4: hostile tags | TRUE | nine cases, the four quoted among them; the huge number has twenty digits | none |
| 25 | Edge case 5: hand-edited stored value | TRUE | five stored strings, the three quoted among them | none |
| 26 | Edge cases 6 and 7: off hides the notice; non-administrators get 403 | TRUE (read) | `update_check_test.go` | none |
| 27 | Edge case 8: a non-semantic running version gives no notice | TRUE | `Newer` error, `Notice` returns false; the question callout is right | none |
| 28 | Edge case 9: replicas are not serialised | TRUE | no lock, no conditional write in `Check` or `save` | none |
| 29 | Edge case 10: future `checked_at` runs at the next tick | TRUE | `since < 0` falls through | none |
| 30 | Concepts, Window: "A request is made only when the last attempt is at least this old" | IMPRECISE | Also when no attempt is recorded, when the record is damaged, and when the stored time is in the future (rules 3 and 5 say so) | see Required fixes 1 |
| 31 | Data: record shape, `latest` omitted while empty | TRUE | `Record` tags | none |
| 32 | Data: no migration seeds either key | TRUE | grep of every up file | none |
| 33 to 35 | REST rows | TRUE | `RouteCaps` rows 261, 263, 36 | none |
| 36 | UI: label and detail constants | TRUE | exact text | none |
| 37 | UI: Updates section and its key | TRUE | `UpdatesSection.tsx` | none |
| 38 | UI: notice id, title, link attributes, storage key | TRUE | lines 16, 129, 131, 147 | none |
| 39 | UI: "If storage is blocked, Hide lasts for the page view" | UNVERIFIABLE | both storage calls sit in `try`/`catch`; what the catch does was not read | none |
| 40 | UI: health card item | TRUE | `adminHealthItems` pushes `id: 'update'`, `severity: 'info'` first | none |
| 41 to 43 | Configuration: classes; no environment variable; default transport, so proxy variables apply | TRUE | `New` sets no `Transport` | none |
| 44 | Events: none | TRUE | only `SetRaw` | none |
| 45 to 49 | Security notes | TRUE | see the next section for the `safehttp` one | none |
| 50 | Open question: comment about the future time | REAL | the comment says "for longer than a week" | none |
| 51 | Open question: `TestNew_IsWiredToTheRealEndpoint` comment says it "sends the running version" | REAL | comment read; nothing in the request carries a version | none |
| 52 | Open question: two INFO lines when the claim and the fetch both fail | REAL | `save` and `Check` each log | none |

## The outbound request and safehttp

- Importers of `internal/safehttp` (non-test): `internal/reputation/client.go`,
  `internal/server/notify/webhook.go`, `internal/server/handler_admin_credentials.go`.
  `internal/updatecheck` is not one. The note's statement is true.
- The destination is the constant `ReleasesURL`; `Checker.URL` is a field only so a test can
  point it at a local server, and `New` sets it from the constant
  (`TestNew_IsWiredToTheRealEndpoint`).
- The client follows redirects by Go's default policy (up to ten), and a redirect is not
  address-checked. The note says "Go's default redirect policy applies to the response". True;
  a rebuilder should also know that the fixed `User-Agent` and `Accept` are sent to the redirect
  target as well. That is a gap, listed below.

## Gaps (what a rebuilder would have to guess)

1. Redirects: no rule says whether a redirect off `api.github.com` is followed (it is) and what
   is sent to the target. Only a security note mentions the policy.
2. The response body limit applies to the JSON decoder; a body over 1 MiB yields a decode error
   and is a failure. Implied, not stated.
3. `Check` returns `true` when it made a request, even a failed one. The tests assert on the
   return value; the note does not say what it is.
4. `Checker` has six fields (`Settings`, `Client`, `URL`, `Timeout`, `Now`, `Log`); the tests
   build one by hand. The note names two.
5. The log lines are logged with an `error` attribute holding the error text. For a non-200 that
   text is "GitHub answered" and the status line. Not stated.
6. The banner's "Hide until the next release" button text (DESIGN gives it) is not in the note.

## Disagreements between DESIGN.md and the code that I confirm

- DESIGN: a failure is "one log line at INFO ... and nothing else". A failed write of the record
  logs its own INFO line, so two are possible (open question 4). Confirmed.
- DESIGN quotes the log message as `checking for a new release failed`; the code's message is
  "checking for a new release failed; will try again next week". The note gives the code's text.
  Not flagged by the writer as a difference; it is a prefix, so harmless.
- The code comment in `Checker.Check` on a future stored time disagrees with the code (open
  question 2). Confirmed. DESIGN is silent on it.
- DESIGN says "more than 7 days old"; the code asks at exactly 7 days (`since < Interval`
  returns, so `since == Interval` checks). The note says "at least 7 days", which is the code.
  Not flagged by the writer.

## Diagram check

The sequence matches `Check`: `GetBool`, then `ListAll` through `Load`, then the window test,
then the detached claim, then the GET, then the second write only for an answer. Two small
omissions: the "due" branch also covers "never checked" and a future time, and the draft or
prerelease answer (200, no store, no log) is drawn inside "any failure", where the note's own
rule 10 says no line is logged. Suggest a third branch: "200 but draft or prerelease: nothing
stored, nothing logged".

## Required fixes

1. Concepts, Window, old text: "A request is made only when the last attempt is at least this
   old." New text: "A request is made only when no attempt is recorded, the recorded attempt is
   at least this old, or the recorded time is in the future."
2. Flows: add the draft or prerelease branch as the diagram check says.
3. Add two question callouts: the 7-day boundary ("more than" in DESIGN, "at least" in code) and
   redirects (gap 1).

## What I could not check

- The database-backed server tests were read, not run.
- No frontend test was run; claim 39 was not traced.
- No real request was made to GitHub.
