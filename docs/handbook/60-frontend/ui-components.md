---
title: UI components, styling tokens and charts
type: note
area: frontend
owner_area: frontend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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
  - frontend/package.json
design_sections:
  - "Colours: tokens, not palette classes"
  - The switch
migrations: []
openapi_tags: []
aliases: [shadcn, design tokens, charts, ConfirmDialog]
---
# UI components, styling tokens and charts

The page's building blocks are a small set of shadcn/ui-style components in `frontend/src/components/ui/`, a token layer in `frontend/src/index.css` that Tailwind turns into utility classes, and a set of SVG chart components in `frontend/src/components/charts/`. This note covers the component set and its variants, the confirmation dialog, the colour tokens and where they are checked, the text-size limit component, and the chart components and their accessibility shape. The pages that use them are in [[fe-pages]] and [[fe-components]].

**Spec:** `DESIGN.md`, sections "Colours: tokens, not palette classes" and "The switch". The chart and export sections in DESIGN.md are not summarised here; their code is cited where used. DESIGN.md wins on conflict.

## Scope

In: the shadcn configuration, the nine files in `components/ui/`, the button variants, the confirmation dialog, the colour tokens and their contrast test, the `cn` helper, the byte-count text limit, and the chart components.
Out: the theme switch ([[theme-and-no-flash]]); the drawer and the sidebar ([[small-screens]]); the focus and contrast checks in the browser ([[accessibility]]); the export of a chart to an image beyond its theme rule (see rule 16).

## Concepts

- **shadcn/ui style**: copied component source, not a library. The files are in this repository and are edited in place. See [[glossary]].
- **Token**: a named colour such as `primary` or `danger`, defined once for each theme in `index.css`, and used as a Tailwind class such as `bg-primary`.
- **Tone**: a chart colour name (`blue`, `green`, `amber`, `red`, `gray`), drawn as text colour so the marks follow `currentColor`.

## Data

Not applicable: no tables.

## Rules

1. The component configuration is shadcn's `default` style, with a `neutral` base colour and CSS variables on. The Tailwind stylesheet is `src/index.css`, and the path aliases are `@/components`, `@/lib/utils`, `@/components/ui`, `@/lib`, and `@/hooks`. Server components are off. (src: frontend/components.json:1)
2. The `components/ui` folder holds nine component files: `badge`, `button`, `card`, `confirm-dialog`, `input`, `label`, `select`, `spinner` and `textarea`. Eight are plain components over a native element. `confirm-dialog` wraps the Radix dialog (rule 6), and `button` and `badge` build their classes with `class-variance-authority`. (src: frontend/src/components/ui/button.tsx#Button) (src: frontend/src/components/ui/select.tsx#Select)
3. A button has six variants (`default`, `destructive`, `outline`, `secondary`, `ghost`, `link`) and four sizes (`default`, `sm`, `lg`, `icon`). The default variant is `default` and the default size is `default`. (src: frontend/src/components/ui/button.tsx#buttonVariants) (src: frontend/src/components/ui/button.tsx#Button)
4. Every button carries a `focus-visible` ring, and a disabled button has no pointer events and half opacity. (src: frontend/src/components/ui/button.tsx#buttonVariants)
5. The native select draws its focus ring as an outline, not a box shadow, because WebKit drops a box shadow on a native `select` (the comment cites #561). (src: frontend/src/components/ui/select.tsx#Select)
6. `ConfirmDialog` is a Radix dialog with a title, an optional description, an optional error line (`role="alert"`, which stays open), a cancel button, and a confirm button. Its defaults are: confirm label `Delete`, cancel label `Cancel`, and `destructive` on. (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog)
7. The confirm button of `ConfirmDialog` calls `onConfirm`, and both buttons are disabled while `isPending` is true; the confirm button then reads "Working…". (src: frontend/src/components/ui/confirm-dialog.tsx#ConfirmDialog) (test: frontend/src/components/ui/confirm-dialog.test.tsx#"calls onConfirm from the confirm button")
8. Only `@radix-ui/react-dialog` is imported by the source. Seven other Radix packages are declared in `frontend/package.json` and no file under `frontend/src`, `frontend/e2e` or `frontend/scripts` imports them. (src: frontend/package.json:21) See the open question below.
9. `cn(...inputs)` joins class names with `clsx` and merges Tailwind conflicts with `tailwind-merge`, so a later class wins. (src: frontend/src/lib/utils.ts#cn)
10. The colour tokens are defined twice in `frontend/src/index.css`, once for light and once in a `.dark` block, and are mapped in an `@theme inline` block to Tailwind colour names such as `--color-primary: var(--primary)`. The dark variant is `.dark` on the root element. The contrast test reads these definitions from the file. The Tailwind names, the `--color-*` lines of that block, fall into families: surfaces (`canvas`, `card`, `popover`, `background`, `subtle`, `muted`, `muted-strong`, `overlay`, `code`, `highlight`, `inverse`); text (`fg`, `fg-muted`, `fg-soft`, `fg-faint`, `foreground`, `link`); lines and focus (`border`, `border-strong`, `input`, `ring`); selection (`selected`, `selected-fg`, `selected-strong`); the brand (`primary`, `primary-foreground`, `primary-hover`, `secondary`, `accent`, and their `-foreground` partners); and five meanings (`danger`, `warning`, `success`, `info`, `attention`). Each meaning has a `-soft` tone, a `-fg` text token and a `-border` token. All but `attention` are also a class on their own (`bg-danger`) and have `-fg-strong` and `-foreground`; `attention` has only its three. `danger` and `success` have `-hover`. The five chart colours are `chart-blue`, `chart-green`, `chart-amber`, `chart-red` and `chart-gray`. `index.css` is the full list. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined")
11. Every token that a pair names is defined in both themes. (test: frontend/src/test/theme-contrast.test.ts#"every token a pair names is defined")
12. Each text token has at least 4.5:1 contrast against each surface it may sit on, and the focus ring and chart colours have at least 3:1 against the card and canvas. The test computes the ratios from the token values in `index.css` and fails a pair that falls short. (test: frontend/src/test/theme-contrast.test.ts#"%s on %s is at least %d:1") (test: frontend/src/test/theme-contrast.test.ts#"the engine agrees with known values")
13. `TextLimit` shows nothing for short text. Near the limit it shows a count in bytes; past the limit it says the text is over the limit and explains that letters outside basic English take 2 to 4 bytes. The count is UTF-8 bytes from `TextEncoder`, not characters. The limit is `MAX_TEXT_BYTES`, 50,000 bytes. The count appears at 90 percent, that is 45,000 bytes or more (`nearLimit`, `frontend/src/lib/textLimit.ts`). Past the limit the text says how many percent over it is. Crossing 90 percent is announced once, "Approaching the size limit", and, when the text drops from over the limit into the band from 90 percent up, "Back under the size limit", in a polite status region. Dropping below 90 percent says nothing. Going over the limit is announced by an alert with a fixed sentence (`frontend/src/components/TextLimit.tsx`). (src: frontend/src/components/TextLimit.tsx#TextLimit) (src: frontend/src/lib/textLimit.ts#textBytes) (src: frontend/src/lib/textLimit.ts#MAX_TEXT_BYTES) (test: frontend/src/lib/textLimit.test.ts#"is the server limit, counted in bytes as the server counts") (test: frontend/src/components/TextLimit.test.tsx#"explains bytes and never says characters")
14. The text-limit count is kept out of every live region, so a screen reader is not told each keystroke. (test: frontend/src/components/TextLimit.test.tsx#"keeps the visible count out of every live region")
15. The chart tones are `blue`, `green`, `amber`, `red` and `gray`. A tone is a text colour class (`TONE_CLASS`), and every mark is drawn in `currentColor`. (src: frontend/src/components/charts/tones.ts#TONE_CLASS)
16. When an image of a report is made, the page is read with the light theme applied, so the image is the same in either theme. (src: frontend/src/components/reports/exportElement.ts#exportElement) (src: frontend/src/lib/theme.ts#withLightTheme)
17. `BarChart` draws one SVG with a 28 px row per bar and an 18 px bar, with no text inside the SVG. The labels and values are HTML beside it, and every row is also in a visually hidden table. (src: frontend/src/components/charts/BarChart.tsx#BarChart) (test: frontend/src/components/charts/BarChart.test.tsx#"draws one svg with a 28px row per bar, 18px high, no text in it") (test: frontend/src/components/charts/BarChart.test.tsx#"carries every row in a visually hidden table")
18. `BarChart` sizes each bar against the largest value, and a long label is truncated with the full label in its `title`. (test: frontend/src/components/charts/BarChart.test.tsx#"sizes each bar against the largest value") (test: frontend/src/components/charts/BarChart.test.tsx#"puts the full label in title on a one-line truncated label")
19. `AreaChart` draws one area and one line per series and a baseline, with no text inside its SVG, and puts every value in a visually hidden table inside a positioned, clipping figure. The axis maximum is the nice ceiling of the largest value. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (src: frontend/src/components/charts/geometry.ts#niceCeiling) (test: frontend/src/components/charts/AreaChart.test.tsx#"renders one area and one line per series, and one baseline") (test: frontend/src/components/charts/AreaChart.test.tsx#"puts every value in a visually hidden table")
20. `AreaChart` shows `emptyText` in place of the marks when every value is zero, or when there are no labels. It throws when a series length differs from the label count. (src: frontend/src/components/charts/AreaChart.tsx#AreaChart) (test: frontend/src/components/charts/AreaChart.test.tsx#"shows emptyText instead of the marks when every value is 0") (test: frontend/src/components/charts/AreaChart.test.tsx#"throws when a series length differs from the labels")
21. `VolumeTrend` draws two series of 30 days, Created in blue and Resolved in green, with the day and month as the first and last labels. (src: frontend/src/components/charts/VolumeTrend.tsx#VolumeTrend) (test: frontend/src/components/charts/VolumeTrend.test.tsx#"draws Created in blue and Resolved in green over the 30 days")
22. The image export (`exportImage.ts`) reads each box and its text from the computed style, skips `.sr-only`, `[data-export=skip]` and `visibility: hidden` subtrees, and paints nothing for a transparent background or border. (src: frontend/src/components/charts/exportImage.ts#readBoxes) (test: frontend/src/components/charts/exportImage.test.ts#"skips .sr-only, [data-export=skip] and visibility:hidden subtrees") (test: frontend/src/components/charts/exportImage.test.ts#"paints nothing for a transparent background or a transparent border colour")
23. The chart's marks are SVG shapes with no text, so their words are the HTML beside them. (test: frontend/src/components/charts/AreaChart.test.tsx#"has no text inside the svg")

## Edge cases

1. A confirm dialog opened with no error shows no alert. (test: frontend/src/components/ui/confirm-dialog.test.tsx#"shows no alert when there is no error")
2. A bar chart row whose label is long keeps the full label in `title`. (test: frontend/src/components/charts/BarChart.test.tsx#"puts the full label in title on a one-line truncated label")
3. An area chart with a zero total for one series and a non-zero total for another still shows the zero total. (test: frontend/src/components/charts/AreaChart.test.tsx#"shows a zero total for a series that is zero while another is not")
4. A volume chart with every day at zero keeps its box and says so. (test: frontend/src/components/charts/VolumeTrend.test.tsx#"keeps its box and says so when every day is zero")
5. A text of exactly 50,000 bytes is not over the limit, and 50,001 bytes is. (src: frontend/src/lib/textLimit.ts#isOverLimit) (test: frontend/src/lib/textLimit.test.ts#"is over only past the limit")

## Flows

```mermaid
flowchart LR
    CFG[components.json] --> UI[components/ui files]
    IDX[index.css tokens] --> CLS[Tailwind classes]
    CLS --> UI
    UI --> PAGES[pages and components]
    CHART[charts: SVG marks plus HTML labels] --> PAGES
    PAGES --> EXP[exportImage, light theme]
```

Caption: how a component reaches a page, and where a chart's marks and its words come from. (src: frontend/components.json:1) (src: frontend/src/components/charts/exportImage.ts#readBoxes)

## Interfaces

### REST

Not applicable: components call the API through the pages. See [[api-client-and-data]].

### MCP tools

Not applicable.

### UI

- `frontend/src/components/ui/`: `badge.tsx#Badge`, `button.tsx#Button`, `card.tsx#Card` (with `CardHeader`, `CardTitle`, `CardContent`, `CardFooter`), `confirm-dialog.tsx#ConfirmDialog`, `input.tsx#Input`, `label.tsx#Label`, `select.tsx#Select`, `spinner.tsx#Spinner`, `textarea.tsx#Textarea`.
- `frontend/src/components/charts/`: `AreaChart.tsx#AreaChart`, `BarChart.tsx#BarChart`, `VolumeTrend.tsx#VolumeTrend`, `ChartLegend.tsx#ChartLegend`, with `exportImage.ts` and `geometry.ts`.
- `frontend/src/components/TextLimit.tsx#TextLimit`: the byte-count limit beside a text box.

The source file count of each folder, counted with `find` at e732b69b (non-test `.ts` and `.tsx` files): `components/ui` 9, `components/charts` 8, `components/editor` 3.

## Configuration

Settings keys: none. Environment variables: none. Build configuration is in `frontend/components.json` and `frontend/vite.config.ts`. See [[env-vars]].

## Events and audit

Not applicable: no events or audit entries.

## Security notes

- Components render text as React text nodes; none of them takes HTML as a string (see [[frontend-architecture]], rule 20).
- The text-limit count is in bytes because the server's limit is in bytes (`lib/textLimit.ts` comment, which names the server constants). The server's own check is in [[text-formatting]].

## Tests that pin it

- `frontend/src/test/theme-contrast.test.ts`: the token definitions and the contrast pairs.
- `frontend/e2e/axe-theme.spec.ts`: the components in the real pages, in both themes (see [[accessibility]]).
- `frontend/src/components/ui/confirm-dialog.test.tsx`: the dialog.
- `frontend/src/components/TextLimit.test.tsx`: the byte count and its live region.
- `frontend/src/components/charts/*.test.tsx` and `exportImage.test.ts`, `geometry.test.ts`: the charts and the export.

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
- [x] Feature-specific: the component list and variants, the token mapping and its contrast test, the text-limit count, and the chart shape rules.

## Open questions

> [!question] Seven Radix packages are declared in `frontend/package.json` and not imported by any source file searched: `@radix-ui/react-select`, `react-dropdown-menu`, `react-label`, `react-separator`, `react-slot`, `react-toast` and `react-tooltip`. `@tanstack/react-query-devtools` is also declared and not imported. Rule 8 names the one Radix package that is imported. Whether the unused packages should be removed is for the owner to decide; a rebuilder does not need them.

> [!question] `Button`'s default variant uses the classes `bg-primary`, `text-primary-foreground` and `hover:bg-primary-hover`. These names are mapped in `index.css` (`--color-primary`, `--color-primary-foreground`, and the hover token). The contrast test covers the token pairs in its table; the axe check in `frontend/e2e/axe-theme.spec.ts` checks the rendered pages, so a button's pair is checked only where a listed page renders it.

> [!question] The text-limit component's comment says the server's limits are `ticket.MaxDescriptionLength` and `MaxReplyLength`. This note does not verify those constants or their values; see [[text-formatting]].
