---
title: "Review: update-check (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: update-check (recheck)

Second-pass accuracy review of [[update-check]] at the pinned commit, after the first review
([[update-check-review]], PASS) and a fixer. Reviewer: Fable. The outbound request and what
guards it are zero tolerance. Each first-round fix was checked in the code, and a new sample was
drawn, weighted to the text the fixer added.

## Summary verdict

**PASS.** The three fixes are applied and true. Nothing sampled is wrong or imprecise. The claim
the first round could not verify (Hide when storage is blocked) is now verified.

Counts: 16 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: 3 of
3 applied, 3 true.

Method: code read at the worktree HEAD. No test was run. Files opened:
`backend/internal/updatecheck/updatecheck.go` and `semver.go` whole, the comment at
`updatecheck.go` lines 156 to 157, `new_test.go` line 12, DESIGN.md, section "Update check
(opt-in, #170)", `frontend/src/components/InsecureConfigBanner.tsx` (lines 16 to 22 and 129 to
149), `frontend/src/lib/adminHealth.ts`, `frontend/src/lib/updateCheck.ts`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Concepts, Window: when a request is made | reworded | Yes. `since >= 0 && since < Interval` returns; a zero `CheckedAt` gives a `since` far above `Interval`, and a future time gives a negative one, so both run the check |
| 2 | Flows: a branch for a draft or prerelease answer | added | Yes. `fetch` returns `"", nil`; the `switch` in `Check` has no case for it, so nothing is stored beyond the claim and nothing is logged |
| 3 | Two question callouts (the 7-day boundary; redirects) | added | Yes. DESIGN.md says "the stored `checked_at` is more than 7 days old"; the code runs at exactly `Interval`. `New` sets no `CheckRedirect` and no `Transport` |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | A JSON value not complete within 1 MiB is a decode error and a failure (rule 9) | TRUE | `json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode`; the reader ends, the decoder reports an unexpected end |
| N2 | A redirect is followed (up to ten) and not address-checked; `User-Agent` and `Accept` go to the target (Security notes) | TRUE | `http.Client{Timeout: DefaultTimeout}` with the default policy; Go's client copies request headers to a redirect except the credential headers, and the checker sets none of those. Rests on the standard library's documented behaviour, not on a test |
| N3 | Hide when storage is blocked lasts for the page view (UI) | TRUE | `onHide`: `localStorage.setItem` in a `try` with an empty `catch`, then `setDismissedUpdate(update.latest)` outside it; `readDismissedUpdate` returns `null` when storage throws |
| N4 | The request: two headers, no version, fixed address (rule 7) | TRUE | `fetch`; `ReleasesURL` |
| N5 | The claim is written before the request, detached (rule 6) | TRUE | `rec.CheckedAt = now; c.save(ctx, rec)` before `c.fetch`; `context.WithoutCancel` in `save` |
| N6 | `Run`: once at start, then hourly (rule 2) | TRUE | `Check` before the first `select`; `time.NewTicker(time.Hour)` |
| N7 | The tag pattern (rule 11) | TRUE | `tagPattern`, character for character |
| N8 | `latest` is rebuilt from the numbers (rule 12) | TRUE | `Canonical`: `%d.%d.%d` |
| N9 | `Notice`: the four ways to answer nothing (rule 15) | TRUE | `Notice`, in that order |
| N10 | Precedence: a release outranks its prerelease; numeric identifiers below alphanumeric (rule 16) | TRUE | `version.cmp`, `cmpIdent` |
| N11 | The link is built from the canonical version (rule 17) | TRUE | `releasePage + "v" + latest`; `html_url` is not decoded |
| N12 | The two INFO messages (rules 4 and 13) and the third (rule 14) | TRUE | the three strings match |
| N13 | The code comment on a future time disagrees with the code (Open questions) | TRUE | the comment says "does not block the check for longer than a week" |
| N14 | `TestNew_IsWiredToTheRealEndpoint`'s comment says it "sends the running version" (Open questions) | TRUE | `new_test.go` line 12 |
| N15 | Health card: first item, `id: 'update'`, severity `info`, external link (UI) | TRUE | `adminHealthItems` pushes it first |
| N16 | Notice id, title, link attributes, storage key (UI) | TRUE | `update:${update.latest}`, the title string, `target="_blank" rel="noopener noreferrer"`, `ghd.update-notice-dismissed` |

## Gap list

1. Still open from the first round: `Check` returns `true` when it made a request, even a failed
   one; the six fields of `Checker`; the `error` attribute of the log lines; the Hide button's
   scope text ("until the next release").

## Diagram check

The sequence now has three answers after the request: an accepted tag, a draft or prerelease, and
a failure. That is `Check` as written. The "due" branch still does not name "never checked" and a
future time; the Concepts entry does.

## Required fixes

None.

## What I could not check

- No test was run in this round (the package tests need no database and were run in the first
  round).
- Redirect behaviour was not exercised; N2 rests on the standard library.
