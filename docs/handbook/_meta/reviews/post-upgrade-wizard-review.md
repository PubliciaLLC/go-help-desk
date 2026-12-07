---
title: Review of post-upgrade-wizard
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review of post-upgrade-wizard

Accuracy review of [[post-upgrade-wizard]] at the pinned commit. Reviewer: Fable. Every numbered
rule and edge case was checked against the page, the router and the one backend route.

## Summary verdict

**PASS.** No WRONG claim and no material imprecision. One citation supports only half of its
rule (rule 6). The step order, what each step sends, what Skip drops, the seen flag in the last
request, the two guards and the count query all match the code.

Counts: 39 claims checked (16 rules, 7 edge cases, 2 data rows, 5 REST rows, 3 UI bullets,
1 events paragraph, 3 security notes, 2 open questions), 0 wrong, 1 imprecise, 1 unverifiable.

Method: read `frontend/src/pages/AfterUpgradePage.tsx` whole, `frontend/src/lib/afterUpgrade.ts`,
`router.tsx` (`requireAdmin`, `dashboardGuard`, `afterUpgradeRoute`), the reauth interceptor in
`frontend/src/api/client.ts`, `backend/internal/server/handler_post_upgrade.go`,
`backend/queries/users.sql` line 963 to 973, the admin router, `setupstore.Store.Run`, the titles
and several bodies in `after-upgrade.test.tsx`, `router.after-upgrade.test.tsx` and
`e2e/after-upgrade.spec.ts`, and the backend tests in `update_check_test.go`. No test was run:
the backend ones need the shared database, and the frontend suites were out of scope.

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Rule 1: wanted while the flag is not exactly `true` | TRUE | `needsAfterUpgrade`: `settings.post_upgrade_130_seen !== true` | none |
| 2 | Rule 2: setup writes the flag; an upgraded install has no row | TRUE | `Store.Run`; `TestUpgradedInstall_HasNotBeenAsked`; no migration names the key (grep) | none |
| 3 | Rule 3: only the dashboard redirects; return address first; administrators only; a failed read lets through | TRUE | `dashboardGuard` in that order, `try`/`catch` returns | none |
| 4 | Rule 4: `/after-upgrade` guard | TRUE | `afterUpgradeRoute.beforeLoad` | none |
| 5 | Rule 5: six steps and their keys, in order | TRUE | `STEPS` array; five titles in the unit test, six in the second e2e test | none |
| 6 | Rule 6: guest step only while guest submission is on; otherwise the last step says why | IMPRECISE (citation) | True: `when: guestSubmissionOn`, `guestStepHidden`. The cited test "does not mention it when guest submission is on" pins the on side only | see Required fixes 1 |
| 7 | Rule 7: Next sends the step's drafted keys; nothing when no edit, except on the last step | TRUE | `move(true)`; the request is skipped when the patch is empty | none |
| 8 | Rule 8: Skip drops the step's keys from the draft | TRUE | `unset(...step.keys)` | none |
| 9 | Rule 9: the flag rides in the last request; then `/dashboard` | TRUE | `if (last) patch.post_upgrade_130_seen = true` | none |
| 10 | Rule 10: a refusal shows in `role="alert"` and stays | TRUE | `setError(extractError(err)); return` | none |
| 11 | Rule 11: four select choices; any but the first sets all four overrides | TRUE | `StaffEmailStep`, `pick` | none |
| 12 | Rule 12: box disabled while `mcp_enabled` is stored `false` or the base address is unusable; an on box can be unticked | TRUE | `disabled={!on && reason !== ''}`; `mcpOn = settings.mcp_enabled !== false` | none |
| 13 | Rule 13: count and email status; 0 to 365 while typing, below 1 sent as 1 | TRUE | `PasswordsStep` `onChange`, `onBlur`; the clamp in `move` | none |
| 14 | Rule 14: the count's conditions and pattern | TRUE | `CountUsersWithOldPasswordHash`, the `SELECT` is line 969 | none |
| 15 | Rule 15: the three extra reads are optional | TRUE | `retry: false`, values passed as possibly undefined | none |
| 16 | Rule 16: one `h2`, focus moves, live "Step N of M" | TRUE | `headingRef`, `useEffect`, `aria-live="polite"` | none |
| 17 | Edge case 1: five skips, one request with only the flag | TRUE | unit test body read | none |
| 18 | Edge case 2: ticked box then Skip sends only the flag | TRUE (title matched, body lines 300 to 309 read) | `after-upgrade.test.tsx` | none |
| 19 | Edge case 3: tab closed part-way, wizard returns | TRUE | nothing writes the flag before the last step; the question callout is right | none |
| 20 | Edge case 4: fresh install is not redirected | TRUE | router test title | none |
| 21 | Edge case 5: 320 px, three requests | UNVERIFIABLE | the e2e file has the assertions (`patches` compared at line 116) but the expected list was not read in full and the test was not run | none |
| 22 | Edge case 6: four step-up keys; the client retries once | TRUE | all four are in `StepUpKeys`; `client.ts` interceptor sets `_reauthRetried` | none |
| 23 | Edge case 7: the route guard throws on a failed read | TRUE | no `try` around `getSettings()` in `afterUpgradeRoute` | none |
| 24, 25 | Data rows: `settings`, `users` columns | TRUE | the count reads `deleted_at`, `disabled`, `service_account`, `role`, `password_hash` | none |
| 26 | Data: migrations 000052, 000067, 000044 | TRUE | grep of the three files | none |
| 27 to 31 | REST rows (five) | TRUE | `RouteCaps` rows 257, 261, 262, 263; the post-upgrade group carries `RequireResource(ResourceSettings)` under the admin router | none |
| 32 to 34 | UI bullets | TRUE | `h1` text, `max-w-lg`, Back disabled at index 0, Finish on the last step; bounds 1 to 50 and 1 to 30 | none |
| 35 | Events: none of its own | TRUE | the page only calls `updateSettings` | none |
| 36 to 38 | Security notes (three) | TRUE | `post_upgrade_130_seen` is a session row; machine refusal is the PATCH's | none |
| 39 | Open questions (two) | REAL | the draft is never cleared after a save; the route guard has no catch | none |

## Gaps (what a rebuilder would have to guess)

1. The body copy of each step. The note gives the titles, the select choices and two defaults,
   but not the paragraphs ("New in 1.3.0 ...", "Currently: ..."), the labels of the checkboxes,
   or the two disabled reasons of the connections step. Several are asserted by tests (for
   example "Off by default after an upgrade; people cannot connect assistants until you turn
   this on." and "12 accounts are still on an old password."), so a rebuild from the note alone
   would fail them.
2. The "Currently" line of the staff-email step: "a mix of settings" when the four stored values
   differ, and a missing value read as `user`. Not stated.
3. The staff-email select reads the draft, not the stored value, so it starts at "Leave as it
   is" even when all four are stored `off`. Stated only as a side effect of rule 11.
4. `getSettings` is the cached query key `['admin', 'settings']` and is invalidated after each
   save; the next step's "Currently" line depends on it.
5. The wizard is a page outside the app layout (`min-h-dvh`, centred card). The note says "a
   card of at most `max-w-lg`" only.

## Disagreements between DESIGN.md and the code that I confirm

- DESIGN says only that the dashboard guard lets a failed settings read through. The
  `/after-upgrade` guard throws on the same failure (edge case 7, open question 1). Confirmed.
- DESIGN does not say that a saved step's keys are sent again after Back then Next (open
  question 2). Confirmed: `draft` keeps the keys.

## Diagram check

The state diagram matches `dashboardGuard` and `move`: the wizard is entered only by an
administrator whose flag is not `true`; Next and Skip advance, Back returns, a refused PATCH
stays, the last step carries the seen flag and leaves. The edge "Dashboard to end: read fails"
is right for the dashboard guard only, which is what the caption says.

## Required fixes

1. Rule 6: add a citation for the off side. The e2e test
   `frontend/e2e/after-upgrade.spec.ts`, title "with guest submission off there is no guest
   step, and the wizard says why", pins it. (The unit test is parameterised: "is not a step
   while guest submission is %s, and the wizard says why".)
2. Suggested, not required: add gap 1 as a short table of the asserted strings, or name the
   tests that assert them.

## What I could not check

- No test was run.
- The e2e expectations (claim 21).
- The screenshot against the page.
