---
title: "ADR-0004: Attachments are download-only, with no previewer"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_attachments.go
  - frontend/src/pages/attachments-download-only.test.tsx
design_sections:
  - Attachment scanning
migrations: []
openapi_tags: []
aliases: [ADR-0004, attachments download-only]
---
# ADR-0004: Attachments are download-only, with no previewer

- **Decision status:** Proposed
- **Date:** 2026-09-23 (the decision first appears in source in commit 8574a4b4, "feat(attachments): download-only, and every download is a blob (#165 step 1) (#166)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded in the sources read here; the specification and the code cite issue #165 as the record

## Context

Uploaded files are stored and handed back to staff and requesters. A file rendered on the help desk origin is a candidate for stored XSS against the staff sessions that live there, and a PDF opened in a browser's viewer runs JavaScript. The specification records the trade: a small convenience (previews, thumbnails) is given up for a whole class of bug, and a previewer would need a separate origin or a sandboxing CSP, which is more complexity than anyone has asked for. (spec: DESIGN.md, section "Attachment scanning")

The code comment on the download handler records the history: attachments used to be served with the type derived from the uploaded filename, so a PDF went out as `application/pdf`, and only `Content-Disposition` kept the browser from opening it. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

## Decision

Attachments are download-only. There is no inline rendering of any attachment, images included: no lightbox, no thumbnail, no `<img>` pointing at the download route, no PDF viewer. Every link to an attachment downloads it. (spec: DESIGN.md, section "Attachment scanning")

The download response is held to this by three controls, each with a test:

1. **Blob content type.** Every attachment is served as `application/octet-stream`, whatever its filename says. The one exception is a request for several ranges at once, which `http.ServeContent` answers `multipart/byteranges`; each part still carries the blob type, and no browser renders that type. The stored `mime_type` is kept as a record for display, and is not used to decide how a browser treats the file. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
2. **Attachment disposition.** The response carries `Content-Disposition: attachment; filename=...`, built by `contentDisposition`, which strips path separators and control characters, truncates a name over 200 bytes on a rune boundary (keeping an extension of up to 32 bytes) and sends both a plain ASCII `filename=` and a UTF-8 `filename*=`. (src: backend/internal/server/handler_attachments.go#contentDisposition)
3. **Refusal of render requests.** The handler returns `403 not_downloadable` when `Sec-Fetch-Dest` names any destination other than `document` or `empty` (an absent header is allowed). It sends `Vary: Sec-Fetch-Dest` so that the browser cache does not answer an `<img>` from a download the server allowed. The refusal is written before the `Vary` header is set, so the 403 itself does not carry `Vary`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

The download route also requires the `TicketAttachmentsRead` capability and resolves the file with `Service.AttachmentOn(ticketID, attID)`, so an attachment on another ticket answers as one that does not exist. The capability's cells admit a requester and a copy recipient for their own ticket, staff in scope and an administrator, and refuse an anonymous caller and a guest. (src: backend/internal/domain/ticket/service.go#Service.AttachmentOn) (src: backend/internal/domain/capability/caps.go#TicketAttachmentsRead)

A row whose file is gone from disk answers 404 `not_found` ("file not found on disk") and logs an error with the attachment id, because that is lost data and the log is the operator's only sign of it. Any other failure to open the file goes through `handleError`, so it is a 500 and not a 404. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

The download response also carries `Cache-Control: private, no-cache`, which overrides the `no-store` default on `/api/` responses, so a browser may keep the file but must ask before using it. That is why a removed person's access is not served from cache. `X-Content-Type-Options: nosniff` is set on every response by the security headers middleware (src: backend/internal/server/security_headers.go#securityHeaders), and the download test asserts it. No test asserts the `not_downloadable` error code itself; the tests check the 403 status only.

## Consequences

- Attachments cannot be previewed by the application. A previewer is a new ADR and a new origin or sandbox design.
- The frontend test file `frontend/src/pages/attachments-download-only.test.tsx` has four checks that bear on this decision: no Blob or object URL is created from a response (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL"); attachment URLs are built in one place (test: frontend/src/pages/attachments-download-only.test.tsx#"has exactly one way to build an attachment URL"); an attachment URL appears only on a link that downloads (test: frontend/src/pages/attachments-download-only.test.tsx#"uses the attachment URL only on a link that downloads"); and every frontend element that renders remote content (an image, object, embed, frame, media tag, or a CSS `url()`) is on a fixed list of known places (test: frontend/src/pages/attachments-download-only.test.tsx#"renders nothing that is not on the list"). The checks match text, so they cannot follow a URL assembled from pieces or an element built by a function call. The file's own comment says these tests "are not a wall": a green run means nobody did the obvious thing, and is not proof.
- The attachment allowlist is therefore not a security boundary. It decides which files the deployment holds, which is an operator policy.
- Accepted risks, recorded in [[accepted-risks]] as AR-01 and AR-02:
  - Requests with no `Sec-Fetch-Dest` are allowed. The code comment says this covers command-line clients and browsers older than Chrome 80, Firefox 90 and Safari 16.4, and that for those browsers control 3 does not apply. The comment calls this "a gap, not a reason the gap is harmless". Refusing an absent header would break curl and older clients.
  - Script on the page can fetch the bytes itself (`Sec-Fetch-Dest: empty` must be allowed, or downloads break) and render them. Nothing on the server can tell that apart from a download. The code comment says the answer is not writing the rendering code, which is what the frontend test is for.

## Code that enforces it

- `Server.handleDownloadAttachment`: sets the blob type, the disposition and `Vary`, and refuses render destinations. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
- `contentDisposition`: builds the `attachment` header and its ASCII and RFC 5987 forms. (src: backend/internal/server/handler_attachments.go#contentDisposition)
- The frontend test file asserts that no source file in the frontend creates a Blob or object URL from a response (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL"), and that attachment URLs are built in one place (test: frontend/src/pages/attachments-download-only.test.tsx#"has exactly one way to build an attachment URL").
- The logo and the site icon (#708) are the two places this origin renders an uploaded file inline. Neither is an attachment: the logo accepts PNG, JPEG and GIF, which are re-encoded as PNG and served as PNG only, and SVG is refused for it for the same reason (#165). The site icon's served files are encoded by the server from a decoded image. Both routes are public, carry no `Sec-Fetch-Dest` check (rendering is their purpose) and send the sandboxing policy `logoCSP`. (src: backend/internal/server/handler_logo.go#detectLogoType) (src: backend/internal/server/handler_logo.go#Server.handleServeLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleServeSiteIcon) (src: backend/internal/server/security_headers.go#logoCSP) (spec: DESIGN.md, section "Branding")

## Tests that pin it

- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: `Content-Disposition` begins `attachment;` and `Content-Type` is `application/octet-stream` for a text file whose content is HTML. Pins controls 1 and 2.
- `backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered`: a render destination is refused with 403, an allowed one is served, and `Vary` names `Sec-Fetch-Dest`. Pins control 3.
- `backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition`: the header builder for ordinary, non-ASCII and hostile names.
- `backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_AHostileFilenameCannotEscapeTheHeader`: a filename cannot break out of the header.
- `frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL"`: no Blob or object URL in the frontend source.
- `frontend/src/pages/attachments-download-only.test.tsx#"has exactly one way to build an attachment URL"`: attachment URLs are spelled out in one place (the allowed files are listed in the test).
- `frontend/src/pages/attachments-download-only.test.tsx#"uses the attachment URL only on a link that downloads"`: an attachment URL appears only on an `<a>` with a `download` attribute.
- `frontend/src/pages/attachments-download-only.test.tsx#"renders nothing that is not on the list"`: remote-content elements appear only in the listed places.

> [!question] No test asserts the `not_downloadable` error code; the tests assert the 403 status only.

## Do not "fix"

Do not add a thumbnail, a lightbox, an inline PDF view, or an `<img>` for an attachment, including behind the download route. Do not send `att.MimeType` back as `Content-Type`, because a browser renders the type it is given. Do not remove `Vary: Sec-Fetch-Dest` or the `Sec-Fetch-Dest` refusal because the frontend test passes without them. Do not refuse an absent `Sec-Fetch-Dest`, because that breaks command-line clients.

## What would reverse it

A previewer would reverse it. The specification's own terms are a separate origin or a sandboxing CSP for the rendered content, and a new ADR that supersedes this one. It also has to reopen the three controls and the accepted risks above.

## Sources

- (spec: DESIGN.md, section "Attachment scanning")
- (spec: DESIGN.md, section "Branding")
- (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
- (src: backend/internal/server/handler_attachments.go#contentDisposition)
- (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
- (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
- (test: backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition)
- (test: frontend/src/pages/attachments-download-only.test.tsx#"never turns a response into a blob or object URL")
- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
