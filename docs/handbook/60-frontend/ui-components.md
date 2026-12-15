---
title: UI components, styling tokens and charts
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - frontend/components.json
  - frontend/src/components/ui/**
  - frontend/src/components/charts/**
  - frontend/src/components/TextLimit.tsx
  - frontend/src/lib/textLimit.ts
  - frontend/src/lib/utils.ts
  - frontend/src/index.css
  - frontend/src/styles/markdown.css
  - frontend/src/components/reports/exportElement.ts
  - frontend/src/test/theme-contrast.test.ts
  - frontend/src/test/theme-colours.test.ts
  - frontend/e2e/axe-theme.spec.ts
  - frontend/e2e/select.spec.ts
  - frontend/package.json
design_sections:
  - "Colours: tokens, not palette classes"
  - Charts and exports
migrations: []
openapi_tags: []
aliases: [shadcn, design tokens, charts, ConfirmDialog]
---
# UI components, styling tokens and charts

The page's building blocks are a small set of shadcn/ui-style components in `frontend/src/components/ui/`, a token layer in `frontend/src/index.css` that Tailwind turns into utility classes, a guard test that keeps colour literals out of the source, and a set of SVG chart components in `frontend/src/components/charts/`. This note covers the component set and its variants, the confirmation dialog, the colour tokens with their values and where they are checked, the colour guard, the text-size limit component, and the chart components with their accessibility shape and image export. The pages that use them are in [[fe-pages]] and [[fe-components]].

**Spec:** `DESIGN.md`, sections "Colours: tokens, not palette classes" and "Charts and exports". DESIGN.md wins on conflict. The theme choice, the switch and the no-flash script are in [[theme-and-no-flash]] and [[appearance-dark-mode]].

## Scope

In: the shadcn configuration, the nine files in `components/ui/`, the variants of the button and the badge, the confirmation dialog, every colour token with its light and dark value, the contrast test and the colour guard, the `cn` helper, the byte-count text limit, the chart components, and the chart image export.
Out: the theme switch and the stored choice ([[theme-and-no-flash]]); the drawer and the sidebar ([[small-screens]]); the focus and contrast checks in the browser as a whole ([[accessibility]]); the report pages that host the charts ([[kpi-reports]]); the Markdown editor and the rendered Markdown, including the highlight colours themselves ([[markdown-pipeline]]).

## Concepts

- **shadcn/ui style**: copied component source, not a library. The files are in this repository and are edited in place. See [[glossary]].
- **Token**: a named colour such as `primary` or `danger`, defined once for each theme in `index.css`, and used as a Tailwind class such as `bg-primary`.
- **Family**: one meaning in several tokens. A family is a solid fill with its foreground (`danger`, `danger-foreground`), text on the page (`danger-fg`), text on the tint (`danger-fg-strong`), the tint (`danger-soft`) and its border (`danger-border`).
- **Tone**: a chart colour name (`blue`, `green`, `amber`, `red`, `gray`), drawn as a text colour so the marks follow `currentColor`.

## Data

Not applicable: no tables.

## Rules

### Components

1. The component configuration is shadcn's `default` style, with a `neutral` base colour and CSS variables on. `rsc` is false and `tsx` is true. The Tailwind configuration path is empty (Tailwind 4 reads `src/index.css`; the build plugin is `@tailwindcss/vite`), and the path aliases are `@/components`, `@/lib/utils`, `@/components/ui`, `@/lib`, and `@/hooks`. (src: frontend/components.json:1)
2. The `components/ui` folder holds nine component files: `badge`, `button`, `card`, `confirm-dialog`, `input`, `label`, `select`, `spinner` and `textarea`. `card.tsx` exports five components (`Card`, `CardHeader`, `CardTitle`, `CardContent`, `CardFooter`). Eight of the nine files are plain components over native elements (`badge` and `spinner` over a `div`, `card` over `div` and `h3`, the others over `button`, `input`, `label`, `select` or `textarea`); `confirm-dialog` wraps the Radix dialog (rule 7). `button` and `badge` build their classes with `class-variance-authority`. Every file except `badge`, `spinner` and `confirm-dialog` forwards a ref. (src: frontend/src/components/ui/button.tsx#Button) (src: frontend/src/components/ui/card.tsx#Card) (src: frontend/src/components/ui/spinner.tsx#Spinner)
3. A button has six variants and four sizes; the default variant is `default` and the default size is `default`. The base classes are `inline-flex items-center justify-center rounded-md text-sm font-medium transition-colors`, a `focus-visible` ring two pixels wide with an offset in the `background` colour, and, when disabled, no pointer events and half opacity. (src: frontend/src/components/ui/button.tsx#buttonVariants) (src: frontend/src/components/ui/button.tsx#Button)

   | Variant | Classes (after the base) |
   |---|---|
   | `default` | `bg-primary text-primary-foreground hover:bg-primary-hover focus-visible:ring-ring` |
   | `destructive` | `bg-danger text-danger-foreground hover:bg-danger-hover focus-visible:ring-danger` |
   | `outline` | `border border-input bg-background hover:bg-accent hover:text-accent-foreground` |
   | `secondary` | `bg-secondary text-secondary-foreground hover:bg-secondary/80` |
   | `ghost` | `hover:bg-accent hover:text-accent-foreground` |
   | `link` | `text-link underline-offset-4 hover:underline` |

   | Size | Classes |
   |---|---|
   | `default` | `h-10 px-4 py-2` |
   | `sm` | `h-8 rounded-md px-3 text-xs` |
   | `lg` | `h-11 rounded-md px-8` |
   | `icon` | `h-10 w-10` |

   `Button` sets no `type` attribute, so a button inside a form takes the browser's default unless the caller passes one. (src: frontend/src/components/ui/button.tsx#Button)

   > [!question] No test pins this.
4. A badge is a `div` with a variant: `default` (primary fill), `secondary`, `destructive` (danger fill), `outline` (`text-foreground` on the default border), `success` and `warning`; the default is `default`. Its base classes are `inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold transition-colors`, and every variant except `outline` has a transparent border. The solid fills use the solid pairs that the contrast test checks (rule 17). (src: frontend/src/components/ui/badge.tsx#Badge)
5. `Input` and `Textarea` share one look: `flex w-full rounded-md border border-input bg-background px-3 py-2 text-sm`, the placeholder in `muted-foreground`, and a two-pixel `ring` focus ring with an offset; `Input` is `h-10` and forwards `type`, `Textarea` has `min-h-[80px]`. `Label` is `text-sm font-medium leading-none` with a dimmed look beside a disabled peer. `Spinner` is a `div` with `role="status"` and `aria-label="Loading"` that spins, with sizes `sm` (`h-4 w-4`), `md` (`h-6 w-6`, the default) and `lg` (`h-8 w-8`). (src: frontend/src/components/ui/input.tsx#Input) (src: frontend/src/components/ui/textarea.tsx#Textarea) (src: frontend/src/components/ui/label.tsx#Label) (src: frontend/src/components/ui/spinner.tsx#Spinner)
6. The native select draws its focus ring as an outline (two pixels, offset two, in the `ring` colour), not a box shadow, because WebKit drops a box shadow on a native `select` (the comment cites #561). Its padding is `py-1`, not `py-2`, so that a compact `h-7 text-xs` select does not clip its text (#562); it is `h-10 w-full`, ellipsises long text and sets `contain: paint`. (src: frontend/src/components/ui/select.tsx#Select) (test: frontend/e2e/select.spec.ts#"#561: a select focused from the keyboard shows a ring outside its border") (test: frontend/e2e/select.spec.ts#"#562: the compact select is tall enough for its own text")
7. `ConfirmDialog` is a Radix dialog in a portal with a dimmed overlay (`fixed inset-0 z-40 bg-overlay`) and a centred card (`z-50`, `w-[90vw] max-w-md`, `rounded-lg bg-card p-5`). It holds a title, an optional description (a React node, drawn inside a `div` so that it may hold block content), an optional error line (`role="alert"`, in `danger-fg`, which leaves the dialog open), a cancel button (`outline`, size `sm`) and a confirm button (size `sm`). Its defaults are: confirm label `Delete`, cancel label `Cancel`, `destructive` true (the confirm button is then the `destructive` variant, otherwise `default`) and `isPending` false. An `onCloseAutoFocus` prop is passed to the Radix content. The comment on the prop reads: "Called as the dialog closes, before focus goes back to what opened it. preventDefault() stops that, for a caller whose opener is gone by then." `ConfirmDialog` renders no `Dialog.Trigger`, and the comment above `afterDialog` in `IconSection.tsx` reads: "The dialog has no trigger element of its own, so left alone it would give focus back to nothing. After a removal that is Upload icon; after Cancel it is the Remove icon button that opened it." (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (src: frontend/src/pages/admin/settings/sections/IconSection.tsx#IconSection) (test: frontend/src/components/ui/confirm-dialog.test.tsx#"shows a failure inside the open dialog") (test: frontend/src/components/ui/confirm-dialog.test.tsx#"shows no alert when there is no error")
8. The confirm button of `ConfirmDialog` calls `onConfirm`; cancel calls `onOpenChange(false)`. While `isPending` is true the confirm button reads "Working…" and is disabled, so a second click does nothing. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (test: frontend/src/components/ui/confirm-dialog.test.tsx#"calls onConfirm from the confirm button") (test: frontend/src/pages/admin/settings/sections/IconSection.test.tsx#"removal: the dialog says Working…, the page button says Removing… and neither acts twice")
9. While `isPending` is true the cancel button of `ConfirmDialog` is disabled as well. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog)

   > [!question] No test pins this.
10. Of the Radix packages, only `@radix-ui/react-dialog` is imported by the source: by `ConfirmDialog` and by five other files (`Layout.tsx`, `ticket/AttachmentList.tsx`, `ticket/FilterDialog.tsx`, `ReauthDialog.tsx` and `admin/settings/ConnectionsSwitchOff.tsx`). Seven other Radix packages are declared in `frontend/package.json` (dropdown-menu, label, select, separator, slot, toast and tooltip), and no file under `frontend/src`, `frontend/e2e`, `frontend/e2e-csp` or `frontend/scripts` imports them, nor `@tanstack/react-query-devtools`. A rebuilder does not need them; the facts were found by searching for the package names. (src: frontend/package.json:21)
11. `cn(...inputs)` joins class names with `clsx` and merges Tailwind conflicts with `tailwind-merge`, so a later class wins. (src: frontend/src/lib/utils.ts#cn)

### Colour tokens

12. The colour tokens are custom properties defined twice in `frontend/src/index.css`: on `:root` (light) inside `@layer base`, and in a `.dark` block that holds only what differs. A light value is a reference to Tailwind's own palette (`--fg-muted: var(--color-gray-600)`), so it is exactly the class it replaced; a dark value is the same family one step over. `@theme inline` then registers each token as a Tailwind colour (`--color-fg-muted: var(--fg-muted)`), because Tailwind 4 generates a colour utility only for a registered colour; `inline` makes a utility read the token itself, so `.dark` changes it. The dark variant is `@custom-variant dark (&:where(.dark, .dark *))`: `dark:` follows the `dark` class on `<html>`, not the operating system, and is for the rare non-colour difference. `:root` declares 70 custom properties (69 colours and `--radius: 0.5rem`) and `@theme inline` registers 69 colours; `--radius` is not registered and no other file under `src` uses it (counted by script). (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
13. The token values are below. "Light" and "Dark" are the values in the two blocks, with the Tailwind palette variable written as its shade name (`gray-900` is `var(--color-gray-900)`) and another token written by name; a dash means the `.dark` block does not override it. A token that is a reference (for example `secondary` is `muted`) follows the dark value of what it refers to, because the `dark` class sits on the root element the properties are declared on. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (spec: DESIGN.md, section "Colours: tokens, not palette classes")

   | Token | Light | Dark |
   |---|---|---|
   | `canvas` | gray-50 | gray-950 |
   | `card` | white | gray-900 |
   | `card-foreground` | gray-900 | gray-50 |
   | `popover` | white | gray-900 |
   | `popover-foreground` | gray-900 | gray-50 |
   | `background` | white | gray-950 |
   | `foreground` | gray-900 | gray-50 |
   | `subtle` | gray-50 | `color-mix(in oklab, gray-800 50%, gray-900)` |
   | `muted` | gray-100 | gray-800 |
   | `muted-strong` | gray-200 | gray-700 |
   | `overlay` | `oklch(0 0 0 / 0.4)` | `oklch(0 0 0 / 0.6)` |
   | `code` | `oklch(0 0 0 / 0.1)` | `oklch(1 0 0 / 0.1)` |
   | `highlight` | yellow-200 | `color-mix(in oklab, yellow-400 35%, transparent)` |
   | `inverse` | gray-900 | gray-100 |
   | `inverse-foreground` | white | gray-900 |
   | `fg` | gray-900 | gray-50 |
   | `fg-soft` | gray-700 | gray-200 |
   | `fg-muted` | gray-600 | gray-300 |
   | `fg-faint` | gray-500 | gray-400 |
   | `link` | blue-600 | blue-400 |
   | `muted-foreground` | `fg-faint` | - |
   | `secondary` | `muted` | - |
   | `secondary-foreground` | `fg` | - |
   | `accent` | `muted` | - |
   | `accent-foreground` | `fg` | - |
   | `border` | `hsl(214.3 31.8% 91.4%)` | gray-800 |
   | `border-strong` | gray-300 | gray-700 |
   | `input` | `border` | gray-700 |
   | `ring` | blue-500 | blue-400 |
   | `selected` | blue-50 | `color-mix(in oklab, blue-500 18%, gray-900)` |
   | `selected-fg` | blue-700 | blue-200 |
   | `selected-strong` | blue-100 | `color-mix(in oklab, blue-500 30%, gray-900)` |
   | `primary` | blue-600 | - |
   | `primary-foreground` | white | - |
   | `primary-hover` | blue-700 | - |
   | `chart-blue` | blue-600 | blue-400 |
   | `chart-green` | green-600 | green-400 |
   | `chart-amber` | amber-600 | amber-400 |
   | `chart-red` | red-600 | red-400 |
   | `chart-gray` | gray-500 | gray-400 |

   The five meaning families:

   | Token | danger | warning | success | info | attention |
   |---|---|---|---|---|---|
   | solid fill | red-600 | amber-500 | green-700 | blue-600 | none |
   | `-foreground` | white | gray-950 | white | white | none |
   | `-hover` | red-700 | none | green-800 | none | none |
   | `-fg`, light | red-600 | amber-700 | green-700 | blue-700 | orange-700 |
   | `-fg`, dark | red-400 | amber-400 | green-400 | blue-300 | orange-300 |
   | `-fg-strong`, light | red-800 | amber-900 | green-800 | blue-800 | none |
   | `-fg-strong`, dark | red-200 | amber-200 | green-200 | blue-200 | none |
   | `-soft`, light | red-50 | amber-50 | green-50 | blue-50 | orange-100 |
   | `-soft`, dark | `color-mix(in oklab, red-500 15%, gray-900)` | the same with amber-500, 15% | the same with green-500, 15% | the same with blue-500, 15% | the same with orange-500, 18% |
   | `-border`, light | red-200 | amber-300 | green-200 | blue-200 | orange-300 |
   | `-border`, dark | red-800 | amber-800 | green-800 | blue-800 | orange-800 |

   The solid fill and its `-foreground` and `-hover` are the same in both themes. `attention` has only `-fg`, `-soft` and `-border`, and is not a class on its own. The Tailwind names are the `--color-*` lines of `@theme inline`; `index.css` is the full list. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
14. The base layer sets every border colour to `var(--border)` and `box-sizing: border-box`, and the body to a `var(--canvas)` background, `var(--fg)` text, the font stack `system-ui, -apple-system, sans-serif` and font smoothing `antialiased`. (spec: DESIGN.md, section "Colours: tokens, not palette classes")

    > [!question] No test pins this.
15. A change of theme is not animated. While an ancestor has the attribute `data-theme-switching`, every element and pseudo-element under it has `transition: none !important`. `applyTheme` sets the attribute on `<html>` when the theme actually changes and removes it a frame later ([[theme-and-no-flash]]). (src: frontend/src/lib/theme.ts#applyTheme) (test: frontend/e2e/theme.spec.ts#"there is no animated switch: transitions are off for one frame")
16. The `.lazy-layout` class is also in `index.css`: `content-visibility: auto` and an intrinsic block size of `auto` and `--text-rows` rows (default 1), as `1.5em` rows outside `@supports (height: 1lh)` and as `1lh` rows inside it, because a browser that has `content-visibility` and not the `lh` unit would otherwise drop the estimate. The ticket text component sets the class, on long plain-text posts, and the variable ([[markdown-pipeline]]). (src: frontend/src/components/TicketText.tsx#TicketText) (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"uses the lh unit only where the browser understands it") (test: frontend/src/components/TicketText.lazyLayout.test.tsx#"has a height estimate that needs no lh unit")

### The contrast test and the colour guard

17. `frontend/src/test/theme-contrast.test.ts` reads the `:root` and `.dark` blocks of `index.css` and Tailwind's own palette (`node_modules/tailwindcss/theme.css`), resolves `var()`, `color-mix(in oklab ...)`, `oklch`, `hsl` and `rgb` the way a browser does, composites a translucent token over an opaque one in gamma-encoded sRGB, and asserts WCAG contrast. The pairs are the data in `PAIRS`: every text token (`fg`, `fg-soft`, `fg-muted`, `fg-faint`, `link`, `danger-fg`, `warning-fg`, `success-fg`, `info-fg`, `attention-fg`, `selected-fg`) at 4.5:1 on each of `canvas`, `card`, `subtle` and `muted`; the five plain text tokens also on `popover` and `background`; the shadcn pairs (`card-foreground` on `card`, `popover-foreground`, `foreground`, `secondary-foreground`, `accent-foreground`, `muted-foreground`); `selected-fg` on `selected` and `selected-strong`; quiet text on the selected fills; the `-fg-strong` of each family on its tint and on `card`, and `danger-fg-strong` and `success-fg-strong` on `muted`; the solid pairs (`primary-foreground` on `primary` and `primary-hover`, `danger-foreground` on `danger` and `danger-hover`, `warning-foreground` on `warning`, `success-foreground` on `success` and `success-hover`, `info-foreground` on `info`, `inverse-foreground` on `inverse`); `fg` and `fg-soft` on `highlight`; and, at 3:1, the `ring` and the five chart colours on `card` and `canvas`. `PAIRS` has 100 entries. A new token adds its pairs there; a failing pair is fixed by moving the token one Tailwind shade in `index.css`, not by adding a token. (src: frontend/src/test/theme-contrast.test.ts#PAIRS) (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1") (test: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values")
18. In the light theme four pairs measure just under 4.5:1 and are not asserted: `fg-faint` on `muted`, `danger-fg` on `muted`, `success-fg` on `muted` and `fg-faint` on `selected` (`NOT_IN_LIGHT`; the test comment gives 4.39, 4.33, 4.49 and 4.44 as their ratios). The comment gives the reason: moving the tokens a shade darker would change 400 uses across the app that sit on white, where they pass. So the light theme runs 96 of the 100 pairs and the dark theme all 100 (counted from the test run). The colour guard (rule 20) refuses these four combinations in a class string; a muted chip uses `fg-muted`, `danger-fg-strong` or `success-fg-strong`. (src: frontend/src/test/theme-contrast.test.ts#NOT_IN_LIGHT) (spec: DESIGN.md, section "Colours: tokens, not palette classes")
19. Two more checks sit in the same file. Every token a pair names is defined in the light block, and the `.dark` block may only override a name that the light block defines (a token only in `.dark` fails). The test also checks every `.hljs-*` colour in `src/styles/markdown.css` against the code box (the `muted` token) at 4.5:1 in each theme, and that the dark set colours every class the light set colours. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined") (test: frontend/src/test/theme-contrast.test.ts#"define the same names in both themes, or inherit them") (test: frontend/src/test/theme-contrast.test.ts#"has a dark set for every class the light set colours")
20. `frontend/src/test/theme-colours.test.ts` is the guard that keeps a light-only colour out of the source. It scans every `.ts`, `.tsx` and `.css` file under `src/`, except `*.test.ts(x)` files and the `test/` folder, and fails on: a Tailwind palette class (a colour family such as `gray` or `red`, or `white` or `black`, after one of the colour utilities: `bg`, `text`, `border`, `ring`, `ring-offset`, `divide`, `outline`, `fill`, `stroke`, `from`, `via`, `to`, `decoration`, `caret`, `accent`, `shadow`, `inset-ring`, `inset-shadow`, `text-shadow`, `drop-shadow`, `placeholder`, with variants and opacity suffixes allowed); an arbitrary colour value (`bg-[#fff]`, `text-[red]`, `bg-[var(--x)]`, the `bg-(--x)` shorthand); a colour inside a longer arbitrary value (`shadow-[0_0_0_1px_#000]`); an arbitrary property with a colour (`[background-color:#fff]`); a hex literal alone in a string, or a six- or eight-digit hex inside a string; a colour function in a string (`rgb(`, `hsl(`, `oklch(` and the like); a named colour in an attribute or style (`fill="white"`, `color: 'red'`); and a canvas colour assigned from a literal (`fillStyle`, `strokeStyle`, `shadowColor`). In a stylesheet, outside the `:root`, `.dark` and `@theme inline` blocks, it fails on a palette utility, a raw palette variable and a literal colour in a declaration; a line with `.hljs-` is exempt. (src: frontend/src/test/theme-colours.test.ts#RULES) (test: frontend/src/test/theme-colours.test.ts#"finds no palette class, arbitrary colour or colour literal") (spec: DESIGN.md, section "Colours: tokens, not palette classes")
21. The guard also fails a class string that puts `fg-faint`, `danger-fg` or `success-fg` on `muted` or `muted-strong`, or `fg-faint` on `selected` or `selected-strong`. Each string literal is one unit, so the two branches of a ternary are two units. (src: frontend/src/test/theme-colours.test.ts#TINTS) (test: frontend/src/test/theme-colours.test.ts#"flags %s")
22. A line that must keep a literal because it is data, not styling, carries a `// theme-ok: <reason>` comment with a reason of at least 10 characters. A block that must stay literal (the starter HTML of an email template) is bracketed by `theme-ok-begin: <reason>` and `theme-ok-end` lines and counts once. The count is capped at `MAX_THEME_OK`, 8, and raising the cap is a reviewed change. At the commit this note was verified there are exactly 8 uses: two in `charts/exportImage.ts`, and one each in `MFAEnrollForm.tsx` (a QR code must stay dark on white), `reports/exportElement.ts`, `lib/theme.ts` (the browser chrome colour), `admin/settings/sections/IconSection.tsx`, `admin/settings/EmailTemplatesTab.tsx` (the block form) and `admin/StatusesPage.tsx`, so the cap is full. (src: frontend/src/test/theme-colours.test.ts#MAX_THEME_OK) (test: frontend/src/test/theme-colours.test.ts#"honours theme-ok: with a reason of at least 10 characters, and only then") (test: frontend/src/test/theme-colours.test.ts#"uses theme-ok: at most ${MAX_THEME_OK} times")
23. `frontend/e2e/axe-theme.spec.ts` checks the pages as painted: axe runs the rules `color-contrast`, `label`, `button-name`, `link-name`, `select-name` and the `aria-*` rules named in the file, on 17 pages at 1280 px and on two of them (login and ticket list) at 375 px, once in the light theme and once in the dark, against the mocked API. It first asserts the page really is in the theme under test. A violation is fixed at the token or in the component, not silenced in the spec. (test: frontend/e2e/axe-theme.spec.ts#"axe, ${theme} theme, 1280px") (test: frontend/e2e/axe-theme.spec.ts#"axe, ${theme} theme, 375px") (spec: DESIGN.md, section "Colours: tokens, not palette classes")

### The text limit

24. `TextLimit` shows nothing for short text. Near the limit it shows a count in bytes (for example `46,000 / 50,000 bytes`); past the limit it says "This is N% over the size limit (50,000 bytes). Letters outside basic English and emoji take 2 to 4 bytes each. Shorten it to send." The count is UTF-8 bytes from `TextEncoder`, not characters. The limit is `MAX_TEXT_BYTES`, 50,000. The count appears from 90 percent, that is 45,000 bytes or more (`nearLimit`). N is the number of bytes over the limit as a percentage of the limit, rounded up with integer arithmetic, so one byte over reads as 1% over. (src: frontend/src/components/TextLimit.tsx#TextLimit) (src: frontend/src/lib/textLimit.ts#textBytes) (src: frontend/src/lib/textLimit.ts#MAX_TEXT_BYTES) (src: frontend/src/lib/textLimit.ts#nearLimit) (test: frontend/src/lib/textLimit.test.ts#"is the server limit, counted in bytes as the server counts") (test: frontend/src/lib/textLimit.test.ts#"is near from 90 percent") (test: frontend/src/components/TextLimit.test.tsx#"explains bytes and never says characters") (test: frontend/src/components/TextLimit.test.tsx#"shows the count in bytes near the limit")
25. What a screen reader hears is separate from what is shown, so that a count that changes on each keystroke is not read on each keystroke. The visible count and percent are in no live region. Crossing 90 percent from below is announced once, "Approaching the size limit", in a polite status region (`aria-live="polite"`, visually hidden, empty until something is announced); when the text drops from over the limit into the band from 90 percent up, the region says "Back under the size limit"; dropping below 90 percent clears it. Going over is announced by a visually hidden element with `role="alert"` whose sentence is fixed ("This text is over the size limit (50,000 bytes). Shorten it to send.") and holds no percent, so it is not read again as the count changes; the status region stays empty then. The announcement is derived while rendering from the level the previous render had (`ok`, `near` or `over`), so it changes only when the level changes. (src: frontend/src/components/TextLimit.tsx#TextLimit) (test: frontend/src/components/TextLimit.test.tsx#"keeps the visible count out of every live region") (test: frontend/src/components/TextLimit.test.tsx#"announces "Approaching the size limit" once on crossing 90 percent, and not again as you type") (test: frontend/src/components/TextLimit.test.tsx#"going over is announced by the alert alone: one alert, a quiet status region, and a constant message") (test: frontend/src/components/TextLimit.test.tsx#"announces coming back under the limit once") (test: frontend/src/components/TextLimit.test.tsx#"clears the announcement when the text is short again")
26. The limit matches the server's: `ticket.MaxDescriptionLength` is 50,000 and `MaxReplyLength` equals it, and the service compares `len()` of the text, which is bytes, so the forms count the same way and a text they let through is one the server takes. `isOverLimit` skips encoding when the text has 16,666 UTF-16 units or fewer, since three bytes per unit is the most a unit can take. `TextLimit` is used by the new-ticket page, the guest submit page (`/submit`), the reply box of the guest ticket page (`/g`) and the reply composer. See [[text-formatting]]. (src: backend/internal/domain/ticket/service.go#MaxDescriptionLength) (src: backend/internal/domain/ticket/service.go#MaxReplyLength) (src: frontend/src/lib/textLimit.ts#isOverLimit) (test: frontend/src/lib/textLimit.test.ts#"16,667 three-byte characters are over; 16,666 are not")

### Charts

27. The chart tones are `blue`, `green`, `amber`, `red` and `gray`. A tone is a text colour class (`TONE_CLASS`: `text-chart-blue` and so on), and every mark is drawn in `currentColor`, so a mark follows the theme through the `chart-*` tokens (the 600 shades in light, and the 400 shades in dark; the exception in light is `chart-gray`, see the open question). (src: frontend/src/components/charts/tones.ts#TONE_CLASS) (spec: DESIGN.md, section "Charts and exports")
28. `BarChart` takes `rows` (`key`, `label`, `value`), `ariaLabel`, `tone` (default `blue`), `formatValue` (default `String`) and `emptyText`. It draws one SVG with a 28 px row per bar and an 18 px bar centred in its row, in a 100-unit-wide viewBox stretched to the column (`preserveAspectRatio="none"`), with no text inside the SVG. The labels (a column of at most 40 percent of the width) and the values are HTML beside it, so they wrap, truncate and scale like the page, and row i of the SVG is the 28 px beside label i. Every row is also in a visually hidden table (caption `ariaLabel`, columns "Label" and "Value"). (src: frontend/src/components/charts/BarChart.tsx#BarChart) (test: frontend/src/components/charts/BarChart.test.tsx#"draws one svg with a 28px row per bar, 18px high, no text in it") (test: frontend/src/components/charts/BarChart.test.tsx#"carries every row in a visually hidden table")
29. `BarChart` sizes each bar against the largest value, truncates a long label with the full label in its `title`, and with no rows or every value zero shows `emptyText` in place of the chart and nothing else. (test: frontend/src/components/charts/BarChart.test.tsx#"sizes each bar against the largest value") (test: frontend/src/components/charts/BarChart.test.tsx#"puts the full label in title on a one-line truncated label") (test: frontend/src/components/charts/BarChart.test.tsx#"keeps its place and says so with %s")
30. `AreaChart` takes `labels` (oldest first), `series` (`key`, `label`, `values`, `tone`), `ariaLabel`, `height` (CSS px, default 160), `formatLabel`, `formatValue` and `emptyText`. It draws, for each series in order (the first underneath), an area at 15 percent opacity and a two-pixel line with a non-scaling stroke, and one baseline (one pixel, in the gray tone); the viewBox is 100 units wide and `height` high, and there is no text inside the SVG. Points are evenly spaced from x = 0 to x = 100 (a single value sits at the centre), and y is the value over the axis maximum. The axis maximum is the nice ceiling of the largest value (the smallest of 1, 2 or 5 times a power of ten at or above it; zero or less gives 1); it is the only y-axis label, printed at the top of a column left of the picture, and the first and last x labels (through `formatLabel`) sit below the picture. Every value is also in a visually hidden table (a row per label, a column per series), inside a `figure` that is positioned and clips its overflow, so the hidden table cannot widen the document. Under the picture a legend lists each series with its total. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (src: frontend/src/components/charts/geometry.ts#niceCeiling) (src: frontend/src/components/charts/geometry.ts#pointsFor) (test: frontend/src/components/charts/AreaChart.test.tsx#"renders one area and one line per series, and one baseline") (test: frontend/src/components/charts/AreaChart.test.tsx#"puts every value in a visually hidden table") (test: frontend/src/components/charts/AreaChart.test.tsx#"contains its hidden table in a positioned, clipping figure") (test: frontend/src/components/charts/AreaChart.test.tsx#"shows the axis maximum as the nice ceiling of the largest value") (test: frontend/src/components/charts/geometry.test.ts#"spaces thirty values evenly from 0 to width")
31. `AreaChart` shows `emptyText` in place of the marks when every value is zero or there are no labels; the legend, with its totals, stays. It throws `AreaChart: series "<key>" has N values for M labels` when a series length differs from the label count. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (test: frontend/src/components/charts/AreaChart.test.tsx#"shows emptyText instead of the marks when every value is 0") (test: frontend/src/components/charts/AreaChart.test.tsx#"shows emptyText when there are no labels") (test: frontend/src/components/charts/AreaChart.test.tsx#"throws when a series length differs from the labels")
32. `ChartLegend` is a list; each item is a small square in the tone (`bg-current` with the tone class, hidden from assistive technology), the label and, when given, a value in tabular figures. (src: frontend/src/components/charts/ChartLegend.tsx#ChartLegend) (test: frontend/src/components/charts/AreaChart.test.tsx#"shows each series label in the legend")
33. `VolumeTrend` takes the API's volume object (`days`, each with a date, `created` and `resolved`) and draws an `AreaChart` of two series, Created in blue and Resolved in green, with the first and last labels as day and month (`26 Oct`, read from the date's own parts so a zone west of Greenwich does not show the day before). Its default `ariaLabel` is "Tickets created and resolved per day, last 30 days" and its default `emptyText` is "No tickets were created or resolved in the last 30 days."; a caller (the Reports page) may pass its own. The number of points is the number of days the API sends. The dashboard and the Reports page use it; the Reports page also uses `BarChart`. (src: frontend/src/components/charts/VolumeTrend.tsx#VolumeTrend) (test: frontend/src/components/charts/VolumeTrend.test.tsx#"draws Created in blue and Resolved in green over the 30 days") (test: frontend/src/components/charts/VolumeTrend.test.tsx#"labels the first and last day as day and month, from the date alone") (test: frontend/src/components/charts/VolumeTrend.test.tsx#"says what the caller says when it passes its own empty text") See [[kpi-reports]].
34. The chart's marks are SVG shapes with no text, so their words are the HTML beside them. (test: frontend/src/components/charts/AreaChart.test.tsx#"has no text inside the svg")

### Image export

35. The Reports page makes an image of a report from the page itself (#131): `readBoxes` reads the layout back as a list of boxes (`fill`, `border`, `text`, `image`) in document order and in CSS pixels relative to the element, and `paintPng` draws them on a canvas. There is no image library, no `Blob` and no object URL: the Content-Security-Policy allows `img-src 'self' data:` and nothing else, so every URL is a `data:` URL. (src: frontend/src/components/charts/exportImage.ts#readBoxes) (src: frontend/src/components/charts/exportImage.ts#paintPng)
36. `readBoxes` skips a subtree that matches `.sr-only` or `[data-export="skip"]` and one whose computed `visibility` is `hidden` or `display` is `none`. For an element with a size it paints a fill for a non-transparent background colour and a border for a border of non-zero width and a non-transparent colour (the top border's width, colour and the top-left radius stand for all four sides). Only an alpha of zero is transparent (`transparent`, an empty string, `rgba(...,0)` or `.../ 0`); a black `rgb(0, 0, 0)` is not. An `svg` becomes one image box and is not walked into. (src: frontend/src/components/charts/exportImage.ts#readBoxes) (src: frontend/src/components/charts/exportImage.ts#isTransparent) (test: frontend/src/components/charts/exportImage.test.ts#"skips .sr-only, [data-export=skip] and visibility:hidden subtrees") (test: frontend/src/components/charts/exportImage.test.ts#"paints nothing for a transparent background or a transparent border colour") (test: frontend/src/components/charts/exportImage.test.ts#"makes an image box of an svg and does not walk into it")
37. Text is read as the browser laid it out: one rectangle per character, characters whose top is within one pixel of the line's first are one line, trailing white space is dropped, a line of only white space is dropped, and a character the browser did not lay out (collapsed white space) is not painted. A label with `text-overflow: ellipsis` that overflows is cut to the parent's width with `…`, found by shortening until the measured text fits. (src: frontend/src/components/charts/exportImage.ts#linesFromCharRects) (test: frontend/src/components/charts/exportImage.test.ts#"emits one text box per browser line, wrapped where the screen wraps") (test: frontend/src/components/charts/exportImage.test.ts#"drops characters the browser did not lay out") (test: frontend/src/components/charts/exportImage.test.ts#"cuts an overflowing text-overflow:ellipsis label with … to the parent width") (test: frontend/src/components/charts/exportImage.test.ts#"does not cut an ellipsis label that fits")
38. `inlineSvg` copies a chart's SVG and writes the computed paint properties (`fill`, `fill-opacity`, `stroke`, `stroke-width`, `stroke-opacity`, `opacity`, `vector-effect`, with `currentColor` and the tone classes resolved to `rgb()`) onto each element as attributes, removes `class` and `style`, sets `width` and `height`, and returns a `data:image/svg+xml;charset=utf-8,` URL. The charts hold no text, so no font is needed. The live element is left alone. (src: frontend/src/components/charts/exportImage.ts#inlineSvg) (test: frontend/src/components/charts/exportImage.test.ts#"resolves colours from the computed style and strips class and style") (test: frontend/src/components/charts/exportImage.test.ts#"leaves the live element alone")
39. `contextBox` adds the strip under every image that says which period and filters it shows: a one-pixel rule on top (`#e5e7eb`), then 12 px text (`12px ui-sans-serif, system-ui, sans-serif`, `#6b7280`) one paragraph per entry, wrapped at spaces to the width inside 12 px padding, 16 px per line; the strip's height is 1 + 12 + 16 per line + 12. A word is never split. The two colours carry `theme-ok` comments: the export is always light. (src: frontend/src/components/charts/exportImage.ts#contextBox) (test: frontend/src/components/charts/exportImage.test.ts#"puts a 12 px muted line under a top border, 12 px padded") (test: frontend/src/components/charts/exportImage.test.ts#"wraps at spaces to the width inside the padding") (test: frontend/src/components/charts/exportImage.test.ts#"never splits a word, and keeps the break between inputs")
40. `paintPng` waits for `document.fonts.ready`, decodes each distinct image box, and paints at 2x unless twice the width or height passes 16,384 px, in which case 1x. If the PNG data URL is longer than 2 MiB (2 x 1024 x 1024 characters) at 2x it is painted again at 1x; if it is still over, it throws "the image is too large to download". It also throws "canvas is not available" without a 2D context, and "the image is too large to make" when the canvas gives back something that is not a PNG. (src: frontend/src/components/charts/exportImage.ts#paintPng)

    > [!question] No test pins this.
41. A rejection from any step of `paintPng`, such as an image that cannot be decoded, makes no PNG. (src: frontend/src/components/charts/exportImage.ts#paintPng) (test: frontend/src/components/charts/exportImage.test.ts#"rejects when an image cannot be decoded, and makes no PNG")
42. An image is always light, whatever theme the person uses (#709). `exportElement` reads the layout and the colours with the `dark` class taken off `<html>` and put back in the same synchronous call (`withLightTheme`), with `data-theme-switching` set so that a transition does not report the dark colour it is fading from, so no frame is painted in between. The class and the attribute are restored when reading throws. The background is the element's own computed background colour or its nearest ancestor's that has one, and `#ffffff` if none has. Painting is asynchronous and uses values already read; the file is then saved from the data URL. (src: frontend/src/components/reports/exportElement.ts#exportElement) (src: frontend/src/components/reports/exportElement.ts#backgroundOf) (src: frontend/src/lib/theme.ts#withLightTheme) (test: frontend/src/components/reports/exportElement.test.ts#"reads the page without the dark class and puts it back") (test: frontend/src/components/reports/exportElement.test.ts#"switches transitions off while it reads, and back on after") (test: frontend/src/components/reports/exportElement.test.ts#"puts the dark class back when reading throws") (spec: DESIGN.md, section "Charts and exports")
43. `useImageExport` holds one button's state: idle, busy (the button is disabled) or failed. A failure shows `IMAGE_FAILED`, "The image could not be created in this browser. Download the CSV for the same numbers.", beside the button until the next try, and nothing is saved. (src: frontend/src/components/reports/exportElement.ts#useImageExport) (src: frontend/src/components/reports/exportElement.ts#IMAGE_FAILED) (test: frontend/src/pages/ReportsPage.test.tsx#"is disabled and busy while the image is made, then works again") (test: frontend/src/pages/ReportsPage.test.tsx#"says so beside the button, and saves nothing, when the image cannot be made") (test: frontend/src/pages/ReportsPage.test.tsx#"the board button reports its own failure")

## Edge cases

1. A confirm dialog opened with no error shows no alert. (test: frontend/src/components/ui/confirm-dialog.test.tsx#"shows no alert when there is no error")
2. A bar chart row whose label is long keeps the full label in `title`. (test: frontend/src/components/charts/BarChart.test.tsx#"puts the full label in title on a one-line truncated label")
3. An area chart with a zero total for one series and a non-zero total for another still shows the zero total. (test: frontend/src/components/charts/AreaChart.test.tsx#"shows a zero total for a series that is zero while another is not")
4. A volume chart with every day at zero keeps its box and says so, with its legend totals at zero, and with no days at all it says so too. (test: frontend/src/components/charts/VolumeTrend.test.tsx#"keeps its box and says so when every day is zero") (test: frontend/src/components/charts/VolumeTrend.test.tsx#"is empty with no days at all")
5. A text of exactly 50,000 bytes is not over the limit, and 50,001 bytes is. (src: frontend/src/lib/textLimit.ts#isOverLimit) (test: frontend/src/lib/textLimit.test.ts#"is over only past the limit")
6. Text of two-byte letters is over the limit at 25,001 characters, and of three-byte characters at 16,667. (test: frontend/src/lib/textLimit.test.ts#"is over only past the limit") (test: frontend/src/lib/textLimit.test.ts#"16,667 three-byte characters are over; 16,666 are not")
7. A single-digit day and September show without padding or a long month ("5 Sep"). (test: frontend/src/components/charts/VolumeTrend.test.tsx#"formats a single-digit day and September without padding or a long month")
8. The percent over the limit is computed with integers, because 3,500 / 50,000 x 100 is 7.000000000000001 in floating point and would round up to 8 (the visible text for 53,500 bytes is "7% over"). (test: frontend/src/components/TextLimit.test.tsx#"%i bytes is %i%% over")

## Flows

```mermaid
flowchart LR
    CFG[components.json] --> UI[components/ui files]
    IDX[index.css tokens] --> CLS[Tailwind classes]
    CLS --> UI
    UI --> PAGES[pages and components]
    CHART[charts: SVG marks plus HTML labels] --> PAGES
    GUARD[theme-contrast and theme-colours tests] -. read .-> IDX
```

Caption: how a component reaches a page, and where a chart's marks and its words come from; the two token tests read `index.css` and fail the build when a pair or a literal colour is wrong. (src: frontend/components.json:1) (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined")

```mermaid
sequenceDiagram
    participant P as Reports page
    participant E as exportElement
    participant T as withLightTheme
    participant I as exportImage
    P->>E: element, context lines, filename
    E->>E: set data-theme-switching
    E->>T: read in the light theme
    T->>I: readBoxes, contextBox (dark class off)
    I-->>T: boxes and strip
    T-->>E: restore dark class
    E->>E: clear data-theme-switching
    E->>I: paintPng(boxes, size, background)
    I-->>E: PNG data URL
    E->>P: save the file
```

Caption: the image export. The layout is read synchronously with the dark class off; painting is asynchronous and uses the values already read. (src: frontend/src/components/reports/exportElement.ts#exportElement) (src: frontend/src/components/charts/exportImage.ts#paintPng)

## Interfaces

### REST

Not applicable: components call the API through the pages. See [[api-client-and-data]].

### MCP tools

Not applicable.

### UI

- `frontend/src/components/ui/`: `badge.tsx#Badge`, `button.tsx#Button`, `card.tsx#Card` (with `CardHeader`, `CardTitle`, `CardContent`, `CardFooter`), `confirm-dialog.tsx#ConfirmDialog`, `input.tsx#Input`, `label.tsx#Label`, `select.tsx#Select`, `spinner.tsx#Spinner`, `textarea.tsx#Textarea`.
- `frontend/src/components/charts/`: `AreaChart.tsx#AreaChart`, `BarChart.tsx#BarChart`, `VolumeTrend.tsx#VolumeTrend`, `ChartLegend.tsx#ChartLegend`, with `exportImage.ts`, `geometry.ts` (`niceCeiling`, `pointsFor`, `linePath`, `areaPath`), `tones.ts` and the barrel `index.ts`, which re-exports the four components, the geometry functions and the tones.
- `frontend/src/components/TextLimit.tsx#TextLimit`: the byte-count limit beside a text box.
- `frontend/src/components/reports/exportElement.ts`: `exportElement` and `useImageExport`.

The non-test `.ts` and `.tsx` files in each folder, counted with `find` at 8e0829e9: `components/ui` 9, `components/charts` 8; there are 6 test files in the two folders together.

## Configuration

Settings keys: none. Environment variables: none. Build configuration is in `frontend/components.json` and `frontend/vite.config.ts`. See [[env-vars]]. The UI libraries in `frontend/package.json` are `class-variance-authority`, `clsx`, `tailwind-merge`, `lucide-react` and `@radix-ui/react-dialog` (the others are in rule 10), with `tailwindcss` and `@tailwindcss/vite` as build dependencies. `axe-core` and `@axe-core/playwright` are development dependencies for the accessibility checks in the component unit tests and in the Playwright specs.

## Events and audit

Not applicable: no events or audit entries.

## Security notes

- No file under `frontend/src` uses `dangerouslySetInnerHTML`, and the lint configuration bans it (see [[frontend-architecture]], rule 20); `ConfirmDialog` takes a React node, not an HTML string. The image export builds `data:` URLs only and uses no `Blob` or object URL, because the CSP allows `img-src 'self' data:`. (src: frontend/src/components/charts/exportImage.ts#inlineSvg)
- The text-limit count is in bytes because the server's limit is in bytes (rule 26). The server's own check is in [[text-formatting]].

## Tests that pin it

Counts are from a vitest run of these files at 8e0829e9 (441 tests in 11 files).

| File | Tests | Pins |
|---|---|---|
| `frontend/src/test/theme-contrast.test.ts` | 243 (96 light pairs, 100 dark pairs, 3 token-set checks, 44 highlight colours) | rules 17 to 19 |
| `frontend/src/test/theme-colours.test.ts` | 85 (41 flagged and 28 clean line probes, 5 flagged and 6 clean stylesheet probes, the `theme-ok` reason test, the token-block test and 3 whole-source checks) | rules 20 to 22 |
| `frontend/src/components/ui/confirm-dialog.test.tsx` | 3 | rules 7 and 8 |
| `frontend/src/components/TextLimit.test.tsx` | 18 | rules 24 and 25 |
| `frontend/src/lib/textLimit.test.ts` | 4 | rules 24 and 26 |
| `frontend/src/components/charts/AreaChart.test.tsx` | 16 | rules 30 and 31 |
| `frontend/src/components/charts/BarChart.test.tsx` | 8 | rules 28 and 29 |
| `frontend/src/components/charts/VolumeTrend.test.tsx` | 8 | rule 33 |
| `frontend/src/components/charts/geometry.test.ts` | 15 | rule 30 |
| `frontend/src/components/charts/exportImage.test.ts` | 37 | rules 35 to 41 |
| `frontend/src/components/reports/exportElement.test.ts` | 4 | rule 42 |

- `frontend/e2e/axe-theme.spec.ts`: the components in the real pages, in both themes (rule 23; see [[accessibility]]).
- `frontend/e2e/select.spec.ts`: the native select's focus ring and height (rule 6).
- `frontend/src/pages/admin/settings/sections/IconSection.test.tsx`: the pending state of the dialog (rule 8).

See [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]] for how the suites run.

## Rebuild checklist

- [ ] C1 Not applicable: no tables.
- [ ] C2 Not applicable: no routes.
- [ ] C3 Not applicable: no MCP tools.
- [ ] C4 Not applicable: no settings or env vars.
- [x] C5 Rules and edge cases numbered and cited.
- [ ] C6 Not applicable: no events or audit entries.
- [x] C7 Components and charts named by path.
- [x] C8 Tests named above.
- [ ] C9 Related ADRs: none.
- [x] C10 Open questions below.
- [x] C11 Facts stated in the note.
- [x] Feature-specific: the component list and variants with their classes, every token with its light and dark value, the contrast pairs and the colour guard, the text-limit count and its announcements, the chart shape rules and the image export limits.

## Open questions

> [!question] DESIGN.md, section "Charts and exports", says: "The reports and the dashboard trend draw their marks in `currentColor` from the chart tone classes, which are now the `chart-*` tokens: the 600 shades in light, the 400 shades in dark (each at least 3:1 on the dark card)." The code in `frontend/src/index.css` defines the light `--chart-gray` as `var(--color-gray-500)` and the dark one as `var(--color-gray-400)`; the other four light chart tokens are 600 shades (`blue-600`, `green-600`, `amber-600`, `red-600`).
