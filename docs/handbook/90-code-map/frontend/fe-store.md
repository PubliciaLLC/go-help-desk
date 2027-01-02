---
title: "Code map: frontend/src/store"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - frontend/src/store/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-store, zustand stores code map]
---
# Code map: frontend/src/store

`frontend/src/store`

## Responsibility

This folder holds the two global client stores, both built with zustand. `auth.ts` holds the signed-in user, which the route guards read and the layout displays. `theme.ts` holds the person's appearance choice and the resolved light or dark value, saves a change to the account when one is signed in, and follows the same choice across tabs. The folder has no API calls of its own beyond the one in the theme store.

## Imports

- `auth.ts`: `zustand`, and the `User` type from `frontend/src/api/types.ts`.
- `theme.ts`: `zustand`; `updateAppearance` from `frontend/src/api/preferences.ts`; the `ThemePreference` type; the helpers `readStored` and `writeStored` (and the related functions) from `frontend/src/lib/theme.ts`; and `useAuthStore` from `./auth`, so that a saved theme also updates the user object.
- Forbidden: pages and components. Stores are below the UI.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `useAuthStore` | const (zustand store) | Holds `user` (`User | null`), `setUser` and `clear` (src: frontend/src/store/auth.ts#useAuthStore). The store is in memory only; nothing persists it. |
| `useThemeStore` | const (zustand store) | Holds the preference, the browser's dark-mode flag, the saves in flight, the last error, and the functions below (src: frontend/src/store/theme.ts#useThemeStore). |
| `SAVE_ERROR` | const | The message shown when a save fails: "Couldn't save your appearance. Try again." (src: frontend/src/store/theme.ts#SAVE_ERROR). |
| `ERROR_FOR_MS` | const | How long the error stays, 5,000 ms (src: frontend/src/store/theme.ts#ERROR_FOR_MS). |
| `useResolvedTheme` | func | Returns `light` or `dark`, resolving "device" from the browser's preference (src: frontend/src/store/theme.ts#useResolvedTheme). |
| `setPreference` (store field) | function | Applies the choice, remembers it in the browser, and saves it when signed in. Saves are numbered, so an older reply cannot overwrite a newer choice in the auth store (src: frontend/src/store/theme.ts#useThemeStore). |
| `adoptServer`, `adoptLocal`, `setSystemDark` (store fields) | function | Take the account's value from `/me` or a sign-in reply, follow another tab without writing back, and track the device setting. |

## Data the stores hold

- `auth.ts` holds one `User` object for the page's lifetime. It is set after `getMe` succeeds, and the route guards call `getMe` only when it is null (src: frontend/src/router.tsx#requireAuth).
- `theme.ts` holds the preference in memory, and remembers the last choice on this browser in `localStorage` under the key `ghd.theme` (src: frontend/src/lib/theme.ts#THEME_KEY) (src: frontend/src/lib/theme.ts#writeStored). The key is read on start (src: frontend/src/store/theme.ts#useThemeStore).

## Rules the code states

1. `clear` sets the user to null. `frontend/src/pages/AccountPage.tsx` and `frontend/src/pages/ConnectPage.tsx` read it from the store as the way to forget the user after a sign-out (src: frontend/src/store/auth.ts#useAuthStore).
2. A theme save that is answered after a newer save is ignored for the auth store, because the newer answer says what the account holds ((src: frontend/src/store/theme.ts#useThemeStore), the comment above `sent` and `confirmed`).
3. Another tab's change is followed without writing it back and without a request (`adoptLocal`).
4. A save that fails puts back the theme the account last confirmed (`user.theme`, or the previous choice when no user is held), writes it to `localStorage`, and shows `SAVE_ERROR` for `ERROR_FOR_MS`. It does none of this if the person has made a newer choice since; that choice has its own save. (src: frontend/src/store/theme.ts#useThemeStore)

## Who calls it

- `frontend/src/router.tsx` reads `useAuthStore` in its guards (`requireAuth`, `requireAdmin`, `requireStaff`).
- Nineteen frontend source files import `useAuthStore` (`grep -l`, excluding tests and the file that defines it). The layout and the pages read the user from it.
- `frontend/src/components/theme/ThemeController.tsx` and `frontend/src/components/theme/ThemeSwitch.tsx` are the only non-test files that use `useThemeStore` (grep at the pinned sha). The component files are in [[fe-components]].

## Tests

- `frontend/src/store/theme.test.tsx`: the theme store. Body not read for this note; cited by name only.
- `auth.ts` has no test file in this folder.
- `frontend/src/lib/theme.test.ts`, `frontend/src/lib/theme-init.test.ts`: the helpers the theme store uses. Bodies not read.
- `frontend/src/test/theme-contrast.test.ts` and `frontend/src/test/theme-colours.test.ts`: the colour rules for the two themes. Not read.

The tests run with `vitest run` (`frontend/package.json`, the `test` script).

## Chapters it serves

- [[appearance-dark-mode]]: the theme choice, its storage and its saving.
- [[authn-overview]]: the signed-in user that the guards read.
- [[moc-frontend]]: the frontend map.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported store and function is listed
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The storage key `ghd.theme` and the save numbering are stated (C11)

## Open questions

> [!question] The auth store is not persisted. After a reload the guards call `getMe` again. This is the code's behaviour; the rule that a page is refreshed from the server on each load is not stated in a DESIGN section read for this note.
