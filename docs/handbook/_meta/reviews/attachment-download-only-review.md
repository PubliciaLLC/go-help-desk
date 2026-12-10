---
title: "Review: attachment-download-only"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: attachment-download-only

Accuracy review of [[attachment-download-only]] at the pinned commit. Zero-tolerance area
(attachments, security). Every numbered rule and every edge case was checked, and the note was
compared with [[adr-0004-attachments-download-only]] and [[data-attachments]].

## Summary verdict

**FAIL.** One WRONG claim (Rule 12, the ASCII fallback of the file name). Four imprecise
statements, two of them citations that do not support their sentence. The check order, the allow
list, the `Vary` and `Cache-Control` rules are correct and agree with ADR-0004.

Counts: 36 claims checked (19 rules, 8 edge cases, 9 other), 1 wrong, 4 imprecise, 0 unverifiable.

Method: read `Server.handleDownloadAttachment`, `contentDisposition` and `rfc5987` in
`backend/internal/server/handler_attachments.go`, `backend/internal/server/security_headers.go`,
`backend/internal/server/routes.go`, `Service.AttachmentOn`, the capability table, the
`downloadAttachment` operation in `docs/api/openapi.yaml`, the frontend test file, and the bodies of
the cited Go tests. Searched the backend for any other writer of `Vary` (none). No database test was
run.

## Claims

| # | Claim (note location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| R1 | Route, operation, capability | TRUE | `routes.go` line 152; `RouteCaps`; `openapi.yaml#downloadAttachment` | none |
| R2 | Malformed `{attachId}` answers 400 `invalid_id` | TRUE | `uuid.Parse` | none |
| R3 | `TicketAttachmentsRead`; Requester and CC `own`, Staff in scope, Admin, not Anonymous or Guest; checked before the load | TRUE | `row("list_attachments", "", no, no, own, own, scope, y)`; `capability.Require` precedes `AttachmentOn` | none |
| R4 | Another ticket's attachment answers the same 404 | IMPRECISE (citation) | True in code (`Service.AttachmentOn`). The cited test uses a random id and never another ticket's attachment. | cite `backend/internal/server/ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim` |
| R5 | `Sec-Fetch-Dest` check after the load, before the open; absent, `document`, `empty`; 403 `not_downloadable` and its message | TRUE | `if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "empty"` | none |
| R6 | Exact, case-sensitive match on the first value | TRUE | `Header.Get`, `!=` | none |
| R7 | Open failure answers 404 "file not found on disk" | TRUE | `os.Open` | none |
| R8 | `Content-Type: application/octet-stream` on every download | IMPRECISE | True for the handler. A request for several ranges gets `Content-Type: multipart/byteranges` from `ServeContent`, with the blob type on each part. The handler comment says this was "checked rather than assumed", and the OpenAPI text documents it. The Concepts line "the only `Content-Type` a download sends" has the same gap. | add the multi-range exception to Rules 8 and 17 and to Concepts |
| R9 | Header shape | TRUE | `fmt.Sprintf(...)` in `contentDisposition` | none |
| R10 | Cleaning; empty becomes `attachment` | TRUE | `strings.Map` (these are single-byte characters, so "bytes" is harmless here) | none |
| R11 | 200-byte cut, extension kept when 32 bytes or shorter | TRUE, IMPRECISE (citation) | Code is as stated. The cited test (`...AHostileFilenameCannotEscapeTheHeader`) has no long name. The cut is pinned by `TestContentDisposition`, case "an absurd name is cut down, keeping the extension" (5,000 x "é" becomes 98 x "é" plus `.pdf`). | cite `TestContentDisposition` |
| R12 | "The plain `filename=` form replaces each byte above 0x7e with `_`" | WRONG | The replacement is per character: `strings.Map(func(r rune) rune { if r > 0x7e { return '_' } ... })`. One multi-byte character gives one underscore. The test the rule cites, `TestAttachmentDownload_KeepsANonASCIIFilename`, requires `filename="caf_ _ rapport _5.txt"` for "café — rapport №5.txt"; a per-byte rule gives `caf__ ___ rapport ___5.txt` and fails it. The OpenAPI text says "every non-ASCII character". | "replaces each byte above 0x7e with `_`" -> "replaces each character above U+007E (every non-ASCII character) with one `_`" |
| R13 | `Vary: Sec-Fetch-Dest` set after the refusal; a refused request carries none; 200 path only | TRUE | `w.Header().Set("Vary", ...)` follows the 403 and the 404 for a missing file; no other code in the backend sets `Vary`. The test pins `Vary` on the 200 only; the absence on the 403 is from the code. | none |
| R14 | `Cache-Control: private, no-cache` replaces the middleware's `no-store` | TRUE | `securityHeaders` sets `no-store` for `noStorePath` before the handler; the handler calls `Set` | none |
| R15 | `nosniff`, `X-Frame-Options: DENY`, CSP; "sets the policy only when the handler has not set one of its own" | IMPRECISE | The middleware runs before the handler. It sets the default policy when no outer layer has set one (`if h.Get("Content-Security-Policy") == ""`). A handler that sets its own simply overwrites it. | "only when the handler has not set one of its own" -> "only when no policy is already on the response when the middleware runs" |
| R16 | Write deadline `transferTimeout(size_bytes)` | TRUE | handler | none |
| R17 | `ServeContent`; `Last-Modified` from `created_at` | TRUE (see R8) | handler | none |
| R18 | No storage probe on download | TRUE | cited test | none |
| R19 | Visibility by `requireTicketAccess` | TRUE | `routes.go` line 79 | none |
| E1 to E3 | 403 for `image` and an unknown value; 200 with no header | TRUE | `TestAttachmentDownload_RefusesToBeRendered` read | none |
| E4, E5 | HTML in `.txt`; hostile name | TRUE | cited tests | none |
| E6 | Another ticket's id answers 404 | IMPRECISE (same citation as R4, counted once) | see R4 | see R4 |
| E7, E8 | Missing file 404; 404 before 403 | TRUE | order in the handler | none |
| Three controls table | Each control and its test | TRUE | tests read | none |
| Flows | Order of the checks | TRUE | see below | none |
| Interfaces | Codes; OpenAPI lists 206, 304, 412, 416 | TRUE | `openapi.yaml` lines 8910 to 8977 | none |
| UI | One URL builder; links carry `download` | TRUE | `attachmentDownloadUrl`; `AttachmentList.tsx` | none |
| Frontend tests | Four titles; "catch the obvious shapes" | TRUE | file read | none |
| Security notes | AR-01, AR-02, browser versions, service worker | TRUE | handler comment; DESIGN.md | none |
| ADR cross-check | Three controls, `Vary` absent on the 403, cache header | TRUE | [[adr-0004-attachments-download-only]] says the same | none |

## Gaps a rebuilder would have to guess

1. What the route group answers before the handler: a requester asking for a ticket that is not theirs gets the ticket 404 from `requireTicketAccess`. The OpenAPI text states it; the note does not.
2. Who may authenticate: a session, or an API key or OAuth client with `tickets:read` (OpenAPI `security`).
3. The 403 and both 404s carry `Cache-Control: no-store` from the middleware. Worth one line, because Rule 13 is about what a cache may reuse.
4. A quarantined row downloads through a confirmation dialog ("Download anyway"), which also uses `attachmentDownloadUrl` with `download`.
5. The spec text quoted as a "subsection" is a bold paragraph under "Attachment scanning", not a heading.

## Diagram check

The sequence diagram matches the handler: parse id, capability, `AttachmentOn`, `Sec-Fetch-Dest`,
open, headers, `ServeContent`. The caption's "a 403 carries none of them" is correct.

## Open questions check

Both are real. No test pins `Cache-Control`, and none pins the code `not_downloadable`.

## Required fixes

1. Rule 12: per character, not per byte (WRONG).
2. Rules 8 and 17, Concepts: the multi-range `multipart/byteranges` exception.
3. Rule 4 and Edge case 6: cite the test that uses another ticket's attachment.
4. Rule 11: cite `TestContentDisposition`.
5. Rule 15: the wording of the CSP condition.

## Not checked

No database-backed test was run this round. Browser behaviour (which browsers send
`Sec-Fetch-Dest`) is taken from the code comment and DESIGN.md.
