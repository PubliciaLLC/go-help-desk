---
title: "Review: appearance-dark-mode (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: appearance-dark-mode (recheck)

Second-pass accuracy review of [[appearance-dark-mode]] at the pinned commit, after the first
review ([[appearance-dark-mode-review]], PASS WITH FIXES) and a fixer. Reviewer: Fable. Each
first-round finding was checked in the code, and a new sample was drawn, weighted to the text the
fixer added.

## Summary verdict

**PASS.** Both required fixes are applied and true. The three first-round gaps the fixer wrote
into rules 12, 15 and 17 are true as written. Nothing sampled is wrong or imprecise.

Counts: 15 new claims checked, 0 wrong, 0 imprecise, 0 unverifiable. First-round findings: 2 of
2 applied, 2 true.

Method: code read at the worktree HEAD. No test was run. Files opened:
`frontend/src/store/theme.ts` whole, `frontend/src/components/theme/ThemeController.tsx` whole,
`backend/queries/users.sql` lines 55 to 72 and 230 to 238, `handler_me.go`
(`handleUpdateAppearance`), `respond.go` (`readJSON`, `emptyJSON`, `refuseJSON`), `routes.go`
(the `/me` group around the appearance route).

## First-round findings

| # | First-round finding | State now | Is the fix true in the code? |
|---|---|---|---|
| 1 | Rule 8: the line citation landed in another query | `users.sql:63` | Yes. `UpdateUser` is named at line 57 and its `UPDATE users` is line 63; its `SET` list (lines 64 to 69) has nine columns and no `theme` |
| 2 | Second diagram: "theme unchanged, saving, ignored" | relabelled | Yes. `setUser(saved)` changes `user.theme`, so the subscription calls `adoptServer`; `saving` is still true because the `finally` block has not run, so `adoptServer` returns |

## New sample

| # | Claim (location) | Verdict | Evidence |
|---|---|---|---|
| N1 | `saving` stays true while any save is in flight; two overlapping saves keep the guard up until the second answers (rule 12) | TRUE | `pending + 1, saving: true` on send; `saving: s.pending - 1 > 0` in `finally` |
| N2 | A failed save is not sent again (rule 15) | TRUE | the `catch` block shows the old value and the error; no second `updateAppearance` call |
| N3 | On failure the page returns to the auth store's `user.theme`, else the value before the click, only when the failed choice is still current (rule 15) | TRUE | `if (get().preference === next) { const back = user?.theme ?? prev ...` |
| N4 | On success the answer replaces the user unless a newer save was confirmed or the user changed (rule 15) | TRUE | `seq > confirmed && user?.id === saved.id` |
| N5 | The error clears after 5 seconds (rule 15) | TRUE | `ERROR_FOR_MS = 5000`, and only when the error is still `SAVE_ERROR` |
| N6 | `setSystemDark` runs once on mount (rule 17) | TRUE | `setSystemDark(systemPrefersDark())` is the first call in the effect |
| N7 | An update of the same user with the same theme does not re-apply it (rule 11) | TRUE | the subscription calls `adoptServer` only when the id or the theme differs |
| N8 | A user object without `theme` changes nothing (rule 11) | TRUE | `if (theme === undefined) return` |
| N9 | Signed out: apply, store, send nothing (rule 14) | TRUE | `if (!useAuthStore.getState().user) return` after `writeStored` |
| N10 | A `storage` event is adopted without a write and updates the user copy; a null key or an unknown value is ignored (rule 16) | TRUE | `e.key === THEME_KEY && isPreference(e.newValue)`; `adoptLocal` calls `show` and `setUser`, never `writeStored` |
| N11 | No body, white space only, malformed JSON or bytes after the object are `400 bad_request`; another key is `400 unknown_field` (rule 2) | TRUE | `readJSON`: the leading white-space loop ends in `emptyJSON`; `DisallowUnknownFields`; a second `Decode` that is not `EOF` is "unexpected data after the JSON body" |
| N12 | A missing, null, non-string or unknown `theme` is `400 invalid_theme` (rule 2) | TRUE | the raw member unmarshalled into a string; a null leaves it empty; `Theme("").Valid()` is false |
| N13 | `SetUserTheme` writes `theme` only and leaves `updated_at` (rule 3) | TRUE | `UPDATE users SET theme = ... WHERE id = ... AND deleted_at IS NULL`, line 235, `:execrows` |
| N14 | The answer is the `/me` view read after the write (rule 3) | TRUE | `SetTheme`, `GetByID`, `meView` |
| N15 | First diagram: a failure restores the last confirmed value with the error for 5 seconds | TRUE | as N3 and N5 |

## Gap list

1. Rule 2 does not name `415 unsupported_media_type` for a body that is not sent as
   `application/json` (`readJSON` tests the content type after the empty-body test). Minor:
   [[errors-and-envelope]] owns the reader.
2. From the first round, still for [[theme-and-no-flash]]: `theme-init.js` runs before the
   server's second `theme-color` meta is in the document.

## Diagram check

Both diagrams match the store and the controller. The first still leaves out that a `storage`
event is adopted while signed out as well; minor.

## Required fixes

None.

## What I could not check

- No test was run.
- Rules 20 to 34 (the switch, the tokens, the guard, charts and screenshots) were not re-read in
  this round; the fixer did not change them and the first review found them true.
