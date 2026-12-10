---
title: "Review: settings-shell-and-drafts"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: settings-shell-and-drafts

Accuracy review of [[settings-shell-and-drafts]] at the pinned sha. Reviewer: Fable. The note was read in full and each sampled claim was traced to the file under `frontend/` or `backend/` at that sha. No database-backed Go test was run; test bodies were read. Image lines and captions were not reviewed (tooling owns them).

## Verdict

**PASS WITH FIXES.** 26 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

The layer model, the patch rules, the write-only secrets, the save sequence and the leave guard all match `useSettingsDraft.ts`, `buildSettingsPatch.ts` and `useLeaveGuard.tsx`. One sentence in Concepts says the dump holds every setting; it holds only the ones that are set.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The dump "holds every setting's value" (Concepts) | IMPRECISE | An unset setting is absent from the dump (DESIGN.md, REST API, Settings dump and choice-list settings: "An unset setting stays absent from the dump"). The code depends on it: `has: (key) => key in draft`, and `buildSettingsPatch` always sends a key the dump lacks. | See fix 1. |
| 2 | The shell: layout, `h1`, description, the session line, tabs, warning, children (rule 1) | TRUE | `SettingsPageShell.tsx`; the line is quoted exactly. | none |
| 3 | A spinner stands in while the draft loads (rule 2) | TRUE | `draft?.isLoading ?` a `Spinner`. | none |
| 4 | Layer order: edits, `sent`, `saved`, the dump (rule 3) | TRUE | `const draft = { ...settings, ...layers.saved, ...layers.sent, ...layers.edits }`; `baseValue`. | none |
| 5 | An edit equal to its base is not an edit (rule 4) | TRUE | `set` and `withoutNoopEdits`, both by `JSON.stringify`. | none |
| 6 | A key a save in flight carries is held whatever its value (rule 5) | TRUE | `inFlightKey`. | none |
| 7 | An unedited key follows a refetch; an edited one keeps its edit (rule 6) | TRUE | The effect on `[settings, query.dataUpdatedAt]`. | none |
| 8 | `dirty`: a non-empty patch and no save pending (rule 7) | TRUE | Lines 283 to 284. | none |
| 9 | A second `save()` while one is in flight does nothing (rule 8) | TRUE | The `saving` ref. | none |
| 10 | Only changed keys are sent; a key absent from the dump is always sent; `_set` keys never (rule 9) | TRUE | `buildSettingsPatch`. With no dump at all (`stored` undefined) every key is sent. | none |
| 11 | Typed secret trimmed, blank not sent, cleared sent as the empty string and wins (rule 11) | TRUE | The second loop of `buildSettingsPatch`. | none |
| 12 | Secrets are held by key in two maps, outside the draft (rule 12) | TRUE | `secrets` and `cleared` state. | none |
| 13 | After a save, a carried write-only key is cleared unless typed again (rule 13) | TRUE | `if (k in res.typed && left[k] === res.typed[k]) delete left[k]`. | none |
| 14 | A guest figure above the per-file limit is sent held to it (rule 14) | TRUE | `Math.min(v, overallMB)` for `guest_attachment_max_mb` when it is a number. | none |
| 15 | A refused save: carried keys go back to edits (rule 15) | TRUE | `onSettled` with an error: `edits: { ...L.sent, ...L.edits }`. | none |
| 16 | The `email_required` message (rule 16) | TRUE | Quoted in `onError`; it names `SMTP_HOST`, `SMTP_FROM` and `docker/.env`. | none |
| 17 | Success: carried edits cleared, then the settings are asked for again and awaited (rule 17) | TRUE | `await qc.invalidateQueries({ queryKey: SETTINGS_KEY })`. | none |
| 18 | A save whose refetch failed keeps showing what was saved (rule 18) | TRUE | `onSettled`, the third branch, by comparing `dataUpdatedAt` with `dumpStamp`. | none |
| 19 | Invalidates `site-config`, `security-warnings`, `me` and the settings key (rule 19) | TRUE | Lines 233 to 241. | none |
| 20 | A warning stays until the next save; the OAuth clients link when ticket scope was turned on (rule 20) | TRUE | `aboutClients: patch.ticket_scope_enforced === true`; the shell's `role="status"` box. `updateSettings` returns `res.data?.warning`. | none |
| 21 | The step-up list is read once (`staleTime: Infinity`, no retry); a bad shape gives no locks (rule 21) | TRUE | `primitives.tsx#useStepUpKeys`: `Array.isArray(data?.step_up) ? data.step_up : []`. | none |
| 22 | The lock's text (rule 22) | TRUE | `LOCK_TEXT`, quoted exactly; on `aria-label` and `title`. | none |
| 23 | The leave guard: every router navigation and `beforeunload`; "Leave without saving?", "Stay", "Leave without saving" (rule 23) | TRUE | `useLeaveGuard.tsx`. | none |
| 24 | Tabs are links; current by exact pathname; `aria-current="page"` (rule 27) | TRUE | `SettingsTabs.tsx`. | none |
| 25 | Nine settings routes, each admin-only (rule 29) | TRUE | `router.tsx` lines 249 to 302. | none |
| 26 | Eight of nine pages use the draft and the leave guard; Email Templates uses the shell only (rule 30) | TRUE | `useSettingsDraft()` and `useLeaveGuard(` each appear in the same eight page files. | none |

## Gaps a rebuilder would have to guess

- The `saved` flag: true after a successful save and false again after 2,500 ms.
- The accessors' defaults: `bool` is `Boolean(v)`, `num` is `Number(v ?? 0)`, `str` is `String(v ?? '')`, `strArr` also reads a comma list an older store wrote, `has` is key presence. `toggleStrArr` works from the current layered value.
- The query key of the policy (`['admin', 'settings', 'policy']`). It sits under the settings key, so invalidating the settings key also marks it; worth saying.
- `SaveBar` is named in Interfaces and not described (labels, what it shows for `saved`, `error`, `isPending`).
- The policy's other fields (`server_kept`, `connections_base_url`) are returned by the same call and not mentioned.
- Which sections sit on which page. The note sends the reader to the code-map note; a rebuilder needs that table somewhere.
- The nav label of the tab bar (`aria-label` is the page title followed by `sections`) and the two tab labels (Notifications, Templates).

## Diagram check

The sequence diagram matches the mutation: patch built against the base, `sent` set, `updateSettings`, the three invalidations, the awaited refetch, and the two outcomes. On the success path the write-only fields are also cleared before the refetch, which the diagram leaves out.

## DESIGN.md and the code

- No disagreement found. DESIGN.md, "State: one draft per page", says each page has its own draft and a Save sends only what was edited; the code agrees.

## Required fixes

1. Concepts, old: `It holds every setting's value, and a `<key>_set` entry for each write-only secret.` New: `It holds the value of every setting that is set (an unset setting is absent), and a `<key>_set` entry for each write-only secret.`
2. Add the 2,500 ms `saved` flag and the accessor defaults (see Gaps).

## Not checked

- No Playwright suite was run; e2e test titles were matched against the spec files by reading them.
- The tests in `useSettingsDraft.test.tsx` and `settings-pages.test.tsx` were matched by title; three bodies were read.
- The server's side of the warning (`200` with a body instead of `204`) was not traced.
- The sections under `sections/` were not read.
