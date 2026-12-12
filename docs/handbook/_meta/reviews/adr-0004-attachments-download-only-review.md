---
title: "Review: adr-0004-attachments-download-only"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0004-attachments-download-only

Accuracy review of [[adr-0004-attachments-download-only]] at the pinned sha. Reviewer: Fable. Zero-tolerance note (attachments): every control and every test was opened.

## Verdict

**PASS WITH FIXES.** 18 claims checked: 0 wrong, 2 imprecise, 0 unverifiable. The three controls, their tests and the two accepted risks are stated correctly. Both imprecise claims are about the frontend test.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | First appears in commit 8574a4b4, 2026-09-23 (header) | TRUE | `git log -S` for `application/octet-stream` and for `Sec-Fetch-Dest` in `handler_attachments.go` both give 8574a4b4 | none |
| 2 | Decider not recorded; spec and code cite #165 (header) | TRUE | DESIGN.md "Attachment scanning" and "Branding"; `.claude/CLAUDE.md` bullet 5 | none |
| 3 | DESIGN records the trade and says a previewer needs a separate origin or a sandboxing CSP (Context) | TRUE | DESIGN.md lines 5126 to 5134 | none |
| 4 | The type used to come from the uploaded filename and only the disposition kept a PDF from opening (Context) | TRUE | Comment in `handleDownloadAttachment`, `backend/internal/server/handler_attachments.go` lines 1417 to 1421 | none |
| 5 | Decision text: no lightbox, thumbnail, `<img>` or PDF viewer; every link downloads (Decision) | TRUE | DESIGN.md lines 5117 to 5124, word for word | none |
| 6 | Control 1: every attachment is served as `application/octet-stream`; `mime_type` is kept for display only (Decision) | TRUE | `handler_attachments.go` line 1433 and comment lines 1430 to 1432 | none |
| 7 | Control 2: `contentDisposition` strips path separators and control characters and truncates (Decision) | TRUE | `contentDisposition`: drops runes below 0x20, 0x7f, `/` and `\`; caps the name at 200 bytes, keeping an extension of at most 32 bytes | none |
| 8 | Control 3: `403 not_downloadable` for any `Sec-Fetch-Dest` other than `document` or `empty`; `Vary: Sec-Fetch-Dest` (Decision) | TRUE | Lines 1402 to 1406 and 1447 | none |
| 9 | The frontend test "is described in its own comment as a tripwire, not a wall" (Consequences) | IMPRECISE | The comment says "these tests are worth keeping and are not a wall" and "treat a green run as \"nobody did the obvious thing\", not as proof". The word "tripwire" is not in `frontend/src/pages/attachments-download-only.test.tsx` | Quote the file: "not a wall" |
| 10 | The cited test `"never turns a response into a blob or object URL"` also "lists the places attachment URLs are built" / asserts "attachment URLs are built in one place" (Consequences; Code that enforces it) | IMPRECISE | That test only greps for `createObjectURL` and `new Blob(`. The one-place assertion is a different test in the same file, `"has exactly one way to build an attachment URL"` (expects `['src/api/tickets.ts']`, with `src/api/guest.ts` allowed one upload POST). Two more tests are not mentioned: `"renders nothing that is not on the list"` and `"uses the attachment URL only on a link that downloads"` | Cite each assertion to its own test title |
| 11 | The allowlist is therefore not a security boundary (Consequences) | TRUE | DESIGN.md lines 5136 to 5141 | none |
| 12 | Accepted risk: absent `Sec-Fetch-Dest` is allowed; Chrome 80, Firefox 90, Safari 16.4; "a gap, not a reason the gap is harmless" (Consequences) | TRUE | Comment lines 1390 to 1395 | none |
| 13 | Accepted risk: script can fetch with `empty` and render; the answer is not writing that code (Consequences) | TRUE | Comment lines 1397 to 1401 | none |
| 14 | The logo is the one inline render and SVG is refused for it (#165) (Code that enforces it) | TRUE | DESIGN.md "Branding": "SVG is not accepted (#165): the logo is the only upload rendered inline in this origin" | none |
| 15 | `TestAttachmentDownload_IsAlwaysADownloadNeverARender` pins controls 1 and 2 (Tests) | TRUE | Its helper `assertDownloadsRatherThanRenders` asserts the `attachment;` prefix, `X-Content-Type-Options: nosniff` and `Content-Type: application/octet-stream`, for an HTML payload named `.txt`, a wrapped `.pdf` mismatch and a real PDF | none |
| 16 | `TestAttachmentDownload_RefusesToBeRendered` pins control 3 (Tests) | TRUE | 15 render destinations and one unknown one get 403; `document`, `empty` and no header get 200; `Vary` contains `Sec-Fetch-Dest` | none |
| 17 | `TestContentDisposition` and `TestAttachmentDownload_AHostileFilenameCannotEscapeTheHeader` (Tests) | TRUE | Both exist; the first is table-driven over ordinary, non-ASCII and syntax-bearing names; the second refuses control characters and bidi overrides at upload (`400 invalid_filename`) and then checks an accepted hostile name | none |
| 18 | "Do not refuse an absent `Sec-Fetch-Dest`, because that breaks command-line clients" (Do not fix) | TRUE | Comment lines 1394 to 1395; pinned by the "allowed for no header at all" subtest | none |

## Alternatives, reversal, date and decider

- The rejected alternative (a previewer on this origin) is in DESIGN.md. Correct.
- "What would reverse it" uses DESIGN's own terms (separate origin or sandboxing CSP). Correct.
- Date and decider carry a stated source.

## Gaps a rebuilder would have to guess

- The download response also sets `Cache-Control: private, no-cache` (line 1452), overriding the `no-store` default, so a person whose access was removed is not served from cache. Not in the note.
- `X-Content-Type-Options: nosniff` is asserted by the pinning test. Not in the note.
- The refusal is written before the headers, so the `403` itself carries no `Vary`. A rebuilder who sets `Vary` first changes nothing that a test pins, but the note should say where it is set.
- No test asserts the error code `not_downloadable`; the tests assert the status only.
- The route also requires `capability.TicketAttachmentsRead` and resolves the file with `AttachmentOn(ticketID, attID)`, so an attachment on another ticket answers as one that does not exist. Out of scope for the decision, needed for the route.
- `http.ServeContent` answers a multi-range request as `multipart/byteranges`; the comment records that this is not a way back to rendering.
- The frontend test skips test files (`.test.ts`, `.test.tsx`) when it reads the source.

## Diagram check

No diagram.

## Required fixes

1. Consequences, second bullet. Old: `The test is described in its own comment as a tripwire, not a wall.` New: `The test's own comment says the tests "are not a wall": a green run means nobody did the obvious thing, and is not proof.`
2. Consequences and "Code that enforces it". Split the citation: the Blob and object URL check is `"never turns a response into a blob or object URL"`; the one-builder check is `"has exactly one way to build an attachment URL"`; the download-link check is `"uses the attachment URL only on a link that downloads"`. Add the last two to "Tests that pin it".
3. Consequences. Old: `recorded in [[accepted-risks]] once that note is written`. New: `recorded in [[accepted-risks]] as AR-01 and AR-02`. The note exists.

## Open questions in the note

None written. One could be added: no test pins the `not_downloadable` code.

## Not checked

- Browser behaviour (the version numbers and the cache measurement are the code comment's; they were not re-measured).
- Issue #165 text on GitHub.
