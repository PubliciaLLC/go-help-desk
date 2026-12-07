---
title: API conventions
type: note
area: api
owner_area: backend
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/server/respond.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/handler_admin_connections.go
  - backend/internal/server/security_headers.go
  - backend/internal/server/ticket_access.go
  - backend/internal/domain/ticket/filter.go
  - docs/api/openapi.yaml
design_sections:
  - REST API
migrations: []
openapi_tags: []
aliases: [REST conventions, paging, pagination]
---
# API conventions

The rules every REST operation shares, so a client author can learn them once: where the API
lives, how request bodies are read, how lists are paged and counted, how tickets and other
things are named in a path, how times are written, and which headers every answer carries. The
OpenAPI file `docs/api/openapi.yaml` states the same frame in its `info` block and describes
each operation; this note says what the code does.

**Spec:** `DESIGN.md`, section "REST API". This note maps the spec to the code and states what a
rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: base path, request bodies, response bodies, paging and totals, identifiers, time values,
shared response headers, trailing slashes, method refusals.

Out: the error envelope and the decoder's refusals in detail ([[errors-and-envelope]]); every
error code ([[error-codes]]); who may call what ([[auth-methods-and-scopes]], [[route-map]]);
the origin guard and other request policy ([[request-policy]]); rate limits ([[rate-limits]]);
ticket list filters and sorting ([[ticket-list-views-and-filters]]); the security headers and
CSP as controls ([[headers-and-csp]]).

## Concepts

- **Bare array**: a list answer that is a JSON array with no wrapper object.
- **Total header**: `X-Total-Count`, the number of matches when a list answer is a bare array that is paged.
- **Tracking number**: a ticket's human name such as `GHD-2026-000001`. See [[ticket-model-and-statuses]].

## Data

Not applicable: conventions read and write no table of their own.

## Rules

### Paths and methods

1. The REST API is served under `/api/v1`; the one REST route outside it is `GET /health`. The OAuth endpoints at `/oauth/` and `/.well-known/` are HTTP APIs in another shape and are not REST; they are in [[oauth-and-well-known]]. (src: backend/internal/server/rootmux.go#NewRootMux) (src: backend/internal/server/server.go#Server.buildRouter) (spec: DESIGN.md, section "REST API")
2. A route mounted at a sub-router root (for example `/api/v1/tickets`) answers with and without a trailing slash; the OpenAPI file writes paths without one. (src: backend/internal/server/openapi_spec_test.go#canonicalPath) (src: docs/api/openapi.yaml:61)
3. A known path with the wrong method answers `405 method_not_allowed` with one `Allow` header line per method the path serves, so a client must read every `Allow` line. (src: backend/internal/server/server.go#Server.methodNotAllowed) (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow) (spec: DESIGN.md, section "REST API")

### Request bodies

4. Every JSON request body is read by one decoder: `Content-Type` must be `application/json` (parameters such as `charset` allowed), the body is at most 1 MiB, an undeclared field at any depth is `400 unknown_field`, and nothing may follow the first JSON value. The full list of refusals is in [[errors-and-envelope]] rule 14. (src: backend/internal/server/respond.go#readJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
5. An empty body (or white space only) is `400 bad_request` "a JSON body is required", except on five routes where it means `{}`: `PATCH /api/v1/tickets/{id}`, `POST /api/v1/tickets/{id}/resolve`, `POST /api/v1/guest/resend`, `POST /api/v1/me/sessions/revoke` and `POST /api/v1/me/sessions/end-unverified`. (src: backend/internal/server/respond.go#decodeOptionalJSON) (test: backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes)
6. JSON keys are matched to fields without regard to case, and a key sent twice is not refused (the last value wins); both are the behaviour of Go's `encoding/json`, which the decoder uses. (src: backend/internal/server/respond.go#readJSON) (src: docs/api/openapi.yaml:29)
7. A field a client may send that the server ignores is declared on the request type, so sending it is not an `unknown_field` error. (src: backend/internal/server/respond.go#decodeJSON)
8. Uploads (attachments, the logo, the site icon) are `multipart/form-data` read by their own handlers, not by the JSON decoder; the passkey finish routes read their body themselves, up to 64 KiB, and answer `413 too_large` above it. (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) (src: docs/api/openapi.yaml:35)

### Responses

9. A success body is JSON written with `Content-Type: application/json`; a refusal is the envelope `{"error":{"code","message"}}`. (src: backend/internal/server/respond.go#JSON) (src: backend/internal/apierr/apierr.go#Write)
10. Every answer under `/api/`, `/oauth/` and `/mcp` gets `Cache-Control: no-store` before the handler runs; a handler may set another value (the logo, the site icon files and attachment downloads do). Every answer from the four mounts that apply `securityHeaders` (the `/api` router, the MCP chain, the OAuth router and the app) gets `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`, a default `Content-Security-Policy`, and `Strict-Transport-Security: max-age=31536000` when `BASE_URL` is `https`. (src: backend/internal/server/security_headers.go#securityHeaders) (src: backend/internal/server/security_headers.go#noStorePath) (src: backend/internal/server/spa.go#NewSPAHandler) (src: backend/internal/server/server.go#Server.ProtectMCP)

### Lists and paging

11. `GET /api/v1/tickets`, `GET /api/v1/admin/audit` and `GET /api/v1/admin/connections` page with `limit` and `offset`. Over REST the default `limit` is 100 and the most is 200; a larger `limit` is clamped, not refused. An `offset` above 2,147,483,647 is clamped to it. A `limit` that is not a whole number or is below 1 is `400 invalid_limit` ("limit must be a whole number from 1"); an `offset` that is not a whole number or is below 0 is `400 invalid_offset`. An empty value counts as absent. (src: backend/internal/server/handler_tickets.go#pageValues) (src: backend/internal/server/handler_tickets.go#refusePaging) (test: backend/internal/server/page_params_test.go#TestPageParams) (test: backend/internal/server/page_params_test.go#TestPageParams_RefusesABadLimitOrOffset)
12. The MCP `list_tickets` tool uses the same parser with a default of 20 and a maximum of 100. (src: backend/internal/server/handler_tickets.go#pageLimitsFor) (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima)
13. `GET /api/v1/admin/users` pages with `page` (from 1) and `per_page` (default 50, at most 200, clamped); a request with no `page` is page 1 at 50 per page, and every other query parameter (`per_page`, `q`, `role`, `service_account`) is ignored, bad values included, because the handler replaces the query with `page=1`. With a `page`, a bad `page`, `per_page`, `role` or `service_account` is `400 bad_request`. A page past the end is an empty array. (src: backend/internal/server/handler_admin_users.go#Server.handleListUsers) (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeServesFifty) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped)
14. The ticket list, the admin user list and the admin connection list answer a bare array; the user and connection lists put the number of matches in `X-Total-Count`. The admin audit list answers an object with `entries`, `total` (capped) and `total_capped`. (src: backend/internal/server/handler_tickets.go#Server.handleListTickets) (src: backend/internal/server/handler_admin_users.go#Server.handleListUsersPaged) (src: backend/internal/server/handler_admin_connections.go#Server.handleListAllConnections) (src: backend/internal/server/handler_admin_audit.go#adminAuditListResponse)
15. A ticket list that searched replies says so in headers, because the body stays a bare array: `X-Replies-Searched` (`true` or `false`) when the search reports it, and `X-Reply-Index: building` while the reply index is not ready. Neither is sent when the request did not ask for a reply search. (src: backend/internal/server/handler_tickets.go#writeReplySearchHeaders)

### Identifiers and times

16. A ticket in a path (`/api/v1/tickets/{id}/...`) may be named by its UUID or its tracking number, in any case and with surrounding spaces trimmed; both forms pass the same access check, and a ticket the caller may not see answers as a missing one. (src: backend/internal/domain/ticket/service.go#CanonicalIdentifier) (src: backend/internal/domain/ticket/service.go#Service.ByIdentifier) (src: backend/internal/server/ticket_access.go#Server.requireTicketAccess) (test: backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces)
17. Other identifiers in paths and bodies are UUIDs; a handler refuses one that does not parse, with `400 invalid_id` or `400 bad_request` depending on the route (see [[error-codes]]). (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation)
18. A time in a query (ticket list `created_after` and the like, the audit range) is parsed as RFC 3339; one that does not parse is a `400`. Times in answers are Go's `time.Time` JSON form, RFC 3339 with fractional seconds when there are any. (src: backend/internal/domain/ticket/filter.go#parseInstant) (src: backend/internal/server/handler_admin_audit.go#parseAdminAuditQuery)

## Edge cases

1. `?limit=100000` on the ticket list: 200 rows at most, no error. (test: backend/internal/server/page_params_test.go#TestPageParams)
2. `?limit=0` or `?offset=-1`: `400 invalid_limit` or `400 invalid_offset` on REST; over MCP the `list_tickets` call is refused with the same words, as a tool error with no status or code. (test: backend/internal/server/page_params_test.go#TestPageParams_RefusesABadLimitOrOffset) (test: backend/internal/server/mcp_envelope_test.go#TestListPaging_SameRefusalsOnBothSurfaces)
3. `?page=1&per_page=1000` on the user list: clamped to 200. `?per_page=1000` with no `page` gives the first 50, because the query is ignored without `page`. (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PerPageIsClamped)
4. `DELETE /api/v1/tickets`: `405` with two `Allow` lines, `GET` and `POST`; `POST /health`: one line, `GET`. (test: backend/internal/server/error_shape_test.go#TestErrorShape_WrongMethodIs405JSONWithAllow)
5. A tracking number in lower case with a trailing space: the same ticket. (test: backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces)

## Flows

Not applicable: these are conventions. The path of one request through the server is in
[[request-lifecycle]].

## Interfaces

### REST

Every operation in `docs/api/openapi.yaml` follows these rules unless its own description says
otherwise. The file is checked against the router by tests ([[route-map]] rule 10).

### MCP tools

Not applicable, except the page size of `list_tickets` (rule 12); see [[mcp-tools]].

### UI

The app's API client is in [[api-client-and-data]].

## Configuration

- [[env-vars#BASE_URL]]: decides whether `Strict-Transport-Security` is sent (rule 10).

## Events and audit

Not applicable.

## Security notes

- An unknown field is an error, so a misspelt field never silently does nothing (rule 4).
- The 1 MiB body cap bounds what an unauthenticated route reads into memory (rule 4).
- The list maxima keep one request from asking for a whole table (rules 11 and 13).
- `no-store` keeps responses that carry a person's data out of shared caches (rule 10).

## Tests that pin it

- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the decoder.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_RequestBodyIsRequiredExceptOnBodyOptionalRoutes`: the five optional bodies.
- `backend/internal/server/page_params_test.go#TestPageParams`: defaults, clamps.
- `backend/internal/server/mcp_envelope_test.go#TestListPaging_SurfaceMaxima`: the REST and MCP maxima.
- `backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_PagedModeRefusesBadParameters`: the user list's refusals.
- `backend/internal/domain/ticket/service_views_test.go#TestByIdentifier_CaseAndSpaces`: ticket identifiers.

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 routes: the paged routes are named; every route is in [[route-map]]
- [x] C3 MCP paging stated
- [x] C4 `BASE_URL` linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 n/a
- [x] C7 UI linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0018-one-request-policy]]
- [x] C10 open questions flagged
- [x] C11 the conventions are stated here

## Open questions

> [!question] The OpenAPI `info` description says an empty body is read as `{}` on "exactly
> three" operations (`PATCH /tickets/{id}`, `POST /tickets/{id}/resolve`, `POST /guest/resend`).
> The code and the OpenAPI test name five: `POST /me/sessions/revoke` and
> `POST /me/sessions/end-unverified` too (rule 5). The frame text in the OpenAPI file is
> stale, and so is the doc comment on `decodeOptionalJSON`, which says "only those four".

> [!question] Paging differs by route: `limit`/`offset` on three lists, `page`/`per_page` on the
> admin user list; totals in `X-Total-Count` on two lists, in the body on the audit list, and
> not at all on the ticket list. This is what the code does; DESIGN.md does not state one paging
> convention.

> [!question] Rule 6 (case-insensitive keys, last duplicate wins) is the standard library's
> behaviour and the OpenAPI frame states it. No test pins it.
