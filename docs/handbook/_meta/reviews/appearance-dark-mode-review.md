---
title: "Review: appearance-dark-mode"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: appearance-dark-mode

Accuracy review of [[appearance-dark-mode]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. The theme store, the controller, the pure rules and the pre-paint script were read in full.

## Verdict

**PASS WITH FIXES.** 31 claims checked: 0 wrong, 2 imprecise, 0 unverifiable.

Where the preference is stored (the `users.theme` column and the one `localStorage` key) and every precedence rule are as the note says. The two fixes are a line citation that lands in another query, and one label in the second diagram.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `users.theme` is `text NOT NULL DEFAULT 'device'` with `users_theme_valid`; migration 000071 line 15; the down step drops the column (Data) | TRUE | `000071_user_theme.up.sql` lines 15 to 16; `000071_user_theme.down.sql` line 3 (`DROP COLUMN IF EXISTS theme`). | none |
| 2 | Valid only as exactly `light`, `dark`, `device`; refused before the store (rule 1) | TRUE | `user.go#Theme.Valid`; `Service.SetTheme` returns `ErrInvalidTheme` before `store.SetTheme`. | none |
| 3 | Body through the strict reader; missing, null, non-string or unknown value is `400 invalid_theme` with the quoted message (rule 2) | TRUE | `handleUpdateAppearance`: `decodeJSON` into a raw `theme`, then `json.Unmarshal` to a string and `Valid()`; `ErrInvalidTheme` text is "theme must be light, dark or device". | none |
| 4 | `SetUserTheme` writes `theme` only, skips deleted accounts; no row is `ErrNotFound`; answer is the `/me` view read after the write (rule 3) | TRUE | `users.sql` line 235 (`UPDATE users SET theme = ... WHERE id = ... AND deleted_at IS NULL`, `:execrows`); `userstore.go#Store.SetTheme` (`n == 0`); the handler calls `GetByID` then `meView`. | none |
| 5 | Every role; `RequireRole(admin, staff, user)`, `DenyMachineCredentials`, `RequireMFA` (rule 4) | TRUE | `routes.go#meRouter`: line 516, the group at 526, the inner `RequireMFA` group holding `r.Patch("/appearance", ...)`. `TestMe_AppearanceRequiresMFA` asserts `403`. | none |
| 6 | `theme` is a field of the user object; new accounts answer `device` (rule 6) | TRUE | `user.go` line 77 (`json:"theme"`); `service.go` line 277 (`Theme: ThemeDevice`). | none |
| 7 | Admin user responses carry no `theme` (rule 7) | TRUE | `adminUserSummary` has no such field (its comment names B-01). The `spec:` citation is right: the B-01 sentence is under "A credential's life follows its owner's (C-03, F5)". | none |
| 8 | An administrator cannot write the theme; "the whole-row `UpdateUser` statement does not name the column" cited at `users.sql:222` (rule 8) | IMPRECISE (citation) | The claim is true: `UpdateUser` (name at line 57, statement at lines 63 to 70) sets nine columns and not `theme`. Line 222 is a comment inside `UpdateUserProfile` (name at line 207), a different query. | `users.sql:222` -> `users.sql:63` |
| 9 | Storage wrapper: throwing or missing storage, or another value, reads as nothing; a throwing write is ignored (rule 9) | TRUE | `theme.ts#readStored`, `#writeStored`, `#defaultStorage`. | none |
| 10 | Before the account is known: stored value, else `device` (rule 10) | TRUE | `initialPreference(readStored())` in the store's initial state. | none |
| 11 | Account known: adopted on mount and when the user's id or theme changes; a user with no `theme` changes nothing (rule 11) | TRUE | `ThemeController`: `adoptServer(user?.theme)` on mount and in the subscription, on `id` or `theme` change only; `adoptServer(undefined)` returns. | none |
| 12 | An account value arriving while a save is in flight is ignored (rule 12) | TRUE | `adoptServer`: `if (get().saving) return`. | none |
| 13 | Sign-out changes nothing (rule 13) | TRUE | On sign-out the subscription calls `adoptServer(undefined)`, which returns. | none |
| 14 | Signed out: apply, store, send nothing (rule 14) | TRUE | `setPreference` returns after `writeStored` when there is no user. | none |
| 15 | Signed in: the success and failure rules, the 5 seconds, the message (rule 15) | TRUE | `setPreference`: `seq > confirmed && user?.id === saved.id`; in `catch`, only when `get().preference === next`, back to `user?.theme ?? prev`; `ERROR_FOR_MS = 5000`; `SAVE_ERROR` text as quoted. | none |
| 16 | `storage` event: adopted without a request or a write; updates this tab's user copy (rule 16) | TRUE | `onStorage` (`e.key === THEME_KEY && isPreference(e.newValue)`); `adoptLocal` calls `show` and `setUser({...user, theme: p})`, and never `writeStored`. | none |
| 17 | Device follows the system live (rule 17) | TRUE | `mq.addEventListener('change', ...)` calls `setSystemDark`, which re-resolves the unchanged preference. | none |
| 18 | `applyTheme`: `dark` class, `color-scheme` meta, first `theme-color` meta `#101828` in dark; in light the last meta's content when there are two, else `#ffffff` (rule 18) | TRUE | `theme.ts#applyTheme`, `THEME_COLOR`; `theme-init.js` holds the same rule. See observation 1 below. | none |
| 19 | Transitions off for one frame, only when the class changes (rule 19) | TRUE | `applyTheme` sets `data-theme-switching` inside the `contains('dark') !== dark` branch and removes it in a `requestAnimationFrame`; `index.css` lines 286 to 288 hold the rule. | none |
| 20 | Two variants; the labelled one's sentence (rule 20) | TRUE | `ThemeSwitch.tsx`; `AppearanceSection.tsx` line 17. | none |
| 21 | `PUBLIC_PATHS`, the ten entries, `/g/` prefix, trailing slash ignored (rule 21) | TRUE | `publicPaths.ts`. | none |
| 22 | Native radio group, hidden legend, own group name per instance (rule 22) | TRUE | `fieldset`, `legend.sr-only` "Appearance", `name = useId()`, `title={label}`. | none |
| 23 | "Saved." for 3 seconds; announcing left to the labelled switch (rule 23) | TRUE | `SAVED_FOR_MS = 3000`; `aria-live` only when `labelled || !labelledElsewhere`; `border-danger-border` and `title` on an icon switch with an error. | none |
| 24 | 28 × 28 px; 44 px tall and 32 px wide on a coarse pointer (rule 24) | TRUE | `h-7 w-7 ... pointer-coarse:h-11 pointer-coarse:w-8`; checked state adds `border-ring`, `bg-selected`, `text-selected-fg`. | none |
| 25 | Token counts: 70 on `:root`, 51 on `.dark`, 69 `--color-*` (rule 25) | TRUE | Counted again with `awk` over `index.css`: 70, 51, 69. `@custom-variant dark (&:where(.dark, .dark *))` is line 9. | none |
| 26 | Guard: at most 8 exemptions, reason of at least 10 characters (rule 27) | TRUE | `theme-colours.test.ts`: `MAX_THEME_OK = 8`; `ESCAPE = /theme-ok:\s*(\S.{9,})/`. | none |
| 27 | Contrast test skips four pairs in light (rule 28) | TRUE | `NOT_IN_LIGHT` holds `fg-faint|muted`, `danger-fg|muted`, `success-fg|muted`, `fg-faint|selected`. | none |
| 28 | Chart tones: 600 shades in light (gray 500), 400 in dark (rule 30) | TRUE | `index.css` lines 106 to 110 and 175 to 179; `tones.ts#TONE_CLASS`. | none |
| 29 | `withLightTheme` (rule 31) | TRUE | `theme.ts#withLightTheme`: sets `data-theme-switching`, removes `dark`, runs `fn`, restores in `finally`. | none |
| 30 | Capability cell `AccountAppearance` (Interfaces) | TRUE | `capability/table.go`: `row("", sessionAction, no, no, sess, sess, sess, sess)`; `routes.go` maps `PATCH /api/v1/me/appearance` to it. OpenAPI has `updateAppearance`. | none |
| 31 | Second diagram: "Q-->>T: subscription: theme unchanged, saving, ignored" | IMPRECISE | When `setUser(saved)` runs, the auth store's `user.theme` does change (from the old account value to the saved one), so the subscription does call `adoptServer`; it is ignored only because `saving` is still true. "theme unchanged" says the opposite of why the call happens. | "subscription: adoptServer called, a save is still pending, ignored" |

Edge cases 1 to 5 were checked against the handler and the test names (`TestMe_AppearanceRefusesWhatIsNotATheme`, `TestMe_AppearanceRefusesABodyItDoesNotRead` with its "a JSON body is required" assertion, `TestTheme_SetOnAMissingAccountIsNotFound`, `TestTheme_AWholeRowUpdateLeavesItAlone`); all exist and say what the note says.

## Diagrams

1. State diagram: matches the store. It leaves out that a `storage` event is also adopted while signed out (`Stored --> Stored`); the code does not check for a user. Minor.
2. Sequence diagram: right order; one label is wrong (claim 31).

The precedence table under the checklist matches the store row by row.

## Observations (not errors in the note)

1. Rule 18 says `theme-init.js` "applies the same rules before the bundle loads". The script's rule is the same text, but it runs as a classic script placed before the `ghd:head` block in `index.html`, so the server's second `theme-color` meta is not in the document yet when it runs. In light, with an uploaded icon, the first meta stays `#ffffff` until `ThemeController` mounts and `applyTheme` runs. This belongs in [[theme-and-no-flash]]; it is recorded here so that note's reviewer sees it.

## Gaps a rebuilder would have to guess

1. A failed save while signed in is retried by nothing: the store does not resend. Stated only by omission.
2. `pending` counts saves in flight and `saving` stays true until all have answered; rule 12 depends on this and the note does not say that two overlapping saves keep the guard up until the second answers.
3. The store's `setSystemDark` runs once on mount with the current system value.

## Open questions in the note

All real, and the DESIGN text is as quoted: "in the administrator's user views (read-only there)"; "`PATCH /admin/users/{id}` does not read the field"; "the previous value is put back"; "Targets are 28 px (44 px on a coarse pointer". `docs/upgrade-notes-1.3.0.md` does say both things about the admin views (the API bullet under dark mode, and the beta-only bullet that the view no longer returns `theme`). The guard gap (a hex colour followed by `_`) was confirmed at `IconSection.tsx` line 58.

## Required fixes

1. Rule 8: `(src: backend/queries/users.sql:222)` -> `(src: backend/queries/users.sql:63)`.
2. Second diagram, old: `Q-->>T: subscription: theme unchanged, saving, ignored` -> new: `Q-->>T: subscription: adoptServer called, a save is still pending, ignored`.

## What I could not check

- No database-backed test was run; the server tests were read.
- The full list of what the colour guard matches (rule 27) and the token family list (rule 26) were read against the test and the stylesheet in part, not token by token.
- The Playwright tests were not run.
