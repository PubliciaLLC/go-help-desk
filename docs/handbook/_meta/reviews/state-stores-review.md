---
title: "Review: state-stores"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: state-stores

Accuracy review of [[state-stores]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 22 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

Both stores, the controller, the re-authentication module and all six browser keys are as the note says, and the key table is complete (every `setItem` in the source is one of the six). One sentence about which answer the auth store takes says more than the code, and one sign-out path is missing.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The auth store holds one user or `null`, with `setUser` and `clear`; not persisted (rules 1, 2) | TRUE | `store/auth.ts`, 14 lines, no `persist`. | none |
| 2 | Sign-out: logout call, error ignored, notices cleared, return-to forgotten, store cleared, then `/login` (rule 3) | TRUE | `Layout.tsx` `handleLogout`, in that order; `auth.ts#logout` posts `/auth/local/logout`. | none |
| 3 | The theme store's seven fields (rule 4) | TRUE | `store/theme.ts` `ThemeState`: `preference`, `prefersDark`, `pending`, `saving`, `error`, `saveCount`, `labelledSwitches`. | none |
| 4 | `setPreference` applies, writes `ghd.theme`, and returns with no user (rule 5) | TRUE | `show(next)`, `writeStored(next)`, then the early return. | none |
| 5 | When the answer is the newest one sent, and the user is the same, the auth store takes the saved user (rule 6) | IMPRECISE | The test is `seq > confirmed`: the answer is taken when it is newer than any answer already taken. An older save that answers first is taken too, and is then replaced by the newer one. The rule's last sentence (an older answer does not replace a newer one) is right. | See fix 1. |
| 6 | On failure, when the preference is still the one chosen, put back `user.theme`, else the previous value; write it; set the error (rule 7) | TRUE | `const back = useAuthStore.getState().user?.theme ?? prev`, inside `if (get().preference === next)`. | none |
| 7 | The error clears after 5,000 ms unless replaced (rule 8) | TRUE | `ERROR_FOR_MS = 5000`; the timer checks `get().error === SAVE_ERROR`. A replacement with the same text is also cleared by the older timer. | none |
| 8 | `adoptServer` ignores `undefined` and ignores a value while saving (rule 9) | TRUE | Two early returns. | none |
| 9 | `adoptLocal` applies and updates the auth store's user when they differ; it does not write storage (rule 10) | TRUE | `show(p)`, then `setUser({ ...user, theme: p })`. | none |
| 10 | `setSystemDark` on mount and on every media query change (rule 11) | TRUE | `ThemeController.tsx`. | none |
| 11 | `ThemeController` wires three sources and removes all three on unmount (rule 12) | TRUE | The effect's cleanup: `unsubscribe()`, `removeEventListener('storage')`, `mq?.removeEventListener('change')`. | none |
| 12 | The re-authentication module: one pending promise, `settle` answers all and notifies; a `settle` with nothing pending does nothing (rule 14) | TRUE | `lib/reauth.ts`. | none |
| 13 | Dismissed notices: `sessionStorage`, prefix `ghd.notice-dismissed.`, key is id, severity and signature joined by a bar (rule 15) | TRUE | `noticeDismissal.ts#DISMISS_PREFIX`, `#noticeKey`. | none |
| 14 | Cleared on sign-out and on a session `401` (rule 16) | TRUE | `Layout.tsx` and `client.ts`. Also cleared by Sign out everywhere (see Gaps). | none |
| 15 | `ghd.update-notice-dismissed` in `localStorage` holds the dismissed version (rule 17) | TRUE | `InsecureConfigBanner.tsx` lines 16 to 24 and 138 (`setItem(DISMISSED_UPDATE_KEY, update.latest)`). | none |
| 16 | `ghd.admin-nav-open` is a JSON list; more than one section, or not a list, reads as nothing open (rule 18) | TRUE | `Layout.tsx#readRemembered`, `#writeRemembered`; `ADMIN_NAV_KEY` at line 113. | none |
| 17 | Return-to keys `ghd:return-to` and `ghd:return-to:at` in `sessionStorage`, 15 minutes (rule 19) | TRUE | `returnTo.ts`. | none |
| 18 | `ghd.theme` in `localStorage`, one of three values (rule 20) | TRUE | `lib/theme.ts#THEME_KEY`, `#readStored`. | none |
| 19 | Another tab clears storage (key `null`): the theme does not change (edge case 6) | TRUE | `e.key === THEME_KEY` fails for `null`. A test pins it ("is ignored when the storage was cleared (key null)"), which the note could cite. | none |
| 20 | The key table lists every browser key (Configuration) | TRUE | The six `setItem` calls outside tests are exactly these keys. No other Zustand store exists (`create` is imported in two files). | none |
| 21 | The theme save is not audited, per DESIGN.md "The choice and where it is stored" (Events and audit) | TRUE | The section reads "Not audited: it is a display preference". | none |
| 22 | DESIGN.md says a failed choice puts back "the previous value"; the code puts back the account's value (Open questions) | TRUE | DESIGN.md, "Which theme a page uses (precedence)", the bullet Choosing while signed in. Both tests named exist. A real disagreement. | none |

## Gaps a rebuilder would have to guess

- Sign out everywhere on the account page (`AccountPage.tsx`, the `revokeAllSessions` success handler) does the same tidy-up as sign-out: clears the notices, forgets the return-to memory, clears the auth store and goes to `/login`. Rules 3 and 16 and the key table name only the sidebar's sign-out.
- The key table's `Cleared by` cell for the return-to keys says `a read that is followed`. `takeReturnTo` clears whatever was stored, followed or not (unsafe or too old as well). The consent page also clears it.
- `trackLabelled` (the action that moves `labelledSwitches`) is not named.
- What `saving` is exactly: true while `pending` is above zero.
- The module-level counters `sent` and `confirmed` that order the saves are not named; rule 6 depends on them.

## Diagram check

The sequence diagram matches `setPreference`. The branch label `answer is the newest sent` has the same imprecision as rule 6.

## DESIGN.md and the code

- Confirmed disagreement. DESIGN.md, "Which theme a page uses (precedence)": on a failed save "the previous value is put back". Code: `store/theme.ts` puts back `user.theme` (the value the server last confirmed) and uses the value before the click only when there is no user. The test "puts back the last value the server confirmed, not the value before the failed click" pins the code.

## Required fixes

1. Rule 6, old: `When the answer is the newest one sent, and the signed-in user is still the same, the auth store takes the saved user.` New: `When the answer belongs to a save newer than any save already answered, and the signed-in user is still the same, the auth store takes the saved user.` Make the same change to the diagram label.
2. Add Sign out everywhere to rules 3 and 16 and to the key table (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- Test bodies in `store/theme.test.tsx` were matched by title only, except where the claim was traced in the store itself.
