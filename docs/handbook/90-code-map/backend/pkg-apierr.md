---
title: "Package apierr"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/apierr/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [apierr, error envelope writer]
---
# Package apierr

`backend/internal/apierr`

## Responsibility

The package writes the JSON error body that the REST API uses for a refused request: `{"error":{"code":"...","message":"..."}}`, served as `application/json`. It is one function. It owns the envelope's shape and nothing else: it does not choose status codes, codes or messages, and it does not map domain errors to HTTP. Those choices belong to the callers ([[errors-and-envelope]]).

**Spec:** no DESIGN.md section names this package. The error envelope is described in [[errors-and-envelope]] and in the OpenAPI file. DESIGN.md wins on conflict.

## Imports

- Allowed: `encoding/json` and `net/http` (standard library). The package is an L2 leaf and imports nothing else in the module (`[[layering-and-dependencies]]` rule 11). Its own doc comment says any layer may use it.
- Forbidden: nothing in the code forbids an import. The package must stay free of application imports so that the middleware, the MCP layer and the handlers can all use it without a cycle.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Write` | func | Sets `Content-Type: application/json`, writes the status, and writes the envelope with `code` and `message`. (src: backend/internal/apierr/apierr.go#Write) |
| `envelope` | type | The body shape: an object with one `error` object holding `code` and `message`. (src: backend/internal/apierr/apierr.go#envelope) |
| `envelope.Error` | field | The nested object. Its two fields are tagged `code` and `message`. (src: backend/internal/apierr/apierr.go#envelope.Error) |

## Who calls it

- `internal/server` (`Error` in `respond.go` wraps `apierr.Write`, and the router's 404 and the MCP-off 404 call `Error`). (src: backend/internal/server/respond.go#Error) (src: backend/internal/server/server.go#apiNotFound)
- `internal/middleware`: the authentication, connection, guest-authentication, actor-limit, re-authentication and viewer middlewares refuse requests through `apierr.Write`. One example is the session refusal in `writeSessionRequired`. (src: backend/internal/middleware/auth.go#writeSessionRequired)
- `internal/mcp` writes its refusals through `apierr.Write`. (src: backend/internal/mcp/server.go#Server.Handler)

The packages above import `apierr` directly. Which error codes they send is listed in [[error-codes]].

## Rules

1. `Write` sets the `Content-Type` header to exactly `application/json`, then writes the status, then encodes the body. The header is set before the status, so it is sent. (src: backend/internal/apierr/apierr.go#Write) (test: backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON)
2. The body has one top-level key, `error`, whose value is an object with exactly two keys, `code` and `message`. (src: backend/internal/apierr/apierr.go#envelope) (test: backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON)
3. The encoded body ends with a newline, because `json.Encoder.Encode` appends one. The bytes are pinned for the 404 `not_found` case. (src: backend/internal/apierr/apierr.go#Write) (test: backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes)
4. A message with quotes and markup decodes back to the same text. (test: backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON)
5. `Write` does not check the encode error. The return value of `Encode` is discarded with `_ =`, so a failed write to the client is not logged. (src: backend/internal/apierr/apierr.go#Write)

> [!question] Rule 5 is not what `CLAUDE.md` asks for ("Return errors; never swallow them silently"). The OAuth error writer in `internal/server` logs the same failure (see Open questions). No test pins the discard.

## Edge cases

1. A `code` or `message` that is empty: the envelope still has both keys, with empty strings. No test pins this. (src: backend/internal/apierr/apierr.go#Write)

> [!question] No test pins this. The package does not validate `code` or `message`. The codes that callers pass are listed in [[error-codes]].

2. A status other than 4xx or 5xx: the function writes it as given. No test pins this. (src: backend/internal/apierr/apierr.go#Write)

## Flows

```mermaid
sequenceDiagram
    participant C as Caller (handler, middleware, MCP)
    participant A as apierr.Write
    participant W as http.ResponseWriter
    C->>A: Write(w, status, code, message)
    A->>W: Header Content-Type application/json
    A->>W: WriteHeader(status)
    A->>W: JSON body {"error":{"code","message"}} plus newline
```

The order inside `Write`: the header, then the status, then the body. A header set after `WriteHeader` would be ignored. (src: backend/internal/apierr/apierr.go#Write)

## Interfaces

### REST

Not applicable: the package is not a route. The error codes that reach the wire are in [[error-codes]].

### MCP tools

Not applicable: MCP tool errors are a separate result shape, see [[mcp-server]].

### UI

Not applicable.

## Configuration

Not applicable: the package reads no configuration.

## Events and audit

Not applicable: the package writes no events and no audit entries.

## Security notes

- The envelope carries only the code and the message that the caller passes. The package does not add detail, so the caller decides what leaks. Callers in the upload path deliberately omit the scanner's reason (see [[pkg-antivirus]] Rule 15).
- The message is JSON-encoded, so quotes in it cannot break the envelope. (test: backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON)
- The OAuth endpoints do not use this envelope. Their RFC 6749 error shape comes from `internal/server` (see Open questions), so a client that parses the envelope cannot rely on it for `/oauth/*` responses.

## Tests that pin it

- `backend/internal/apierr/apierr_test.go#TestWrite_IsTheEnvelopeAsJSON`: the status, the `application/json` header, and the decoded `code` and `message` for two cases, including quotes and markup.
- `backend/internal/apierr/apierr_test.go#TestWrite_ExactBytes`: the exact body bytes of a 404 `not_found`, with the trailing newline.

## Rebuild checklist

- [ ] C1 n/a: no tables
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a: no events or audit
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 n/a: no ADR governs the package
- [ ] C10 open questions flagged
- [ ] C11 the envelope shape, the header and the order of writes are stated here
- [ ] A rebuild writes `{"error":{"code","message"}}` with `application/json` and a trailing newline, and it is the only writer of that envelope.

## Open questions

> [!question] The package comment says "the API's one HTTP error envelope" and that every layer that refuses a request writes it here. At the pinned commit the OAuth endpoints write a different shape from `oauthError` in `internal/server/connections.go`: `{"error": code}`, plus `"error_description": desc` when the description is not empty, with `Cache-Control: no-store` and `Pragma: no-cache`, as RFC 6749 section 5.2 describes. The package comment is therefore not true for the OAuth endpoints. (src: backend/internal/server/connections.go#oauthError)

> [!question] `Write` discards the encode error, while `oauthError` in the same codebase logs it. Which is intended? (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/connections.go#oauthError)
