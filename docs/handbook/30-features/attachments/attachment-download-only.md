---
title: Attachment download-only
type: chapter
area: features
owner_area: security
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/handler_attachments.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/routes.go
  - backend/internal/domain/ticket/service.go
  - frontend/src/pages/attachments-download-only.test.tsx
  - frontend/src/api/tickets.ts
design_sections:
  - Attachment scanning
migrations: ["000001"]
openapi_tags: ["Attachments"]
aliases: [attachment download, download-only, Sec-Fetch-Dest, not_downloadable]
---
# Attachment download-only

An attachment is a file a person can save. It is never shown in the page. This
chapter covers the download route and the three controls that stop a browser from
rendering a stored file on the help desk origin. The decision and its trade are in
[[adr-0004-attachments-download-only]]. The write path is in
[[attachment-upload-and-storage]].

**Spec:** `DESIGN.md`, section "Attachment scanning" (the subsection "Attachments are
download-only. There is no previewer, and there will not be one."). This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict. The
spec's own wording is that the `Content-Disposition` header "is a contract rather than
a convenience", and a test fails if it is removed.

## Scope

In: the download route, its checks in order, the response headers, the file-name
header builder, the frontend rules that keep attachments out of the page, and the
rule that nothing in the product renders an attachment.

Out: upload ([[attachment-upload-and-storage]]), the scan ([[attachment-scanning]]),
the reputation panel ([[attachment-reputation]]), and the logo and site icon, which are
the only uploads this origin renders inline (see the spec subsection "Attachment
scanning" and [[xss-and-content]]).

## Concepts

- **Download**: the `GET` of one stored file. It is the route that serves a stored file to a
  browser ([[glossary#Attachment]]).
- **Render destination**: the value of `Sec-Fetch-Dest` that says the browser will show
  the response, for example `image` (an `<img>`), `iframe`, `object` or `script`.
- **Navigation**: a top-level request with `Sec-Fetch-Dest: document`, typed in the
  address bar or followed as a plain link.
- **Blob type**: `application/octet-stream`, the `Content-Type` a download sends, except the `multipart/byteranges` answer to a multi-range request (Rule 8).

## Data

| Table | Role here | Data note |
|---|---|---|
| `attachments` | Read by `id` and checked against the ticket id (`Service.AttachmentOn`). The route reads `storage_path`, `filename`, `created_at` and `size_bytes`. `mime_type` is not sent or read here. | [[data-attachments#attachments]] |

## Rules

1. The download route is `GET /api/v1/tickets/{id}/attachments/{attachId}`. Its operation is `downloadAttachment`, and it needs the `ticket.attachments.read` capability. (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (src: backend/internal/domain/capability/routes.go#RouteCaps) (src: docs/api/openapi.yaml#downloadAttachment)
2. The route checks the `{attachId}` parameter is a UUID. A malformed id answers 400 `invalid_id`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
3. The route requires `capability.TicketAttachmentsRead` for the caller's viewer. The row gives Requester and CC `own`, Staff `in scope`, Admin `Yes`, and Anonymous and Guest `no`. CC is a copy recipient who reaches the ticket as a copy, at any tier, read-only included (see [[copy-recipients]]); `requireTicketAccess` has already put the copy's viewer on the request. A refusal goes through `handleError`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (src: backend/internal/domain/capability/table.go#buildTable) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess)
4. The attachment is loaded with `Service.AttachmentOn`. An attachment on another ticket answers the same 404 `not_found` as one that does not exist. (src: backend/internal/domain/ticket/service.go#Service.AttachmentOn) (test: backend/internal/server/ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim) (test: backend/internal/server/handler_attachments_404_test.go#TestDownloadAttachment_UnknownAttachmentReturns404)
5. The `Sec-Fetch-Dest` check runs after the attachment is loaded and before the file is opened. The allow list is: the header absent, `document`, or `empty`. Any other value answers 403 `not_downloadable` and the body "attachments can only be downloaded, not rendered in the page". (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
6. The comparison is an exact string match on the first value of the header (`Header.Get`). A value that differs only in case from `document` or `empty` is refused. No test pins this. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
7. The file is opened at `storage_path`. A file that is missing answers 404 `not_found` with the message "file not found on disk" and is logged at error. A file that is there but cannot be opened answers 500 `internal_error`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_open_faults_test.go#TestDownloadAttachment_AMissingFileIs404AndLogged) (test: backend/internal/server/handler_attachments_open_faults_test.go#TestDownloadAttachment_AnOpenFaultIs500)
8. The response sets `Content-Type: application/octet-stream` on every download, whatever `mime_type` or the file name says. The one exception is a request for several byte ranges: `http.ServeContent` then sets `Content-Type: multipart/byteranges; boundary=...`, and each part carries `application/octet-stream`. One range keeps `application/octet-stream`. Two answers that carry no file bytes also differ: a `304` has no `Content-Type`, and a `416` is `text/plain; charset=utf-8` with `ServeContent`'s error text. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
9. The response sets `Content-Disposition` to `attachment; filename="<ascii>"; filename*=UTF-8''<rfc5987>`, built by `contentDisposition`. (src: backend/internal/server/handler_attachments.go#contentDisposition) (test: backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition)
10. The file name in that header is cleaned before it is encoded. Bytes below 0x20, the byte 0x7f, `/` and `\` are removed. An empty result becomes `attachment`. (src: backend/internal/server/handler_attachments.go#contentDisposition)
11. A name longer than 200 bytes is cut to 200 bytes. The cut keeps the extension when it is 32 bytes or shorter, and then drops trailing bytes until the rest is valid UTF-8. For 5,000 `é` followed by `.pdf` the result is 98 `é` followed by `.pdf`. (src: backend/internal/server/handler_attachments.go#contentDisposition) (test: backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition)
12. The plain `filename=` form replaces each character above U+007E (every non-ASCII character) with one `_`, and escapes `\` and `"`. For `café — rapport №5.txt` it gives `filename="caf_ _ rapport _5.txt"`, not one underscore per byte. The `filename*=` form percent-encodes the cleaned name byte by byte, so every byte of a multi-byte character is encoded, and leaves unencoded only ASCII letters, digits and the twelve symbols in the `attrChar` constant of `rfc5987` (``!#$&+-.^_`|~``); `%`, `*` and `'` are encoded. (src: backend/internal/server/handler_attachments.go#rfc5987) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_KeepsANonASCIIFilename)
13. The response sets `Vary: Sec-Fetch-Dest` after the refusal in Rule 5, and before `ServeContent`. A refused request therefore carries no `Vary` header, and neither does the 404 for a missing file. The header is set on every response that reaches `ServeContent` (200, 206, 304, 412 and 416). The cited test pins `Vary` on the 200 only. No test pins the missing `Vary` on the 403 or on the 404. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
14. The response sets `Cache-Control: private, no-cache`. The security headers middleware sets `no-store` on every `/api/`, `/oauth/` and `/mcp` response first, and the download's value replaces it. A browser may keep the bytes but must ask the server before using them. A `416` carries no `Cache-Control` at all: `ServeContent` removes it before it writes a range error. `TestDownload_ProtectionsUnchanged` pins the value on a requester's download (test: backend/internal/server/ticket_views_test.go#TestDownload_ProtectionsUnchanged). (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#noStorePath)
15. The download passes through the security headers middleware, which is installed on the whole router, so the response carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` and a `Content-Security-Policy`. The middleware sets them before the handler runs, and sets the default policy only when no policy is already on the response when the middleware runs. The download sets none, so the default applies. (src: backend/internal/server/security_headers.go#securityHeaders) (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender) (test: backend/internal/server/security_headers_test.go#TestSecurityHeaders_AreSet)
16. The write deadline is set to `transferTimeout(size_bytes)` of the stored file, so a file stored under a larger limit still has time to leave. (src: backend/internal/server/handler_attachments.go#transferTimeout)
17. The body is sent with `http.ServeContent`, which answers range and conditional requests. Because the `Content-Type` header is already set, `ServeContent` keeps it for a request with no range or one range; for several ranges it replaces it (Rule 8). Its `Last-Modified` comes from `created_at`. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
18. The download route does not run the storage probe, so a read-only attachment directory still serves downloads. (test: backend/internal/server/handler_attachments_storage_test.go#TestAttachmentStorage_ReadOnlyDirectoryStillServesDownloads)
19. The download does not check the ticket's visibility itself. The ticket route group runs `requireTicketAccess` before the handler (src: backend/internal/server/routes.go#Server.ticketRouter). The handler's comment says the same. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
20. A restricted session (the account holds a second factor that the session has not proved, `auth.Restricted`) is refused the download with `403 mfa_cleanup_required` before any check in Rules 1 to 19 runs. The cleanup gate sits in `Server.buildRouter` ahead of routing, so a restricted session reaches neither the attachment lookup nor the header checks. Every route outside the cleanup allow list is refused the same way, and the download is not on that list. (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/cleanup_gate.go#cleanupOnlyAllow) (src: backend/internal/server/server.go#Server.buildRouter) (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/server/cleanup_gate_routes_test.go#TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused)

## Three controls

The spec and [[adr-0004-attachments-download-only]] describe the download as three
controls. Each one is in the handler, and each has the test that pins it.

| Control | Where | Pinned by |
|---|---|---|
| Blob type `application/octet-stream` | Rule 8 | `TestAttachmentDownload_IsAlwaysADownloadNeverARender` |
| `Content-Disposition: attachment` | Rules 9 to 12 | `TestAttachmentDownload_IsAlwaysADownloadNeverARender` (prefix `attachment;`) and `TestContentDisposition` |
| Refusal of render destinations, with `Vary` | Rules 5 and 13 | `TestAttachmentDownload_RefusesToBeRendered` (403 for each destination, 200 for `document`, `empty` and absent; `Vary` on the 200) |

A browser obeys `Content-Disposition` for a navigation and ignores it for a
subresource. `<img src>`, a CSS `url()`, `<video>` and `<object>` fetch the bytes and
render them whatever the headers say. That is why the third control exists. The
attachment `Sec-Fetch-Dest` values the code allows are `document` (a plain link or a
typed URL), `empty` (a `fetch()`, or an `<a download>` click, which the HTML spec
sends as `empty`), and absent (command-line clients and old browsers).

## Flows

Download order, as the handler runs it.

```mermaid
sequenceDiagram
    participant B as Browser
    participant H as handleDownloadAttachment
    participant C as capability.Require
    participant T as ticket.Service
    participant F as File
    B->>H: GET /tickets/{id}/attachments/{attachId}
    H->>H: parse attachId (400 invalid_id)
    H->>C: TicketAttachmentsRead
    H->>T: AttachmentOn(ticket, attachment)
    alt not on this ticket
        H-->>B: 404 not_found
    end
    alt Sec-Fetch-Dest not absent, document or empty
        H-->>B: 403 not_downloadable
    end
    H->>F: open storage_path
    alt file row has no file on disk
        H-->>B: 404 not_found "file not found on disk"
    else any other open failure
        H-->>B: 500 internal_error
    end
    H->>H: set octet-stream, Content-Disposition, Vary, Cache-Control
    H-->>B: ServeContent (200, 206, 304, 412 or 416)
```

Caption: the download checks in the order the handler runs them, from
`Server.handleDownloadAttachment`. The headers are set after the refusal, so a 403
carries none of them. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|
| GET | `/api/v1/tickets/{id}/attachments/{attachId}` | `downloadAttachment` | `ticket.attachments.read`: Requester (own), CC (own), Staff (in scope), Admin. Not Anonymous or Guest. |

The callers are a signed-in session, an API key with `tickets:read`, and an OAuth
client with `tickets:read` (src: docs/api/openapi.yaml#downloadAttachment). The
`ticket.attachments.read` row decides what each viewer may do. A machine credential
reaches no more than its owner's role allows, because its scopes only narrow that role
([[api-keys#Rules]] rule 16; the connection rules are in [[mcp-connections]]).

The response codes the handler returns are 400 `invalid_id`, 403 (capability), 404
`not_found`, 403 `not_downloadable`, 500 `internal_error`, 200 and the `ServeContent`
codes. The OpenAPI file also documents 304, 401, 412 and 416 for this operation (src:
docs/api/openapi.yaml#downloadAttachment).

### MCP tools

None. The MCP surface has `list_attachments` only (see [[attachment-upload-and-storage]]).

### UI

- `frontend/src/api/tickets.ts#attachmentDownloadUrl` is the one function that builds an
  attachment URL (src: frontend/src/api/tickets.ts#attachmentDownloadUrl).
- `frontend/src/components/ticket/AttachmentList.tsx` renders each attachment as a
  link to that URL with a `download` attribute.
- `frontend/src/pages/attachments-download-only.test.tsx` holds the frontend checks
  listed under Tests that pin it.

## Configuration

None. The download reads no settings and no environment variables.

## Events and audit

A download raises no event and writes no `audit_log` row. No test asserts that, and
the handler does not write one (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment).
See [[audit]].

## Security notes

- **Stored XSS on the help desk origin.** A rendered upload would run on the origin where staff sessions live (spec: DESIGN.md, section "Attachment scanning").
  Serving every download as an opaque blob with an attachment disposition is the
  defence (see [[adr-0004-attachments-download-only]] and [[threat-model]]).
- **Accepted risk AR-01.** A request with no `Sec-Fetch-Dest` header is served, so the
  render refusal does not apply to command-line clients and to browsers older than
  Chrome 80, Firefox 90 and Safari 16.4. Refusing an absent header would break those
  clients. Recorded in [[accepted-risks]].
- **Accepted risk AR-02.** Script already on the origin can fetch the bytes with
  `Sec-Fetch-Dest: empty` and render them itself. The server cannot tell that apart from
  a download. The frontend checks in this chapter catch the obvious cases at review time
  and are not a control (see the Tests section). Recorded in [[accepted-risks]].
- **Service worker.** The spec notes that a service worker never sees these headers and
  can replay a cached response to an `<img>`. It is same-origin page script, so it
  adds no capability that script does not already have (spec: DESIGN.md, section "Attachment scanning").
- **Cache.** `Vary: Sec-Fetch-Dest` stops a cached 200 from answering an `<img>` request
  for the same URL. `private, no-cache` stops a removed person's access being served
  from cache (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment).
- **Previewer.** The spec says there is no previewer and there will not be one: no
  lightbox, no thumbnail, no `<img>` pointing at the download route, no PDF viewer (spec:
  DESIGN.md, section "Attachment scanning"). A thumbnail, lightbox, inline PDF view or
  `<img>` for an attachment would reverse [[adr-0004-attachments-download-only]]. See
  "Do not change" below.

## Do not change

- Do not add a thumbnail, lightbox, inline PDF view or `<img>` that points at this route.
- Do not send `mime_type` (or any type from the name) as the `Content-Type`. A browser
  renders the type it is given.
- Do not remove `Vary: Sec-Fetch-Dest`, or the render refusal. The Go test
  `handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered` fails without either one (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment).
- Do not refuse an absent `Sec-Fetch-Dest`. It breaks command-line clients and old browsers.
- Do not add an allow list of "safe" types. The `Content-Type` is fixed, so a type list is the wrong control.

## Tests that pin it

Go (server package, `backend/internal/server/`):

- `handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender`: `attachment;` prefix, `nosniff`, `application/octet-stream`, and the payload bytes; a wrapped download is a readable archive.
- `handler_attachments_download_test.go#TestAttachmentDownload_KeepsANonASCIIFilename`: the non-ASCII name survives in `filename*=`.
- `handler_attachments_download_test.go#TestAttachmentDownload_AHostileFilenameCannotEscapeTheHeader`: a hostile name cannot break out of the header.
- `handler_attachments_disposition_test.go#TestContentDisposition`: the header for plain, non-ASCII and hostile names.
- `handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered`: 403 for each render destination and for an unknown value; 200 for `document`, `empty` and absent; `Vary` on a 200. It does not pin the code `not_downloadable`.
- `handler_attachments_404_test.go#TestDownloadAttachment_UnknownAttachmentReturns404`: a random id that exists nowhere answers 404.
- `handler_attachments_open_faults_test.go#TestDownloadAttachment_AMissingFileIs404AndLogged`: a row whose file was removed answers 404 "file not found on disk", and the log names the attachment id, not the path.
- `handler_attachments_open_faults_test.go#TestDownloadAttachment_AnOpenFaultIs500`: a file that exists but cannot be opened (an ELOOP symlink) answers 500 `internal_error`.
- `ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim`: another ticket's attachment answers the same 404 as a missing one, word for word.
- `ticket_views_test.go#TestDownload_ProtectionsUnchanged`: the `Cache-Control` value on a requester's download.
- `handler_attachments_storage_test.go#TestAttachmentStorage_ReadOnlyDirectoryStillServesDownloads`: downloads work with a read-only directory.

Frontend (`frontend/src/pages/attachments-download-only.test.tsx`). The file's own
comment says these checks match text. They "catch the obvious shapes", and a green run
is not proof:

- `#"renders nothing that is not on the list"`: each source file that renders remote content (`img`, `image`, `object`, `embed`, `iframe`, `frame`, `video`, `audio`, `source`, `track`, `createElement` of those, `dangerouslySetInnerHTML`, or a CSS `url(`) has the count in its allow list.
- `#"has exactly one way to build an attachment URL"`: the path `/attachments` is spelled in one builder, `src/api/tickets.ts`, and `guest.ts` makes its one upload post.
- `#"uses the attachment URL only on a link that downloads"`: every call to `attachmentDownloadUrl` sits in an `<a>` with a `download` attribute.
- `#"never turns a response into a blob or object URL"`: no `createObjectURL` or `new Blob(` in the frontend.

## Rebuild checklist

- [x] C1 Tables listed and linked (`attachments`).
- [x] C2 Route listed with method, path, operationId and capability cell.
- [x] C3 MCP twins: none.
- [x] C4 Settings keys and environment variables: none read.
- [x] C5 Rules and edge cases numbered and cited.
- [x] C6 Events and audit: none written.
- [x] C7 UI components named by path.
- [x] C8 Pinning tests named, with the frontend limits stated.
- [x] C9 ADRs linked ([[adr-0004-attachments-download-only]]).
- [x] C10 Open questions flagged.
- [x] C11 Facts stated in this note.
- [ ] Feature-specific: the three controls in the table above, each with its test, and
  the `Vary` on the 200 path only.
- [ ] Feature-specific: the header builder in Rules 9 to 12, with the 200-byte cut.

## Edge cases

1. A download with `Sec-Fetch-Dest: image` answers 403. (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
2. A download with `Sec-Fetch-Dest: somethingnew` answers 403, because the list is an allow list. (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
3. A download with no `Sec-Fetch-Dest` header answers 200. (test: backend/internal/server/handler_attachments_fetchdest_test.go#TestAttachmentDownload_RefusesToBeRendered)
4. A `.txt` file whose content is HTML is served as `application/octet-stream` with `attachment;`. (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_IsAlwaysADownloadNeverARender)
5. A name with a `"` or a line break cannot end the header early. (test: backend/internal/server/handler_attachments_download_test.go#TestAttachmentDownload_AHostileFilenameCannotEscapeTheHeader) (test: backend/internal/server/handler_attachments_disposition_test.go#TestContentDisposition)
6. An attachment id that belongs to another ticket answers 404. (test: backend/internal/server/ticket_views_test.go#TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim)
7. A file that is missing from disk answers 404 `not_found` with "file not found on disk", and the error log line names the attachment id, not the path. (test: backend/internal/server/handler_attachments_open_faults_test.go#TestDownloadAttachment_AMissingFileIs404AndLogged)
8. A download with `Sec-Fetch-Dest: image` and an unknown attachment id answers 404 and not 403, because the attachment is loaded first. (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment)
   > [!question] No test pins this.

The code `not_downloadable` is not pinned by a test: the tests check the 403 status only (see "Tests that pin it"). The OpenAPI file documents the code (src: docs/api/openapi.yaml#downloadAttachment).

## Open questions

- Script that fetches the bytes with `Sec-Fetch-Dest: empty` and renders them is not caught
  by the server. This is AR-02 in Security notes, recorded in [[accepted-risks]]. The
  frontend test catches only the obvious shapes.

> [!question] **Cache-Control on the download.** The OpenAPI file, `downloadAttachment` 200 headers, says "Always private, max-age=3600." The code sets `Cache-Control: private, no-cache` (`backend/internal/server/handler_attachments.go`, Rule 14), and DESIGN.md says "an attachment download changes from `private, max-age=3600` to `private, no-cache`". This note does not decide which one a client should expect.
