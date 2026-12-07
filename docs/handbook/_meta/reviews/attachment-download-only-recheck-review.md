---
title: "Review: attachment-download-only (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-download-only (recheck)

Second-pass accuracy review of [[attachment-download-only]] at the pinned commit, after the note failed its first review ([[attachment-download-only-review]]). Reviewer: Fable. Zero-tolerance area (attachments, security).

## Verdict

**PASS WITH FIXES.** The first-round WRONG claim (Rule 12) is fixed and the fix is true. All four imprecise findings are fixed and true. The fixer also corrected the first reviewer: the first review said no test pins `Cache-Control`, and `TestDownload_ProtectionsUnchanged` does. 30 new claims checked: 0 wrong, 4 imprecise (all minor, none changes a security conclusion), 0 unverifiable.

Method: read `Server.handleDownloadAttachment`, `contentDisposition` and `rfc5987` in `backend/internal/server/handler_attachments.go`, `backend/internal/server/security_headers.go`, `Service.AttachmentOn`, the capability table and `RouteCaps`, the `downloadAttachment` responses in `docs/api/openapi.yaml`, `frontend/src/pages/attachments-download-only.test.tsx`, `frontend/src/components/ticket/AttachmentList.tsx`, and the bodies of the cited Go tests. The behaviour of `http.ServeContent` with pre-set headers was measured with a standalone program on the repository's Go toolchain (go1.27.4), with no database: the results are under "ServeContent probe". No database-backed test was run.

## First-round findings

| # | First-round finding | Fixed | Is the fix true | Evidence |
|---|---|---|---|---|
| R12 (WRONG) | "replaces each byte above 0x7e with `_`" | yes | TRUE | Now "each character above U+007E ... with one `_`". `strings.Map(func(r rune) rune { if r > 0x7e { return '_' } ... })`. `TestAttachmentDownload_KeepsANonASCIIFilename` requires `filename="caf_ _ rapport _5.txt"` |
| R8, R17, Concepts (IMPRECISE) | Multi-range exception missing | yes | TRUE | Probe: a two-range request answers 206 with `Content-Type: multipart/byteranges; boundary=...`, and each part carries `Content-Type: application/octet-stream`. One range keeps `application/octet-stream` |
| R4, E6 (citation) | Cited test used a random id | yes | TRUE | `TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim` adds a row on another ticket and compares its 404 body with a missing id's, for requester, staff, admin and API key |
| R11 (citation) | Cited test had no long name | yes | TRUE | `TestContentDisposition`, case "an absurd name is cut down, keeping the extension": 5,000 × "é" + `.pdf` gives 98 × "é" + `.pdf` (196 + 4 = 200 bytes) |
| R15 (IMPRECISE) | CSP condition wording | yes | TRUE | `if h.Get("Content-Security-Policy") == "" { h.Set(..., defaultCSP) }`, before `next.ServeHTTP` |
| Open question | "No test pins `Cache-Control`" (first reviewer agreed) | corrected | TRUE (the fixer is right, the first reviewer was wrong) | `TestDownload_ProtectionsUnchanged`: `require.Equal(t, "private, no-cache", res.Header.Get("Cache-Control"))` |

## New claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Capability id `ticket.attachments.read`; route in `RouteCaps` (Rule 1) | TRUE | `caps.go`: `TicketAttachmentsRead Cap = "ticket.attachments.read"`; `routes.go`: `"GET /api/v1/tickets/{id}/attachments/{attachId}": {TicketAttachmentsRead}` | none |
| 2 | Row: Requester and CC `own`, Staff in scope, Admin yes, Anonymous and Guest no (Rule 3) | TRUE | `row("list_attachments", "", no, no, own, own, scope, y)` | none |
| 3 | Another ticket's attachment answers the same 404 (Rule 4) | TRUE | `Service.AttachmentOn`: `fmt.Errorf("%w: attachment %s", ErrNotFound, attID)` | none |
| 4 | Allow list: absent, `document`, `empty`; 403 `not_downloadable` and its message (Rule 5) | TRUE | handler | none |
| 5 | Exact match; a value differing in case is refused; no test pins this (Rule 6) | TRUE | `!=` on `Header.Get`; no test sends a mixed-case value | none |
| 6 | The one `Content-Type` exception is a multi-range request (Rules 8 and 17) | IMPRECISE (minor) | True for every response that carries file bytes. Two bodiless or error answers of `ServeContent` also differ: a 304 carries no `Content-Type`, and a 416 carries `text/plain; charset=utf-8` with the text of the range error (probe). No attachment bytes are in either, so no rendering path opens | add one sentence; see required fix 1 |
| 7 | Cleaning: below 0x20, 0x7f, `/` and `\` removed; empty becomes `attachment` (Rule 10) | TRUE | `contentDisposition` | none |
| 8 | Cut to 200 bytes, extension kept when 32 bytes or shorter, trailing bytes dropped until valid UTF-8 (Rule 11) | TRUE | `maxName = 200`; `len(ext) > 32`; the `utf8.ValidString` loop | none |
| 9 | `filename="caf_ _ rapport _5.txt"`, "not one underscore per byte" (Rule 12) | TRUE | test line quoted above | none |
| 10 | `filename*=` is encoded byte by byte (Rule 12) | TRUE | `rfc5987` loops over `s[i]` | none |
| 11 | "leaves unencoded only the RFC 5987 attr-chars listed in the `attrChar` constant of `rfc5987` (ASCII letters, digits and some symbols)" (Rule 12) | IMPRECISE (minor) | The constant lists only the twelve symbols: ``!#$&+-.^_`\|~``. Letters and digits are passed by range comparisons, not by the constant. A rebuilder needs the twelve symbols, and that `%`, `*` and `'` are excluded on purpose | see required fix 2 |
| 12 | `Vary` is set after the refusal; the 403 and the missing-file 404 carry none (Rule 13) | TRUE | order in the handler; no other code sets `Vary` | none |
| 13 | `Vary` is on every response that reaches `ServeContent`: 200, 206, 304, 412, 416 (Rule 13) | TRUE | probe: `Vary: Sec-Fetch-Dest` on all five | none |
| 14 | `Cache-Control: private, no-cache` replaces the middleware's `no-store` (Rule 14) | IMPRECISE (minor) | True for 200, 206, 304 and 412. On a 416, `ServeContent` removes `Cache-Control` (and `Last-Modified`) before writing the error, so that response carries no `Cache-Control` at all, neither value (probe; Go 1.23 and later) | see required fix 1 |
| 15 | `no-store` on every `/api/`, `/oauth/` and `/mcp` response (Rule 14) | TRUE | `noStorePath`: prefixes `/api/`, `/oauth/`, and `/mcp` or `/mcp/` | none |
| 16 | `TestDownload_ProtectionsUnchanged` pins the value on a requester's download (Rule 14) | TRUE | `h.doAsUser(...)`, then the `require.Equal` quoted above | none |
| 17 | `nosniff`, `X-Frame-Options: DENY`, CSP set before the handler; the download sets no policy (Rule 15) | TRUE | `securityHeaders`; the handler sets no CSP | none |
| 18 | Write deadline is `transferTimeout(size_bytes)` (Rule 16) | TRUE | `transferTimeout(att.SizeBytes)` | none |
| 19 | `Last-Modified` from `created_at` (Rule 17) | TRUE | `http.ServeContent(w, r, att.Filename, att.CreatedAt, f)`; probe shows it on 200, 206, 304, 412 | none |
| 20 | `requireTicketAccess` runs before the handler (Rule 19) | TRUE | `routes.go`: `r.Use(s.requireTicketAccess)` in the ticket group | none |
| 21 | The route reads `storage_path`, `filename`, `created_at`, `size_bytes`; `mime_type` is not read (Data) | TRUE | handler | none |
| 22 | Three-controls table: what each test pins (Three controls) | TRUE | `TestAttachmentDownload_RefusesToBeRendered`: 403 per destination and for `somethingnew`, 200 for `document`, `empty` and absent, `Vary` on a 200 | none |
| 23 | OpenAPI lists 206, 304, 412 and 416 (Interfaces) | TRUE | `openapi.yaml`, `downloadAttachment` responses: 200, 206, 304, 400, 401, 403, 404, 412, 416 | none |
| 24 | `AttachmentList.tsx` renders each attachment as a link with `download` (UI) | TRUE | two call sites of `attachmentDownloadUrl`, both `<a ... download={attachment.filename}>` | none |
| 25 | First frontend test: the tag list `img`, `object`, `embed`, `iframe`, `frame`, `video`, `audio`, `source`, `track` (Tests that pin it) | IMPRECISE (minor) | The pattern also matches `image` (the SVG element): `(img\|image\|object\|embed\|iframe\|frame\|video\|audio\|source\|track)`. The test also fails when a listed file stops rendering anything | add `image` |
| 26 | Second frontend test: one builder, `src/api/tickets.ts`; `guest.ts` makes one upload post (Tests that pin it) | TRUE | `expect(builders).toEqual(['src/api/tickets.ts'])`; one `guestApi.post('/attachments', ...)` | none |
| 27 | Third and fourth frontend tests (Tests that pin it) | TRUE | `<a>` with `download`; `createObjectURL\|new Blob\(` | none |
| 28 | Edge case 5: a name with a `"` or a line break cannot end the header early, cited to `...AHostileFilenameCannotEscapeTheHeader` | IMPRECISE (citation, minor) | The cited test pins the quote and the backslash path. The line break is pinned by `TestContentDisposition`, case "CRLF cannot start a header of its own" (and an upload with a control character is refused before it is stored) | add the second test citation |
| 29 | No test pins the code `not_downloadable` (callout); no test pins a missing file or the 404-before-403 order (Edge cases 7, 8) | TRUE | no test file in `backend/internal/server` contains `not_downloadable` or "file not found on disk"; no test sends `Sec-Fetch-Dest` with an unknown id | none |
| 30 | Spec quote "is a contract rather than a convenience"; AR-01 browser versions (Spec, Security notes) | TRUE | DESIGN.md, "Attachment scanning", bold paragraph "Attachments are download-only ..."; handler comment: Chrome 80, Firefox 90, Safari 16.4 | none |

## ServeContent probe

A handler that sets the middleware's `no-store`, then the download's four headers, then calls `http.ServeContent`, measured with `httptest` on go1.27.4:

| Request | Status | `Content-Type` | `Vary` | `Cache-Control` | `Last-Modified` |
|---|---|---|---|---|---|
| plain | 200 | `application/octet-stream` | set | `private, no-cache` | set |
| one range | 206 | `application/octet-stream` | set | `private, no-cache` | set |
| two ranges | 206 | `multipart/byteranges; boundary=...` (parts: `application/octet-stream`) | set | `private, no-cache` | set |
| `If-Modified-Since` current | 304 | none | set | `private, no-cache` | set |
| `If-Unmodified-Since` older | 412 | `application/octet-stream` | set | `private, no-cache` | set |
| range past the end | 416 | `text/plain; charset=utf-8` | set | none | none |

`Content-Disposition` is present on all six.

## Gaps a rebuilder would still have to guess

1. Who may authenticate (a session, or an API key or OAuth client with `tickets:read`). First-round gap 2; not added.
2. The 403 and both 404s carry the middleware's `Cache-Control: no-store`. First-round gap 3; not added.
3. A quarantined row downloads through a confirmation dialog ("Download anyway"), also an `<a download>` on `attachmentDownloadUrl`. First-round gap 4; not added.
4. The 304 and 416 header differences in the probe table.

## Diagram check

Unchanged and correct: parse id, capability, `AttachmentOn`, `Sec-Fetch-Dest`, open, headers, `ServeContent`.

## Open questions check

The one open question (script that fetches the bytes) is real. The callout on `not_downloadable` is true. The first-round question about `Cache-Control` was rightly removed.

## Required fixes

1. Rules 8 and 14. After the multi-range sentence in Rule 8 add: "Two answers that carry no file bytes also differ: a 304 has no `Content-Type`, and a 416 is `text/plain` with `ServeContent`'s error text." In Rule 14 add: "A 416 carries no `Cache-Control`: `ServeContent` removes it before it writes a range error."
2. Rule 12. Old: "leaves unencoded only the RFC 5987 attr-chars listed in the `attrChar` constant of `rfc5987` (ASCII letters, digits and some symbols)". New: "leaves unencoded only ASCII letters, digits and the twelve symbols in the `attrChar` constant of `rfc5987` (``!#$&+-.^_`|~``); `%`, `*` and `'` are encoded".
3. Tests that pin it, first frontend test: "(`img`, `object`, ..." -> "(`img`, `image`, `object`, ...".
4. Edge case 5: add the test citation `backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition`.

## Not checked

No database-backed test was run. Browser behaviour is taken from the code comment and DESIGN.md. The probe measures `net/http` alone, not the route behind its middleware; the middleware adds headers before the handler and does not touch them afterwards.
