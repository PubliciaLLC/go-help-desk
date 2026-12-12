---
title: "Review: fe-store"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: fe-store

Accuracy review of [[fe-store]] at the pinned commit. Reviewer: Fable. Not a zero-tolerance area.

## Summary verdict

**PASS WITH FIXES.**

Both stores (14 and 142 lines) were read in full. Fifteen of sixteen sampled claims are true. The count of files that import `useAuthStore` is off by one, and one rule leaves out what happens to the theme itself when a save fails.

Counts: 16 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No test was run. Numbers were recounted with `wc -l`, `find`, `ls` and `grep -c`. Files opened: `frontend/src/store/auth.ts` and `theme.ts` in full; `frontend/src/router.tsx` (`requireAuth`); `frontend/src/lib/theme.ts` (the key).

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Two stores, both zustand | Responsibility | TRUE | `create` from `zustand` in both files; the folder holds `auth.ts`, `theme.ts` and one test | none |
| 2 | `useAuthStore` holds `user`, `setUser`, `clear` | key table | TRUE | `AuthState` interface | none |
| 3 | The auth store is in memory only | key table | TRUE | no persistence middleware | none |
| 4 | `SAVE_ERROR` is "Couldn't save your appearance. Try again." | key table | TRUE | exact string | none |
| 5 | `ERROR_FOR_MS` is 5,000 | key table | TRUE | `const ERROR_FOR_MS = 5000` | none |
| 6 | `useResolvedTheme` returns `light` or `dark` | key table | TRUE | `resolve(s.preference, s.prefersDark)` | none |
| 7 | Saves are numbered so an older reply cannot overwrite a newer choice in the auth store | key table, rule 2 | TRUE | `sent`, `confirmed`, `if (seq > confirmed && ...)` | none |
| 8 | `adoptServer`, `adoptLocal`, `setSystemDark` | key table | TRUE | three actions; `adoptServer` ignores an undefined value and any value while a save is in flight | none |
| 9 | The key is `ghd.theme` in `localStorage`, read on start | Data | TRUE | `THEME_KEY = 'ghd.theme'`; `preference: initialPreference(readStored())` | none |
| 10 | The guards call `getMe` only when the store has no user | Data | TRUE | `requireAuth`: `if (user) return` | none |
| 11 | Rule 1: `clear` sets the user to null; `AccountPage.tsx` and `ConnectPage.tsx` use it | Rules | TRUE | `AccountPage.tsx` line 668, `ConnectPage.tsx` line 178 | none |
| 12 | Rule 3: another tab's change is followed without a write-back and without a request | Rules | TRUE | `adoptLocal` calls `show` only; it also aligns the `theme` on this tab's copy of the user | none |
| 13 | Rule 4: a failed save shows `SAVE_ERROR` for `ERROR_FOR_MS` | Rules | TRUE | true for the usual case; see the gap list for the condition and the revert | none |
| 14 | "Twenty frontend source files import `useAuthStore` (counted with `grep -l`, excluding tests)" | Who calls it | IMPRECISE | `grep -l` finds 20 non-test files that CONTAIN the name. One is `store/auth.ts`, which defines it. Nineteen import it | see fix 1 |
| 15 | `ThemeController.tsx` and `ThemeSwitch.tsx` are the only non-test files that use `useThemeStore` | Who calls it | TRUE | `grep -l`: those two and the defining file | none |
| 16 | `auth.ts` has no test file in the folder | Tests | TRUE | the folder has `theme.test.tsx` only | none |

## Gaps a rebuilder would have to guess

- What a failed save does to the theme: it puts back the value the server last confirmed (`user.theme`, else the previous choice), writes that to `localStorage`, and only then shows the error. And only if the person has not chosen again since. The note states the message and not the revert.
- A choice by a signed-out person is applied and stored in the browser and no request is sent.
- The precedence rules are in the comment at the top of `theme.ts` (the account's value wins when signed in; signing out changes nothing). One sentence in the note would carry them.
- The store also holds `saving`, `saveCount` and `labelledSwitches`, which the switch components read.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

Sampled citations support their sentences. `ERROR_FOR_MS` is not exported; the citation resolves because the constant is declared at the top level.

## Open questions in the note

The one open question is real (the store is not persisted, and no DESIGN section says a reload re-reads the account).

## Required fixes

1. Who calls it (claim 14).

Old:

````text
- Twenty frontend source files import `useAuthStore` (counted with `grep -l`, excluding tests).
````

New:

````text
- Nineteen frontend source files import `useAuthStore` (`grep -l`, excluding tests and the file that defines it).
````

2. Rule 4: add the revert.

Old:

````text
4. A save that fails shows `SAVE_ERROR` for `ERROR_FOR_MS`.
````

New:

````text
4. A save that fails puts back the theme the account last confirmed, writes it to `localStorage`, and shows `SAVE_ERROR` for `ERROR_FOR_MS`. It does none of this if the person has made a newer choice since; that choice has its own save.
````

## What could not be checked

No test was run. `theme.test.tsx` was not read.
