---
title: "Review: setup-and-first-run (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: setup-and-first-run (recheck)

Second-pass accuracy review of [[setup-and-first-run]] at the pinned commit, after the first
review ([[setup-and-first-run-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. The setup
token and the advisory lock are zero tolerance. Each first-round finding was checked in the code,
and a new sample was drawn, weighted to the text the fixer added.

## Summary verdict

**PASS.** All three first-round fixes are applied and true in the code. Nothing sampled is wrong
or imprecise. One gap is new (the values of the notification switches in the `201` body).

Counts: 15 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: 3 of
3 applied, 3 true.

Method: code read at the worktree HEAD. No Go test was run. Files opened: `handler_setup.go`
whole, `setupstore/setupstore.go` whole, `queries/setup.sql`, `domain/user/user.go` (the `User`
struct and its tags), `origin_guard.go` (`wrap`, `refuses`), `middleware/actorlimit.go`,
`respond.go` (`readJSON`), `config/config.go` (the `SETUP_TOKEN` field and check),
`frontend/src/api/setup.ts`, `frontend/src/pages/SetupPage.tsx`, `router.tsx#setupRoute`, and
migration 000042.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 13 and Security notes: "an empty `password_hash`" | rewritten | Yes. `User.PasswordHash` is tagged `json:"-"`; the handler sets it to `""` before `JSON(w, 201, u)` |
| 2 | UI bullet 3: who decides what `setupAdmin` sends | rewritten | Yes. `setupAdmin` posts six members and `JSON.stringify` drops an undefined one. `SetupPage` passes `updateCheck ? true : undefined` and passes the token when `tokenRequired`, or when `showToken` and the trimmed value is not empty |
| 3 | Gaps 2 and 3 into rules 14 and 3 | added | Yes. `originGuard.refuses` tests any request with an `Origin` header (only `POST` to the SAML ACS path is exempt), so a `GET /setup/status` with a foreign origin is `403 origin_not_allowed`. A `HasUsers` error goes to `handleError` before every other check |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | The `201` body's members: `id`, `email`, `display_name`, `role`, `mfa_enabled`, `disabled`, `service_account`, `must_change_password`, `created_at`, `updated_at`, `theme`, four `email_notify_*` (rule 13) | TRUE | the `User` struct has exactly these fifteen serialised members; `MFASecret`, `SAMLSubject`, `OIDCSubject`, `DeletedAt`, `SessionEpoch` are `json:"-"` |
| N2 | Role `admin`, theme `device`, no sign-in (rule 13) | TRUE | `Role: user.RoleAdmin`, `Theme: user.ThemeDevice`; the handler sets no cookie |
| N3 | Neither token is trimmed by the server; the page trims (rule 4) | TRUE | `setupTokenMatches(body.SetupToken, s.cfg.SetupToken)` on the raw strings; `envconfig:"SETUP_TOKEN"` with no trimming; `setupToken.trim()` in the page |
| N4 | Digests compared with `subtle.ConstantTimeCompare` (rule 4) | TRUE | `setupTokenMatches` |
| N5 | A failed count is answered before any other check (rule 3) | TRUE | first statement of `handleSetup` |
| N6 | Unknown body fields are refused (rule 3) | TRUE | `readJSON`: `DisallowUnknownFields` |
| N7 | The token check comes after the `409` and before the required fields (rule 3) | TRUE | order of the handler |
| N8 | A foreign `Origin` on the `GET` is refused too (rule 14) | TRUE | `originGuard.refuses` |
| N9 | `ActorLimit` skips a request with no actor (rule 14) | TRUE | `if a == nil || ...` passes the request on |
| N10 | The store's order: lock, user test, category if none, three settings, administrator (rule 9) | TRUE | `Store.Run` |
| N11 | The three settings are JSON booleans, `false` included (rule 11) | TRUE | `strconv.FormatBool` for each |
| N12 | The error for a short token names the variable and the minimum, not the value (rule 6) | TRUE | `config.go` line 181 prints the minimum and the length |
| N13 | `setupAdmin` leaves an undefined field out (UI) | TRUE | `api.post` with an object literal |
| N14 | The token field's three conditions (UI) | TRUE | `showToken = tokenRequired || status.isError || tokenRefused` |
| N15 | `/setup` sends a browser to `/login` once `needed` is false (UI) | TRUE | `setupRoute.beforeLoad` |

## Gap list

1. New. The `201` body is the struct the handler built, not the stored row. The four
   `email_notify_*` members are therefore `false` in the answer, while the row takes the column
   defaults (`email_notify_assigned` and `email_notify_activity` are `DEFAULT TRUE` in migration
   000042, lines 11 and 12). A client that trusts the setup answer reads the switches wrongly;
   `GET /me` after sign-in gives the stored values. Rule 13 lists the members and not their
   values. Suggested sentence for rule 13: "The body is built from the request, not read back: the
   four `email_notify_*` members are `false` in it whatever the column defaults are."
2. Still open from the first round: the test harness passes a nil database handle to
   `setupstore.New`; the page copy other than the update-check hint.

## Diagram check

Unchanged since the first round and still right: count, `409`, decode, token, fields, validate,
hash, `Run` (lock, second test, category, settings, administrator), commit, `201`, `/login`.

## Required fixes

None. Gap 1 is recommended.

## What I could not check

- No Go test was run; the database-backed tests cited were not re-read in this round.
- No frontend test was run.
- Whether the remaining notification columns also default to true was not looked up; only the
  two in migration 000042 were read.
