---
title: State stores and browser storage
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/src/store/**
  - frontend/src/lib/reauth.ts
  - frontend/src/lib/noticeDismissal.ts
  - frontend/src/lib/returnTo.ts
  - frontend/src/lib/theme.ts
  - frontend/src/components/theme/ThemeController.tsx
  - frontend/src/components/Layout.tsx
  - frontend/src/components/InsecureConfigBanner.tsx
  - frontend/src/store/theme.test.tsx
design_sections:
  - Which theme a page uses (precedence)
migrations: []
openapi_tags: []
aliases: [zustand stores, browser storage, ghd keys]
---
# State stores and browser storage

The page keeps its state in four places: two Zustand stores (the signed-in user and the theme), one module-level request for re-authentication, and the React Query cache for server answers. Some state also lives in the browser's `localStorage` and `sessionStorage`. This note lists each holder, what it keeps, and what clears it. Server data is covered in [[api-client-and-data]]; the theme's rules in [[theme-and-no-flash]].

**Spec:** the theme precedence rules are in `DESIGN.md`, section "Which theme a page uses (precedence)". The other holders are not described in DESIGN.md. DESIGN.md wins on conflict.

## Scope

In: the auth store, the theme store and its controller, the re-authentication module, the browser storage keys, and what clears each.
Out: the settings draft, a React hook that holds unsaved edits ([[settings-shell-and-drafts]]); the return-to rules ([[routing-and-guards]]); the notices shown by the banner ([[ui-components]]).

## Concepts

- **Store**: a Zustand store created with `create`. Components read it with a selector and write it with its actions. See [[glossary]].
- **Holder**: any place that keeps state between renders: a store, a module variable, a query cache entry, or browser storage.
- **Server-confirmed value**: the theme last saved by the server, which the account's `theme` field carries.

## Data

Not applicable: no database tables. The holders below are browser-side only.

## Rules

1. The auth store holds one user object, or `null`. Its actions are `setUser` (replace the user) and `clear` (set `null`). (src: frontend/src/store/auth.ts#useAuthStore)
2. The auth store is not persisted. It starts as `null` on every page load, and the first guard that needs a user calls `GET /me` and stores the answer. (src: frontend/src/store/auth.ts#useAuthStore) (src: frontend/src/router.tsx#requireAuth)
3. Sign-out calls `POST /auth/local/logout`. If the call fails, nothing is cleared, the person stays where they are and reads "Sign-out could not be confirmed, so you may still be signed in here. Try again.", because the server may still hold the session. If it succeeds, it clears the dismissed notices, forgets the return-to memory, clears the auth store and then sets the window location to `/login`. (src: frontend/src/components/Layout.tsx#Layout) (src: frontend/src/api/auth.ts#logout) Sign out everywhere, on the account page, does the same after its revoke call succeeds (`frontend/src/pages/AccountPage.tsx`): it clears the dismissed notices, forgets the return-to memory, clears the auth store and sets the window location to `/login`.
4. The theme store holds the person's choice (`preference`: `light`, `dark` or `device`), the browser's dark preference (`prefersDark`), the number of saves in flight (`pending`), a flag for `saving`, the error text, a counter of successful saves (`saveCount`), and a counter of labelled switches on the page (`labelledSwitches`). (src: frontend/src/store/theme.ts#useThemeStore)
5. `setPreference` applies the choice at once, writes it to `ghd.theme`, and returns when there is no signed-in user. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"applies and remembers the choice, and sends nothing")
6. When a user is signed in, `setPreference` sends `PATCH /me/appearance`. When the answer belongs to a save newer than any save already answered, and the signed-in user is still the same, the auth store takes the saved user. An older answer does not replace a newer one. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"leaves the auth store with the newest saved theme when the answers arrive out of order")
7. When the save fails and the preference is still the one that was chosen, `setPreference` puts back the server-confirmed theme (`user.theme`, or the previous value when there is no user), writes it, and sets the error text. A newer choice that was made since keeps its own save. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"puts back the last value the server confirmed, not the value before the failed click")
8. The error text clears by itself after 5,000 ms (`ERROR_FOR_MS`), unless a new error has replaced it. (src: frontend/src/store/theme.ts#SAVE_ERROR) (test: frontend/src/store/theme.test.tsx#"forgets the error by itself after five seconds")
9. `adoptServer` ignores an `undefined` theme (an older server, or signed out). It also ignores a value while a save is in flight, so a stale `/me` answer does not overwrite the choice being saved. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"does not let an older /me answer overwrite a choice that is still being saved")
10. `adoptLocal` applies a theme that another tab stored, and writes it into the auth store's user when they differ, so a later unrelated change to the user does not put back an older value. (src: frontend/src/store/theme.ts#useThemeStore) (test: frontend/src/store/theme.test.tsx#"is followed without a request or a write")
11. `setSystemDark` records the browser's dark preference and applies the resolved theme again. It is called on mount and on every change of the `prefers-color-scheme` media query. (src: frontend/src/store/theme.ts#useThemeStore) (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (test: frontend/src/store/theme.test.tsx#"follows the system live while the preference is device")
12. `ThemeController` connects three sources to the store: the auth store (when the user id or the theme changes), the `storage` event for `ghd.theme` in other tabs, and the media query. It removes all three on unmount. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController) (test: frontend/src/store/theme.test.tsx#"stops listening when the controller unmounts")
13. `useResolvedTheme` returns `light` or `dark` for code that draws its own colours, such as the admin status colours. (src: frontend/src/store/theme.ts#useResolvedTheme)
14. The re-authentication module keeps one pending request. Every caller that asks while it is pending waits on the same promise. `settle` answers them all and notifies the subscribers. A `settle` with nothing pending does nothing. It is a plain module, not a store, because the API interceptor has no component to hold it. (src: frontend/src/lib/reauth.ts#reauth) (test: frontend/src/lib/reauth.test.ts#"is one pending promise however many ask") (test: frontend/src/lib/reauth.test.ts#"ignores a settle with nothing pending")
15. The dismissed notices are kept in `sessionStorage` under keys that start with `ghd.notice-dismissed.`. A notice's key is its id, severity and signature joined by `|`, so a notice that gets worse comes back. (src: frontend/src/lib/noticeDismissal.ts#noticeKey) (src: frontend/src/lib/noticeDismissal.ts#storeDismissal) (test: frontend/src/lib/noticeDismissal.test.ts#"stores, reads and clears only its own keys")
15a. Two of the notices keep a signature that holds what the administrator can fix: `oidc-issuer-http` (an enabled OIDC configuration whose stored issuer is not https; the signature is the problem name `http_url`) and `oidc-redirect-url` (a stored OIDC redirect URL that is not the one `BASE_URL` gives; the signature is the stored and the expected address joined by `|`). So a dismissed redirect notice comes back when either address changes. The redirect notice's one button, "Use this instance's address", saves `oidc_redirect_url` as an empty string with `PATCH /admin/settings` and then asks the warnings again. (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (src: frontend/src/components/InsecureConfigBanner.tsx#OIDCRedirectNotice) (test: frontend/src/components/InsecureConfigBanner.oidc.test.tsx#"names an issuer that is not https and what to do") (test: frontend/src/components/InsecureConfigBanner.oidc.test.tsx#"shows the stored and the expected redirect URL as text")
16. The dismissed notices are cleared on sign-out, on Sign out everywhere (rule 3), and on a session `401`. (src: frontend/src/lib/noticeDismissal.ts#clearDismissedNotices) (test: frontend/src/api/client.test.ts#"clears hidden server notices on 401, before the redirect") (test: frontend/src/components/Layout.logout-notices.test.tsx#"clears hidden server notices")
17. The update notice's dismissal is kept in `localStorage` under `ghd.update-notice-dismissed`, holding the version that was dismissed, so the notice returns with the next release. Storage that refuses reads as nothing dismissed. (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (src: frontend/src/components/InsecureConfigBanner.tsx#readDismissedUpdate)
18. The admin menu's open state is kept in `localStorage` under `ghd.admin-nav-open` as a JSON list of ids: `admin` and `system`, the one section left after #594. Anything that is not a list reads as nothing open; the ids `people`, `tickets` and `integrations`, stored by earlier builds, are ignored and the rest of the list is kept. (src: frontend/src/components/Layout.tsx#readRemembered) (src: frontend/src/components/Layout.tsx#writeRemembered)
19. The return-to memory is in `sessionStorage` under `ghd:return-to` and `ghd:return-to:at`, and lasts 15 minutes. (src: frontend/src/lib/returnTo.ts#rememberReturnTo) (src: frontend/src/lib/returnTo.ts#RETURN_TO_TTL_MS) (see [[routing-and-guards]] for the rules)
20. The theme choice is kept in `localStorage` under `ghd.theme`. It holds one of the three values; anything else reads as no choice. (src: frontend/src/lib/theme.ts#readStored) (src: frontend/src/lib/theme.ts#THEME_KEY) (test: frontend/src/lib/theme.test.ts#"uses the key ghd.theme")

## Edge cases

1. Storage refuses to read: the theme falls back to `device`, and nothing is written. (src: frontend/src/lib/theme.ts#readStored) (test: frontend/src/lib/theme.test.ts#"reads nothing when the storage refuses")
2. Storage refuses to write: the choice still applies to the open page. (test: frontend/src/store/theme.test.tsx#"still applies when storage refuses the write")
3. The stored value is not one of the three: the first preference is `device`. (test: frontend/src/store/theme.test.tsx#"is device when the stored value is not one of the three")
4. An answer that arrives after the person has signed out does not put a user back into the auth store. (test: frontend/src/store/theme.test.tsx#"does not put a signed-out user back when an answer arrives after sign-out")
5. Another tab stores a value that is not one of the three: it is ignored. (test: frontend/src/store/theme.test.tsx#"is ignored when the value is not one of the three")
6. Another tab clears the storage (the event has key `null`): the controller does not change the theme. (src: frontend/src/components/theme/ThemeController.tsx#ThemeController)
7. A saved theme and an unrelated change to the same user: the theme another tab chose is kept. (test: frontend/src/store/theme.test.tsx#"does not undo a theme another tab chose")
8. Two saves overlap and the first to answer is the older one: the auth store takes the newer answer. (test: frontend/src/store/theme.test.tsx#"leaves the auth store with the newest saved theme when the answers arrive out of order")
9. A remembered admin menu list from a build that stored the old section ids (`people`, `tickets`, `integrations`) keeps what is still an id (`admin`, `system`) and ignores the rest. (src: frontend/src/components/Layout.tsx#readRemembered)
10. A dismissed notice is shown again when its signature changes. (src: frontend/src/lib/noticeDismissal.ts#noticeKey) No test pins a changed signature; the key is pinned only by the storage test.

## Flows

```mermaid
sequenceDiagram
    participant U as Person
    participant T as useThemeStore
    participant W as localStorage ghd.theme
    participant A as useAuthStore
    participant S as PATCH /me/appearance
    U->>T: setPreference("dark")
    T->>T: show(dark): preference and applyTheme
    T->>W: writeStored("dark")
    alt no signed-in user
        T-->>U: done (nothing sent)
    else signed in
        T->>S: updateAppearance("dark")
        alt answer belongs to a save newer than any answered
            S-->>T: saved user
            T->>A: setUser(saved)
        else request fails, no newer choice
            S-->>T: error
            T->>T: show(user.theme or previous) and write it
            T-->>U: error text for 5 s
        end
    end
```

Caption: one theme choice, from the switch to the store, the storage and the server. (src: frontend/src/store/theme.ts#useThemeStore)

## Interfaces

### REST

The theme choice is saved with `PATCH /me/appearance` (`updateAppearance`, in `frontend/src/api/preferences.ts`). The sign-out call is `POST /auth/local/logout`. See [[route-map]] for the operation IDs.

### MCP tools

Not applicable.

### UI

- `frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch`: the switch that writes the theme store (see [[theme-and-no-flash]]).
- `frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner`: the notices that use the dismissal keys.

## Configuration

Settings keys: none. Environment variables: none. The browser keys are fixed in code and listed below.

| Key | Where | Holds | Lifetime | Cleared by |
|---|---|---|---|---|
| `ghd.theme` | `localStorage` | `light`, `dark` or `device` | until changed or the browser clears it | not cleared on sign-out (by design) |
| `ghd.admin-nav-open` | `localStorage` | JSON list of section ids | until changed | not cleared |
| `ghd.update-notice-dismissed` | `localStorage` | the dismissed release version | until the browser clears it | not cleared |
| `ghd:return-to` | `sessionStorage` | a path and query | 15 minutes (`ghd:return-to:at`) | sign-out and Sign out everywhere, any read by `takeReturnTo` (followed or not), the consent page's own `forgetReturnTo` calls, a changed value |
| `ghd:return-to:at` | `sessionStorage` | the time it was kept | the same | the same |
| `ghd.notice-dismissed.<key>` | `sessionStorage` | `1` | the tab's life | sign-out and a session `401` |

Keys are listed from `frontend/src/lib/theme.ts#THEME_KEY`, `frontend/src/components/Layout.tsx#readRemembered`, `frontend/src/components/InsecureConfigBanner.tsx#readDismissedUpdate`, `frontend/src/lib/returnTo.ts#RETURN_TO_KEY`, and `frontend/src/lib/noticeDismissal.ts#DISMISS_PREFIX`.

## Events and audit

Not applicable: the stores raise no events. The theme save writes no audit entry; DESIGN.md, section "The choice and where it is stored", says the choice is not audited. See [[appearance-dark-mode]].

## Security notes

- The auth store holds the signed-in user's profile for rendering only. Authorisation is decided by the server on every call.
- The return-to path is kept in `sessionStorage`, not `localStorage`, so a closed tab forgets it. Its validation is in [[routing-and-guards]].
- Notice dismissals are per tab and cleared on sign-out, so a hidden warning does not stay hidden for the next administrator.
- Nothing secret is kept in browser storage by this code. The write-only settings are held in React state for one form and never stored (see [[settings-shell-and-drafts]]).

## Tests that pin it

- `frontend/src/store/theme.test.tsx`: the theme store's precedence, save, race and tab rules.
- `frontend/src/lib/theme.test.ts`: the storage helpers and `applyTheme`.
- `frontend/src/lib/reauth.test.ts`: the re-authentication request.
- `frontend/src/lib/noticeDismissal.test.ts`: the dismissal keys.
- `frontend/src/components/Layout.logout-notices.test.tsx`: what sign-out clears.

No test pins the auth store on its own. Its behaviour is covered through the guards and the layout tests.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Stores and components named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the browser key table, the sign-out clear list, and the theme save sequence.

## Open questions

> [!question] DESIGN.md (section "Which theme a page uses (precedence)") says that a failed choice is put back to "the previous value". The code (`setPreference`, rule 7) puts back the account's `theme` field, the value the server last confirmed, and uses the value from before the click only when there is no user. The two differ when the value on screen before the click was not the account's saved value. The test "puts back the last value the server confirmed, not the value before the failed click" pins the code. The test "puts the previous value back, on screen and in storage, and says so when the save fails" has the DESIGN wording in its title. Which is meant is for the owner to say.

> [!question] The auth store has no test of its own (see Tests). A change to its shape would show up first in the guards and the layout.

> [!question] Rule 3: sign-out sets `window.location.href`, which reloads the page. That drops every in-memory store and query cache entry. This is the design; the note states it so a rebuilder does not assume the stores survive a sign-out.
