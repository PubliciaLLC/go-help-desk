---
title: "Code map: frontend/src/lib"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - frontend/src/lib/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-lib, frontend helpers code map]
---
# Code map: frontend/src/lib

`frontend/src/lib`

## Responsibility

This folder holds the pure helpers and the small hooks the pages and components share. They are the rules that do not need React or a request: the limits a text field may hold, the rules for the return path after sign-in, the Markdown pipeline that turns a post into a safe tree (run in a Web Worker with a time budget), the mapping of audit entries to words, the KPI measures, the redirect allow-list checker, and the appearance helpers. Where a rule is enforced in the browser only, the file says so; the server enforces its own limits (see the chapters linked below).

The folder has 51 non-test modules and 39 test modules at the code commit `886631b18f9ba3a9c5a949dc7a1539b284799d34` (before the S1 change: 46 and 36), counted with `git ls-tree` on `frontend/src/lib`. The counts were not used in any rule.

## Imports

- Shared: (src: frontend/src/lib/utils.ts#cn) (class names). Modules import each other with relative paths or the `@/` alias.
- Used by the frontend: the `api` folder (`frontend/src/api/client.ts` imports `rememberReturnTo` from here) and third-party libraries for the Markdown pipeline (`markdownCore.ts` builds its parser from `unified` and `lowlight`; `markdownComponents.tsx` renders the tree). This folder does not import the stores or the pages; the import list was not measured with a tool.
- Forbidden by the lint rules: this folder is below the pages and components. The `lint-bans.test.ts` file under `frontend/src` checks banned imports; it was not read for this note.

## Key modules

### Limits and validation (rules a field must meet)

| Module | Rule and value | Symbols |
|---|---|---|
| `textLimit.ts` | The text limit is 50,000 bytes, counted with `TextEncoder` (UTF-8 bytes, not characters) (src: frontend/src/lib/textLimit.ts#MAX_TEXT_BYTES) (src: frontend/src/lib/textLimit.ts#textBytes). | `MAX_TEXT_BYTES`, `textBytes`, `isOverLimit`, `nearLimit` |
| `fieldLimits.ts` | A short text field is capped at 255 and a long one at 10,000 characters (src: frontend/src/lib/fieldLimits.ts#TEXT_CAP) (src: frontend/src/lib/fieldLimits.ts#LONG_TEXT_CAP). | `TEXT_CAP`, `LONG_TEXT_CAP`, `maxLengthHint`, `MaxLengthInput` |
| `ctiDescription.ts` | A category, type or item description is capped at 500 (src: frontend/src/lib/ctiDescription.ts#CTI_DESCRIPTION_MAX). | `trimDescription`, `mostSpecificDescription` |
| `attachmentLimit.ts` | The attachment size setting is 1 to 100 MB, default 25 (src: frontend/src/lib/attachmentLimit.ts#ATTACHMENT_MAX_MB_DEFAULT). | `shownAttachmentMaxMB` |
| `expiry.ts` | An expiry date may run to 2 years by default; `NO_LIMIT` is -1 (src: frontend/src/lib/expiry.ts#DEFAULT_MAX_YEARS) (src: frontend/src/lib/expiry.ts#NO_LIMIT). | `maxExpiryDate`, `pastLimit`, `expiryToISO` |
| `statusColor.ts` | A status colour is adjusted to a readable contrast (src: frontend/src/lib/statusColor.ts#readableStatusColor). | `contrastRatio`, `readableStatusColor` |

The server enforces its own limits. These modules let the form show them before the request.

### Return path and sign-in

| Module | What it does | Symbols |
|---|---|---|
| `returnTo.ts` | Remembers where a person was going when a session ended, for 15 minutes, in `sessionStorage`, and returns it only when `safeReturnPath` accepts it: a path that starts with `/`, with no control characters and no other origin (src: frontend/src/lib/returnTo.ts#RETURN_TO_TTL_MS) (src: frontend/src/lib/returnTo.ts#safeReturnPath). | `rememberReturnTo`, `takeReturnTo`, `forgetReturnTo` |
| `redirectAllowList.ts` | Classifies entries of a redirect allow-list, which holds at most 50 entries. A raw entry is trimmed and refused when it is empty, and an entry must be printable ASCII with no fragment and no backslash, which is what the server refuses first (src: frontend/src/lib/redirectAllowList.ts#MAX_ALLOW_LIST) (src: frontend/src/lib/redirectAllowList.ts#classifyEntry). The module's own comments say what each kind of entry admits; they were not read in full for this note. | `classifyEntry`, `MAX_ALLOW_LIST` |
| `publicPaths.ts` | The eleven pages with no sidebar, where the root shell shows the appearance switch; every one but `/mfa-cleanup` needs no session: `/login`, `/setup`, `/signup`, `/verify-email`, `/forgot-password`, `/reset-password`, `/submit`, `/track`, `/g`, `/connect` and `/mfa-cleanup` (the cleanup screen a restricted session is kept on, S1) (src: frontend/src/lib/publicPaths.ts#PUBLIC_PATHS) (src: frontend/src/lib/publicPaths.ts#isPublicPath). | `PUBLIC_PATHS`, `isPublicPath` |
| `reauth.ts` | The step-up dialog's promise: `request()` opens it and resolves true or false; `settle()` answers every waiting call (src: frontend/src/lib/reauth.ts#reauth). | `reauth` |
| `noticeDismissal.ts` | Remembers which server notices a person dismissed, under the prefix `ghd.notice-dismissed.` (src: frontend/src/lib/noticeDismissal.ts#DISMISS_PREFIX). | `noticeKey`, `storeDismissal`, `clearDismissedNotices` |
| `afterUpgrade.ts` | Says whether the post-upgrade wizard is still owed (src: frontend/src/lib/afterUpgrade.ts#needsAfterUpgrade). | `needsAfterUpgrade` |

### Second factors (S1)

| Module | What it does | Symbols |
|---|---|---|
| `enrolNow.ts` | `openEnrolNow` clears the stored user and sends the browser to `/login?sso_step=` with `enrol_now` or `enrol_now_passkey`, and remembers `/account` as the return path. `openPasskeyEnrolAfterCode` clears the stored user and sends the browser to `/login?sso_step=passkey_enroll` (src: frontend/src/lib/enrolNow.ts#openEnrolNow) (src: frontend/src/lib/enrolNow.ts#openPasskeyEnrolAfterCode). | `openEnrolNow`, `openPasskeyEnrolAfterCode` |
| `mfaCleanup.ts` | `openMfaCleanup` remembers the current path and query, unless the browser is already on `/mfa-cleanup`, and sends the browser to `/mfa-cleanup`, with `?removedPasskey=1` when the removed passkey was the one the session signed in with (src: frontend/src/lib/mfaCleanup.ts#openMfaCleanup). | `openMfaCleanup` |
| `factorChangeCopy.ts` | The words shown after a change to the second factors, and the rules that pick which lines a result earns (src: frontend/src/lib/factorChangeCopy.ts#factorOutcomeLines) (src: frontend/src/lib/factorChangeCopy.ts#refusalCopy). The line constants are also exported: `LAST_FACTOR_REMOVED`, `LAST_FACTOR_REQUIRED_HINT`, `ENROL_NOW_LINE`, `SSO_LAST_FACTOR_LINE`, `OWN_PASSKEY_LINE`, `PASSWORD_ONLY_LINE` and `REPLACE_LINE`. | `factorOutcomeLines`, `FactorOutcome`, `signedOutLine`, `firstFactorEndedLine`, `endedLine`, `refusalCopy` |
| `factorFlags.ts` | `flagArgs` returns the options of a factor change as one argument, or no argument when no box is ticked, so that a call which asks for nothing is the call it always was (src: frontend/src/lib/factorFlags.ts#flagArgs). | `flagArgs` |
| `useFactorChangeNotice.ts` | The hook that holds the outcome of the last factor change for the lines shown after it. An outcome that ended connected apps reads the connection list again (src: frontend/src/lib/useFactorChangeNotice.ts#useFactorChangeNotice). | `useFactorChangeNotice` |

### Markdown

Posts are Markdown. The text is parsed in a Web Worker with a hard time budget, and the result is a syntax tree that React renders with the allow-listed elements only.

| Module | What it does | Symbols |
|---|---|---|
| `markdownRunner.ts` | The entry point the UI calls. It refuses a text over `MAX_FORMATTED_CHARS` (50,000 JavaScript string units, that is UTF-16 code units, not characters), a text that is too complex, and returns the result. It keeps the last 20 results (src: frontend/src/lib/markdownRunner.ts#formatMarkdown) (src: frontend/src/lib/markdownLimits.ts#MAX_FORMATTED_CHARS) (src: frontend/src/lib/markdownRunner.ts#MAX_CACHED). | `formatMarkdown`, `FormatResult`, `FormatRefusal` |
| `markdownLimits.ts` | The complexity limits: 4,000 delimiter runs, 3,000 open brackets and 20 levels of container depth (src: frontend/src/lib/markdownLimits.ts#MAX_DELIMITER_RUNS) (src: frontend/src/lib/markdownLimits.ts#MAX_OPEN_BRACKETS) (src: frontend/src/lib/markdownLimits.ts#MAX_CONTAINER_DEPTH). | `isTooComplexToFormat` |
| `markdownBackend.ts` | Runs the parse in a worker with a budget of 3,000 ms and a start-up allowance of 10 seconds. A worker past its budget is terminated (src: frontend/src/lib/markdownBackend.ts#BUDGET_MS). | `runFormat` |
| `markdownBackend.inthread.ts` | The same formatting in the current thread, for tests only: its comment says jsdom has no Worker (src: frontend/src/lib/markdownBackend.inthread.ts#runFormat). The browser build uses `markdownBackend.ts`. | `runFormat` |
| `markdown.worker.ts` | The worker entry (no exports) that calls the core. | none |
| `markdownCore.ts` | The parser: `markdownToHast`, with `MAX_NODES` at 40,000 and `MAX_TABLE_CELLS` at 5,000 (src: frontend/src/lib/markdownCore.ts#markdownToHast) (src: frontend/src/lib/markdownCore.ts#MAX_NODES). | `markdownToHast`, `FormatRefused` |
| `markdownAllowList.ts` | The elements and protocols a post may use (src: frontend/src/lib/markdownAllowList.ts#MARKDOWN_ALLOW_LIST) (src: frontend/src/lib/markdownAllowList.ts#ALLOWED_PROTOCOLS). | `ALLOWED_ELEMENTS`, `CODE_LANGUAGES` |
| `markdownComponents.tsx` | Maps each allowed element to a React component (src: frontend/src/lib/markdownComponents.tsx#markdownComponents). | `markdownComponents`, `renderHast` |

The chapter that states the post rules is [[text-formatting]]. The comment on `markdownRunner.ts` says "a reply has no length cap", so the browser bounds the work itself (#443).

> [!question] That comment is out of date. The server refuses a reply over 50,000 bytes (`ticket.MaxReplyLength`), and DESIGN.md, section "Ticket text formatting", says replies are limited to 50,000 bytes and older longer posts are collapsed. The budget still matters for posts stored before the cap. The comment and the server disagree; this note does not decide which to change. (src: backend/internal/domain/ticket/service.go#MaxReplyLength)

### Audit and activity wording

| Module | What it does | Symbols |
|---|---|---|
| `auditDoors.ts` | The labels for the doors an audit entry came through (src: frontend/src/lib/auditDoors.ts#DOOR_LABELS). | `DOOR_LABELS` |
| `auditSearch.ts` | Reads the audit page's search from the URL (src: frontend/src/lib/auditSearch.ts#parseAuditSearch). | `AuditSearch`, `parseAuditSearch` |
| `connectionAudit.ts`, `customFieldAudit.ts`, `followAudit.ts`, `replyAudit.ts` | Words for connection (including the `owner_factor_change` reason), custom-field, follower and reply audit actions (src: frontend/src/lib/connectionAudit.ts#connectionAuditLine) (src: frontend/src/lib/replyAudit.ts#replyActionLabel). | `connectionAuditLine`, `changedFieldName`, `followEntryLabel`, `replyActionVerb` |

### Dashboards, reports and search

| Module | What it does | Symbols |
|---|---|---|
| `kpi.ts` | The KPI measures and their comparison text (src: frontend/src/lib/kpi.ts#KPI_MEASURES) (src: frontend/src/lib/kpi.ts#comparisonText). | `KPI_MEASURES`, `KpiMeasure`, `comparisonText` |
| `dashboard.ts` | The queue cells the dashboard strip shows (src: frontend/src/lib/dashboard.ts#QUEUE_CELLS). | `QUEUE_CELLS`, `knownCells` |
| `ticketSearch.ts` | The ticket list's filter and sort values (src: frontend/src/lib/ticketSearch.ts#SORT_KEYS) (src: frontend/src/lib/ticketSearch.ts#PRIORITIES). | `PRIORITIES`, `CHANNELS`, `SLA_STATES`, `SORT_KEYS` |
| `useFilterLookups.ts`, `useRequesterById.ts`, `useMyConnections.ts`, `useMediaQuery.ts` | Hooks for the filter lookups, a requester by id, the person's connections and a media query (src: frontend/src/lib/useFilterLookups.ts#useFilterLookups). | the hook names |

### Appearance and branding

| Module | What it does | Symbols |
|---|---|---|
| `theme.ts` | The stored choice's key (`ghd.theme`), the preference check and the read and write helpers (src: frontend/src/lib/theme.ts#THEME_KEY) (src: frontend/src/lib/theme.ts#writeStored). | `THEME_KEY`, `THEME_COLOR`, `isPreference`, `readStored`, `writeStored` |
| `branding.ts` | The site name and title, with the default name (src: frontend/src/lib/branding.ts#DEFAULT_SITE_NAME) (src: frontend/src/lib/branding.ts#siteTitle). | `siteName`, `siteTitle` |
| `format.ts` | Durations, relative times, priority badges and SLA target text (src: frontend/src/lib/format.ts#fmtDuration). | `fmtAgo`, `fmtMin`, `slaTargetText`, `priorityVariant` |

### Other

- `saveFile.ts`: saves a data URL as a file (src: frontend/src/lib/saveFile.ts#saveDataUrl).
- `pageBudget.ts`: a page's share of the Markdown node budget (src: frontend/src/lib/pageBudget.ts#PageBudget).
- `plainRows.ts`: exports `plainRows` and the default of 80 characters per row, used when there is no usable width (src: frontend/src/lib/plainRows.ts#DEFAULT_PER_ROW). Its use was not read.
- `replySnippet.ts`: splits a search snippet into pieces. The server marks each matched word with U+0002 before it and U+0003 after it, not with HTML tags (src: frontend/src/lib/replySnippet.ts#splitSnippet) (src: frontend/src/lib/replySnippet.ts#START).
- `adminHealth.ts`: the rows of the admin health card (src: frontend/src/lib/adminHealth.ts#adminHealthItems).
- `connections.ts`, `apiKeysSection.ts`: groups and words for connections and API-key sections (src: frontend/src/lib/connections.ts#groupByApp) (src: frontend/src/lib/apiKeysSection.ts#showsApiKeys).
- `updateCheck.ts`: the labels for the update notice (src: frontend/src/lib/updateCheck.ts#UPDATE_CHECK_LABEL).
- `authType.ts`: the label for an authentication type (src: frontend/src/lib/authType.ts#authTypeLabel).
- `utils.ts`: `cn`, the class-name helper (src: frontend/src/lib/utils.ts#cn).

## Who calls it

Pages and components import these modules; the import counts were not measured. The one caller checked in this note: `frontend/src/api/client.ts` calls `rememberReturnTo` when a session ends.

## Tests

Each module with a rule has a `.test.ts` next to it. Read for this note, by name only (the bodies were not read):

- `frontend/src/lib/markdownRunner.test.ts`, `frontend/src/lib/markdownAllowList.test.ts`, `frontend/src/lib/markdownComponents.boundary.test.tsx`: the Markdown pipeline.
- `frontend/src/lib/returnTo.test.ts`, `frontend/src/lib/redirectAllowList.test.ts`: the return path and the allow-list.
- `frontend/src/lib/textLimit.test.ts`, `frontend/src/lib/fieldLimits.test.ts`, `frontend/src/lib/ctiDescription.test.ts`, `frontend/src/lib/expiry.test.ts`: the limits.
- `frontend/src/lib/theme.test.ts`, `frontend/src/lib/theme-init.test.ts`: the appearance helpers.

The tests run with `vitest run`. None was run for this note.

## Chapters it serves

- [[text-formatting]] (Markdown), [[attachment-upload-and-storage]] (size limit), [[custom-fields]] (text caps), [[cti-classification]] (descriptions), [[sla-tracking]] (SLA words).
- [[appearance-dark-mode]] (theme), [[post-upgrade-wizard]] (`needsAfterUpgrade`), [[update-check]] (the notice).
- [[audit]] and [[followers-and-activity]] (the audit wording), [[kpi-reports]] (measures), [[dashboard]] (queue cells).
- [[authn-overview]] (return path and the reauth dialog).

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every rule-bearing exported value is listed with its value and citation (C5)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The byte and character counts are stated as the code counts them: `textBytes` counts UTF-8 bytes; `MAX_FORMATTED_CHARS` counts UTF-16 code units

## Open questions

> [!question] The 50,000 limit in `textLimit.ts` is in bytes, and the Markdown limit in `markdownRunner.ts` is in JavaScript string length. The two are different units. The modules' comments say which; a rebuilder must keep both as the code has them.
