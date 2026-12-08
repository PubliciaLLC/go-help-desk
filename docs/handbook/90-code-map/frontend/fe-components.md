---
title: "Code map: frontend/src/components"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - frontend/src/components/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-components, shared UI components code map]
---
# Code map: frontend/src/components

`frontend/src/components`

## Responsibility

This folder holds the React components that more than one page uses: the application layout and its navigation, the banners that show server notices and insecure-configuration warnings, the ticket building blocks (the reply composer, attachment list, requester picker, follower panel, audit feed, filters), the admin sections, the chart and report components, the Markdown editor, the appearance switch, and a small set of styled primitives. Pages live in `frontend/src/pages` ([[fe-pages]]); this folder does not own a route.

The folder has 178 files including tests. Of those, 59 sit at the top level (20 non-test) and the rest in eight subfolders. Counts were taken with `git ls-tree` at the code commit `77ea943e4f5d8972c9df203dafea4d00cc39ee6a` (at `886631b18f9ba3a9c5a949dc7a1539b284799d34` the counts were 177 and 58; the pinned sha before the S1 change had 175, 56 and 18). The one new file since then is the secrets-at-rest test of `InsecureConfigBanner`.

## Imports

- Allowed: the API folder (`frontend/src/api`), the helpers (`frontend/src/lib`), the stores (`frontend/src/store`), the hooks (`frontend/src/hooks`), and the primitives in `components/ui`.
- Forbidden by the frontend rules: the pages. A component does not import a page. The rule is not checked by a tool in this folder; the lint configuration is in `frontend/eslint.config.js`, which was not read for this note.

## Folders

| Folder | Non-test files | What it holds |
|---|---|---|
| `components/` (top level) | 20 | The layout and the shared widgets: (src: frontend/src/components/FactorBoxes.tsx#SessionsBox) and (src: frontend/src/components/FactorBoxes.tsx#AppsBox), the two unticked boxes of a factor change (S1); (src: frontend/src/components/FactorChangeNotice.tsx#FactorChangeNotice), the one-line outcome of a factor change; (src: frontend/src/components/FactorChangeNotice.tsx#EndUnverifiedControl), the end control of the Sign out everywhere section (rendered only on the Account page; the cleanup screen calls the same API with its own button); (src: frontend/src/components/Layout.tsx#Layout), (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog), (src: frontend/src/components/ServerNoticeBar.tsx#ServerNoticeBar), (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (the insecure-configuration notices, which since 1.3.0 also show the two secrets-at-rest notices from `secrets_at_rest` in the security warnings: `secrets-at-rest-unreadable` (severity failure, listing the location of each stored secret that does not open under this SESSION_SECRET) and `secrets-at-rest-plaintext` (severity config, secrets found in clear and sealed at start); both reflect the start's report and hold until a restart), (src: frontend/src/components/TicketText.tsx#TicketText) (the rendered post), (src: frontend/src/components/AttachmentUpload.tsx#AttachmentUpload), (src: frontend/src/components/AuditDiff.tsx#AuditDiff), (src: frontend/src/components/AuditProvenance.tsx#AuditProvenance), (src: frontend/src/components/ConnectionRow.tsx#ConnectionRow), (src: frontend/src/components/PasskeyEnrollForm.tsx#PasskeyEnrollForm), (src: frontend/src/components/MFAEnrollForm.tsx#MFAEnrollForm), (src: frontend/src/components/TagInput.tsx#TagInput), (src: frontend/src/components/TextLimit.tsx#TextLimit), (src: frontend/src/components/BrandLogo.tsx#BrandLogo), and the section components for API keys, connected apps, email notifications and appearance. |
| `components/ticket/` | 19 | The ticket page's parts: (src: frontend/src/components/ticket/ReplyComposer.tsx#ReplyComposer), (src: frontend/src/components/ticket/AttachmentList.tsx#AttachmentList) and `QuarantineBanner`, (src: frontend/src/components/ticket/RequesterPicker.tsx#RequesterPicker), `FollowersPanel.tsx`, `LinkedTicketsPanel.tsx`, `CustomFieldsPanel.tsx`, `ClassificationPanel.tsx`, (src: frontend/src/components/ticket/AuditFeed.tsx#AuditFeed), (src: frontend/src/components/ticket/FilterDialog.tsx#FilterDialog), `TicketFilters.tsx`, `FilterChips.tsx`, `SLAIndicator.tsx`, `StatusDot.tsx`, `ReplyMatch.tsx` and `requester.ts`. |
| `components/admin/` | 17 | Admin form sections: the attachment size and guest size sliders, expiry fields, the scope picker for API keys and OAuth clients, the sortable list, the connection cards, and the shared `Section.tsx` and `KeyLimits.tsx`. |
| `components/charts/` | 8 | `AreaChart.tsx`, `BarChart.tsx`, `VolumeTrend.tsx`, `ChartLegend.tsx`, and the geometry, tone and image-export helpers. |
| `components/dashboard/` | 3 | `QueueStrip.tsx`, `NeedsAttention.tsx`, `AdminHealthCard.tsx`. |
| `components/reports/` | 3 | `ReportCard.tsx`, `ReportsControls.tsx`, and `exportElement.ts`. |
| `components/editor/` | 3 | (src: frontend/src/components/editor/MarkdownEditor.tsx#MarkdownEditor), `MilkdownView.tsx`, and `editorCore.ts`. |
| `components/theme/` | 3 | (src: frontend/src/components/theme/RootShell.tsx#RootShell) (the shell that adds the appearance switch to pages without a sidebar), (src: frontend/src/components/theme/ThemeController.tsx#ThemeController), `ThemeSwitch.tsx`. |
| `components/ui/` | 9 | The styled primitives: `button.tsx`, `input.tsx`, `textarea.tsx`, `select.tsx`, `label.tsx`, `badge.tsx`, `card.tsx`, `spinner.tsx`, and `confirm-dialog.tsx`. The file `components.json` at the frontend root is the shadcn configuration for them (`frontend/components.json`, aliases `@/components/ui`, `@/lib/utils`). |

## Rules the code states

1. `RootShell` adds the appearance switch to pages that have no sidebar ((src: frontend/src/components/theme/RootShell.tsx#RootShell); the router's comment says the same).
2. `ReauthDialog` is the step-up dialog that the API client opens when the server asks for a fresh proof (src: frontend/src/components/ReauthDialog.tsx#ReauthDialog) (src: frontend/src/lib/reauth.ts#reauth).
3. A post's Markdown is rendered by `TicketText`, which is one of the files that uses the Markdown runner ((src: frontend/src/components/TicketText.tsx#TicketText); the pipeline and its limits are in [[fe-lib]]).

## Who calls it

- `frontend/src/router.tsx` uses `RootShell` (the router's import list).
- `Layout` is rendered in 21 non-test page files under `frontend/src/pages` (`grep -rln '<Layout'`, counted at the pinned sha; (src: frontend/src/components/Layout.tsx#Layout)).
- `frontend/src/App.tsx` renders `ReauthDialog` ((src: frontend/src/App.tsx#App), and the import from `./components/ReauthDialog`).

## Tests

Most components have a `.test.tsx` beside them. Named for this note, not read in full:

- `frontend/src/components/reauth-dialog.test.tsx`: the step-up dialog.
- `frontend/src/components/InsecureConfigBanner.secrets-at-rest.test.tsx`: the two secrets-at-rest notices, and no notice when every stored secret opens and none was in clear or the report is from a server that predates the field (seven cases; names only).
- `frontend/src/components/TicketText.xss.test.tsx`, `TicketText.spoofing.test.tsx`, `TicketText.hardening.test.tsx`: the rendering of untrusted post text.
- `frontend/src/components/theme/RootShell.test.tsx` and `frontend/src/components/theme/ThemeSwitch.test.tsx`: the shell and the switch. Names only.
- `frontend/src/components/ticket/AttachmentList.test.tsx`, `audit-feed-custom-field.test.tsx` and `audit-feed-follow.test.tsx`: names only.

The tests run with `vitest run`. None was run for this note.

## Chapters it serves

- [[ticket-lifecycle]], [[followers-and-activity]], [[attachment-upload-and-storage]], [[attachment-reputation]], [[cti-classification]], [[custom-fields]] (the ticket components).
- [[text-formatting]] (`TicketText`, `MarkdownEditor`).
- [[dashboard]], [[kpi-reports]] (dashboard and report components).
- [[sla-tracking]] (`SLAIndicator`).
- [[mfa-totp]], [[passkeys]], [[authn-overview]] (the enrolment forms and the reauth dialog).
- [[appearance-dark-mode]] (`RootShell`, `ThemeSwitch`).
- [[update-check]] and [[rate-limits]] (the notices in `ServerNoticeBar` and `InsecureConfigBanner`).

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every component a page uses is named by path (C7)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The text and attachment rules that the components show are linked to their feature chapters, not restated

## Open questions

> [!question] This note lists the folders and the main components, not each of the 178 files. The `admin` and `ticket` subfolders hold the most files. A complete per-file table is not in the vault yet.
