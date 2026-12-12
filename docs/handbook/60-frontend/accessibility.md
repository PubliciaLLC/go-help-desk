---
title: Accessibility
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/e2e/axe-theme.spec.ts
  - frontend/e2e/connect.spec.ts
  - frontend/e2e/connected-apps.spec.ts
  - frontend/e2e/reauth-dialog.spec.ts
  - frontend/e2e/theme-pages.spec.ts
  - frontend/src/test/theme-contrast.test.ts
  - frontend/src/lint-bans.test.ts
  - frontend/eslint.config.js
  - frontend/index.html
  - frontend/src/index.css
  - frontend/src/components/theme/ThemeSwitch.tsx
  - frontend/src/components/ticket/**
  - frontend/src/components/ui/**
  - frontend/src/components/charts/**
  - frontend/src/components/TicketText.tsx
  - frontend/src/hooks/useSiteBranding.ts
design_sections:
  - "Colours: tokens, not palette classes"
  - Small screens
  - The switch
  - No flash of the wrong theme
migrations: []
openapi_tags: []
aliases: [a11y, axe, contrast, keyboard]
---
# Accessibility

The page's accessibility is checked in three ways: by unit tests of the colour tokens and of the controls, by an automated browser audit (axe) of the main pages in both themes, and by the way the components are written (native controls, live regions, visually hidden tables for charts). This note lists what each check covers, what the code does for keyboard and screen-reader users, and what is not checked. It does not claim conformance with any standard; the audit and the tests are the evidence.

**Spec:** `DESIGN.md` sections "Colours: tokens, not palette classes", "The switch" and "No flash of the wrong theme" describe the theme and its accessibility. The "Small screens" section covers touch sizes. The rules here are the code's. DESIGN.md wins on conflict.

## Scope

In: the automated audits (axe in the browser, the contrast test, the lint bans), the controls' keyboard and screen-reader behaviour as the code writes it, the page language and title, and the touch sizes.
Out: the layout at phone size ([[small-screens]]); the theme's behaviour ([[theme-and-no-flash]]); the ticket text's renderer ([[markdown-pipeline]]).

## Concepts

- **axe**: an automated accessibility rule engine. The page's audit runs it in a browser through `@axe-core/playwright`. See [[glossary]].
- **Contrast pair**: a text token and the surface it sits on, with the ratio it must reach.
- **Live region**: an element announced by a screen reader when its text changes (`aria-live` or `role="alert"`).

## Data

Not applicable: no tables.

## Rules

1. The page title is the instance's site name once the app loads. The page language is fixed in `frontend/index.html` as `lang="en"` on the `html` element (line 2); no setting changes it. (src: frontend/src/hooks/useSiteBranding.ts#useSiteBranding)
2. The automated audit runs 26 axe rules, listed in one array (`RULES`), on 17 page cases in both themes at 1280 by 900 pixels, and on the login and ticket-list cases at 375 pixels. The rules are colour contrast, labels, button, link and select names, and the ARIA attribute, role and name rules. (src: frontend/e2e/axe-theme.spec.ts#RULES) (test: frontend/e2e/axe-theme.spec.ts#"login")
3. A page case fails on any violation the rules find, except the entries in `KNOWN`. `KNOWN` is empty, and each entry needs a reason next to it. (src: frontend/e2e/axe-theme.spec.ts#KNOWN) (src: frontend/e2e/axe-theme.spec.ts#violationsOn)
4. The audit checks that the page is in the theme it claims before it runs the rules. (src: frontend/e2e/axe-theme.spec.ts#violationsOn)
5. The colour tokens are tested for contrast. Each text token must reach 4.5:1 on each surface it may sit on, and the focus ring and the chart colours must reach 3:1 against the card and the page background. The test reads the token values from `index.css` and computes the ratios itself. (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1") (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined")
6. The contrast test checks its own colour engine against known values before it uses the engine on the tokens. (test: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values")
7. The lint configuration bans the raw-HTML escape hatches, so a page cannot put markup in the DOM outside React. These bans are not accessibility rules as such, but they keep the renderer's output to the elements the page builds. (test: frontend/src/lint-bans.test.ts#"%s is refused")
8. The appearance switch is a native radio group: Tab reaches it once, the arrow keys move between the options, and Space selects. Each option has an accessible name ("Light", "Dark", "Match my device"). (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"is one tab stop, and the arrow keys move and select")
9. The checked option of the switch has a border and a fill, so it is not told apart by colour alone. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
10. The switch's failed save is announced politely when it is the labelled form, and the icon form stays quiet when a labelled one is on the page, so a screen reader does not hear the same message twice. (src: frontend/src/components/theme/ThemeSwitch.tsx#ThemeSwitch) (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"leaves the announcing to the labelled switch when both are on the page")
11. The ticket text's "Show formatted" and "Plain text" toggle is a button with `aria-pressed`, and it can be operated from the keyboard. A collapsed long post's button has `aria-expanded`. (src: frontend/src/components/TicketText.tsx#FullText) (test: frontend/src/components/TicketText.test.tsx#"the toggle is reachable and operable by keyboard")
12. Code blocks and tables in a rendered post are keyboard-focusable and scroll inside their own box. (src: frontend/src/lib/markdownComponents.tsx#markdownComponents) (test: frontend/src/components/TicketText.test.tsx#"code and tables scroll inside their own box and are keyboard focusable")
13. A rendered link opens in a new tab with `rel="noopener noreferrer nofollow ugc"`, and the host beside a link whose text hides its destination is read in a left-to-right isolated span. (src: frontend/src/lib/markdownComponents.tsx#renderLink) (src: frontend/src/lib/markdownComponents.tsx#textIsExactDestination)
14. The charts draw their marks as SVG shapes with no text, and every value is also in a visually hidden table, so a screen reader reads the numbers. (test: frontend/src/components/charts/AreaChart.test.tsx#"puts every value in a visually hidden table") (test: frontend/src/components/charts/BarChart.test.tsx#"carries every row in a visually hidden table")
15. The text-limit counter is kept out of every live region. (test: frontend/src/components/TextLimit.test.tsx#"keeps the visible count out of every live region")
16. The page uses `role="alert"` for an error that the person must read in a dialog, such as the confirm dialog's error line. The count of files that use `role="alert"` is 66 (counted with `grep -rl 'role="alert"'` over `frontend/src`, excluding tests). (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog)
17. Focus after a dialog closes returns to the element that opened it unless the caller stops that (`onCloseAutoFocus`). The dialog is Radix's, so the trap and the escape key come from the library. No test in the frontend suite pins the focus return. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog)
18. The mobile drawer is a Radix dialog with a visually hidden title ("Navigation") so it has an accessible name. (src: frontend/src/components/Layout.tsx#Layout)
19. Controls that take a keyboard focus show a visible ring: the buttons use `focus-visible:ring-2`, the native select uses an outline, and the appearance switch uses `has-[:focus-visible]:ring-2`. 19 non-test files use `focus-visible`. (src: frontend/src/components/ui/button.tsx#buttonVariants) (src: frontend/src/components/ui/select.tsx#Select)
20. The row actions are 44 px square on a coarse pointer, and the admin section buttons and the ticket view links are at least 44 px high. The other navigation links compute to 36 px high on a coarse pointer, by the classes (see [[small-screens]], rule 6). (src: frontend/src/components/admin/touchTargets.ts#TOUCH_SIZE) (src: frontend/src/components/Layout.tsx#AdminSections)
21. The page does not read `prefers-reduced-motion`. A search of `frontend/src`, `frontend/index.html` and `frontend/e2e` finds none. The theme change has its own switch-off for one frame (see [[theme-and-no-flash]]). (src: frontend/src/lib/theme.ts#applyTheme)

## Edge cases

1. A user with a screen reader hears a failed theme save once, from the labelled switch. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"says the error in a polite live region when a save fails, and is quiet before that")
2. Each contrast pair is tested in dark, and all but four in light. The four (`fg-faint`, `danger-fg` and `success-fg` on `muted`, and `fg-faint` on `selected`) measure just under 4.5:1 in light, are listed in `NOT_IN_LIGHT`, and are kept out of the source by another test. (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1")
3. A checked switch option in the icon form is still visible without its colour. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"marks the checked option by more than a fill: the selected colours and a ring-coloured border")
4. The sidebar and the drawer each have a switch, and the two switches have separate radio group names, so a screen reader sees two groups. (test: frontend/src/components/theme/ThemeSwitch.test.tsx#"do not share a radio group")

## Flows

```mermaid
flowchart LR
    P[Page loaded in a browser] --> T{theme}
    T --> L[light]
    T --> D[dark]
    L --> A[axe rules in RULES]
    D --> A
    A --> V{violations not in KNOWN?}
    V -- yes --> F[test fails]
    V -- no --> OK[case passes]
```

Caption: how each page case of the audit runs, in both themes. (src: frontend/e2e/axe-theme.spec.ts#violationsOn)

## Interfaces

### REST

Not applicable.

### MCP tools

Not applicable.

### UI

The 17 audit cases are: login, signup, guest submit, dashboard, ticket list, ticket detail, new ticket, reports (it waits for the Workload card), the cleanup screen (`/mfa-cleanup`, with a mocked `GET /me` that makes the session restricted, which waits for its heading), your account, and the admin pages for general settings, branding, authentication, categories, users, statuses and webhooks. The two narrow cases at 375 pixels are login and ticket list. (src: frontend/e2e/axe-theme.spec.ts#CASES)

## Configuration

Settings keys: none. Environment variables: none. The audit runs against mocked API responses from `frontend/e2e/mock.ts`. See [[env-vars]] and [[end-to-end-and-csp-tests]].

## Events and audit

Not applicable.

## Security notes

Not applicable: accessibility is not a security control. The lint bans in rule 7 are the security part and are described in [[frontend-architecture]].

## Tests that pin it

- `frontend/e2e/axe-theme.spec.ts`: the browser audit, one test per case and theme.
- `frontend/e2e/connect.spec.ts`, `frontend/e2e/connected-apps.spec.ts` and `frontend/e2e/reauth-dialog.spec.ts`: three more axe runs, each with its own rule list (see the open question below).
- `frontend/src/test/theme-contrast.test.ts`: the contrast pairs.
- `frontend/src/components/theme/ThemeSwitch.test.tsx`: the switch's group, keyboard, error and checked-state rules.
- `frontend/src/components/TicketText.test.tsx`: the toggle and the code blocks.
- `frontend/src/components/charts/*.test.tsx`: the hidden tables.
- `frontend/src/lint-bans.test.ts`: the raw-HTML bans.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Audit, contrast and component files named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the audit's rule list and its page cases, the contrast pairs, and the control behaviour the tests pin.

To rebuild: run an axe audit with the rule list in rule 2 on the 17 cases in both themes; write the contrast test over the token table; use native radio groups for the switch and native controls elsewhere. The proof is the tests named above.

## Open questions

> [!question] The page does not read `prefers-reduced-motion` (rule 21) and has no skip link (a search of the source found none, and it is not a numbered rule). Neither is in DESIGN.md's text that I read for this note, and no test asserts either. Whether they are wanted is for the owner to say.

> [!question] The audit covers 17 cases, not every page. Pages not in the list (for example the guest ticket view, the account's passkeys section, the reports page's filters) are covered only by their unit tests. The audit's own comment names the list as "every key page", which is the owner's judgement.

> [!question] The three other specs named in Tests that pin it do not share one rule list. The connect and connected-apps specs each declare their own `RULES` array, the arrays are not identical to the audit's, and the dialog spec passes an inline list. A reader comparing them should read the files, not this summary.

> [!question] The audit's `KNOWN` list is empty, and its comment says a design trade-off is reported instead of silenced. No trade-off is recorded, so every violation found would fail the case.
