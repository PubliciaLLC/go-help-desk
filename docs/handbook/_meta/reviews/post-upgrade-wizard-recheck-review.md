---
title: "Review: post-upgrade-wizard (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: post-upgrade-wizard (recheck)

Second-pass accuracy review of [[post-upgrade-wizard]] at the pinned commit, after the first
review ([[post-upgrade-wizard-review]], PASS) and a fixer. Reviewer: Fable. The one required fix
was checked in the code and the test file, and a new sample was drawn.

## Summary verdict

**PASS.** The one required fix is applied and the added citation supports its sentence. Nothing
sampled is wrong or imprecise. The claim the first round could not verify (edge case 5) is now
verified.

Counts: 15 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: 1 of
1 applied, true.

Method: code read at the worktree HEAD. No test was run. Files opened:
`frontend/src/pages/AfterUpgradePage.tsx` whole, `frontend/src/lib/afterUpgrade.ts`,
`router.tsx` (`dashboardGuard`, `afterUpgradeRoute`), `frontend/e2e/after-upgrade.spec.ts` (the
two tests cited), `backend/internal/server/handler_post_upgrade.go`, `backend/queries/users.sql`
lines 963 to 973, and the policy rows of `domain/admin/settings.go`.

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 6: the cited test pinned only the on side | citation added | Yes. `after-upgrade.spec.ts`, "with guest submission off there is no guest step, and the wizard says why": mocks `guest_submission_enabled: false`, expects "Step 1 of 5", skips four steps and expects the text "guest file uploads stay off" |

The suggested table of asserted strings was not added. It was not required.

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | The guest step exists only while the stored `guest_submission_enabled` is `true`; otherwise the last step says why (rule 6) | TRUE | `when: guestSubmissionOn` (`=== true`); `last && guestStepHidden` renders the paragraph |
| N2 | The 320 px run sends exactly three requests (edge case 5) | TRUE | `expect(patches).toEqual([{ update_check_enabled: true }, { mcp_connections_enabled: true }, { post_upgrade_130_seen: true }])` |
| N3 | The dashboard guard: return address first, administrators only, a failed read lets through (rule 3) | TRUE | `dashboardGuard`: `takeReturnTo`, the role test, `try`/`catch` around `getSettings` |
| N4 | `/after-upgrade`: `requireAdmin`, then to `/dashboard` when not wanted (rule 4) | TRUE | `afterUpgradeRoute.beforeLoad` |
| N5 | Not exactly `true` counts as not seen (rule 1) | TRUE | `settings.post_upgrade_130_seen !== true` |
| N6 | Next sends only the step's drafted keys; nothing when the patch is empty, except on the last step (rule 7) | TRUE | `move(true)`; `if (Object.keys(patch).length > 0)` |
| N7 | Skip removes the step's keys from the draft (rule 8) | TRUE | `unset(...step.keys)` |
| N8 | The seen flag rides in the last request, then `/dashboard` (rule 9) | TRUE | `if (last) patch.post_upgrade_130_seen = true` |
| N9 | The four select choices; any but the first sets all four overrides (rule 11) | TRUE | `StaffEmailStep`, `pick` |
| N10 | The connections box: disabled while `mcp_enabled` is stored `false` or the base address is unusable; an on box can be unticked (rule 12) | TRUE | `mcpOn = settings.mcp_enabled !== false`; `disabled={!on && reason !== ''}` |
| N11 | The window: 0 to 365 while typing, below 1 sent as 1 (rule 13) | TRUE | `Math.min(365, Math.max(0, ...))`, the `onBlur`, and the clamp in `move` |
| N12 | The count's conditions and pattern (rule 14) | TRUE | `CountUsersWithOldPasswordHash`; the `SELECT` is line 969 |
| N13 | The four step-up keys of edge case 6 | TRUE | `settings.go` lines 590 and 634: all four are `stepUp` |
| N14 | `post_upgrade_130_seen` is a session write (Security notes) | TRUE | `settings.go` line 630 |
| N15 | Defaults shown: 2 years and 30 days; bounds 1 to 50 and 1 to 30 (Configuration, UI) | TRUE | `ApiKeysStep`, `PasswordsStep`, the two `BoundedNumberInput` uses |

## Gap list

Unchanged from the first round: the body copy of each step, the "a mix of settings" line, that
the staff-email select reads the draft, the shared query key, and the page layout. None blocks a
rebuild of the behaviour; several strings are asserted by tests the note names.

## Diagram check

Unchanged and right.

## Required fixes

None.

## What I could not check

- No test was run.
- The screenshot against the page.
