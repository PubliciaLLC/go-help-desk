---
title: "Package viewer"
type: package
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/domain/viewer/**
design_sections:
  - "One rule per question: the viewer layer (1.3.0)"
migrations: []
openapi_tags: []
aliases: [viewer type, viewer layer types]
---
# Package viewer

`backend/internal/domain/viewer`

## Responsibility

The package defines the `Viewer`: the one value that describes who is making a request, what they are allowed to see, and how they proved it. It defines the kinds of caller (anonymous, guest, requester, staff, admin), the channels a request arrives by, the credential kinds, and the staff scope. It maps an account's role to a kind. It does not decide what a viewer may do; the capability table and the ticket rules do that, and both read the `Viewer`. The viewer layer rule is in [[viewer-layer]].

**Spec:** `DESIGN.md`, section "One rule per question: the viewer layer (1.3.0)". DESIGN.md wins on conflict.

## Imports

- Allowed: `internal/domain/catalogue` (for `catalogue.Levels` and `catalogue.Who`), `internal/domain/user` (for `user.Role`), `github.com/google/uuid`.
- Forbidden: the database, the server, the middleware. The middleware builds a `Viewer`; the package does not know about requests.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Kind` | type | The caller's kind, an `int` enum. (src: backend/internal/domain/viewer/viewer.go#Kind) |
| `Anonymous`, `Guest`, `Requester`, `Staff`, `Admin` | const | The five kinds, in that order from zero. `Anonymous` is the zero value. (src: backend/internal/domain/viewer/viewer.go#Anonymous) (src: backend/internal/domain/viewer/viewer.go#Admin) |
| `Kind.String` | method | The name of a kind. (src: backend/internal/domain/viewer/viewer.go#Kind.String) |
| `Via` | type | The channel: `web`, `api`, `mcp`, `guest`, `system`, `cli`. (src: backend/internal/domain/viewer/viewer.go#Via) |
| `CredentialKind` | type | `""` (none), `session`, `api_key`, `oauth_client`, `oauth_token`. (src: backend/internal/domain/viewer/viewer.go#CredentialKind) |
| `ScopeRule` | type | A category and an optional type: a group's scope entry. A nil type is a category-level scope. (src: backend/internal/domain/viewer/viewer.go#ScopeRule) |
| `Scope` | type | Whether staff scope is enforced, the group IDs, and the scope rules. (src: backend/internal/domain/viewer/viewer.go#Scope) |
| `Viewer` | type | One request's caller: kind, user ID, guest ticket, levels, scope, channel, credential kind, credential ID, machine flag and scopes. (src: backend/internal/domain/viewer/viewer.go#Viewer) |
| `Viewer.IsStaff` | method | True for `Staff` and `Admin`. (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) |
| `Viewer.Who` | method | Maps the kind to a `catalogue.Who`. (src: backend/internal/domain/viewer/viewer.go#Viewer.Who) |
| `KindOfRole` | func | Maps a role and a fully-signed-in flag to a kind. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) |

## Who calls it

- `internal/middleware` carries the `Viewer` on the request: `WithViewer`, `ViewerFrom`, `GetViewer`, and `BuildViewer`, which runs a build function per request. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/middleware/viewer.go#GetViewer)
- `internal/server` builds it for each actor: `buildViewer`, `buildCatalogueViewer` and `viewerForUser`, then `loadScope` for staff scope. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/server/viewer.go#Server.loadScope)
- `internal/mcp` reads it (`server.go`, `envelope.go`). The domain packages `ticket`, `customfield` and `capability` import the package and take a `Viewer` as an argument; the files that do so were listed by grep, not all read.

## Rules

1. `KindOfRole` returns `Requester` for any session that is not fully signed in, whatever its role. A session is not fully signed in while a second factor is owed or a password change is owed (the comment on `KindOfRole`). (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
2. `KindOfRole` returns `Admin` for the admin role and `Staff` for the staff role, when fully signed in. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
3. `KindOfRole` returns `Requester` for a role it does not recognise. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
4. `IsStaff` is true for `Staff` and `Admin` only. (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff)
5. `Who` maps `Staff` and `Admin` to `catalogue.Staff`, `Requester` to `catalogue.Requester`, and `Guest` to `catalogue.Guest`. Every other kind, including `Anonymous`, maps to `catalogue.Unknown`. (src: backend/internal/domain/viewer/viewer.go#Viewer.Who)
6. The zero `Viewer` is `Anonymous`. (src: backend/internal/domain/viewer/viewer.go#Anonymous) (test: backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous)
7. `Scope.Enforced` is false when the instance does not limit staff to their groups. The field comment says staff then see every ticket and the group and scope lists are not loaded. (src: backend/internal/domain/viewer/viewer.go#Scope)
8. `Viewer.Machine` is documented as true for a request that acts through a key, an OAuth client or a token rather than a web session. The package does not set it. (src: backend/internal/domain/viewer/viewer.go#Viewer)

## Edge cases

1. A zero `Viewer`: `Anonymous`, `Who` returns `catalogue.Unknown`. (test: backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous)
2. An admin whose session has not finished MFA: `Requester`, not `Admin`. Pinned by `TestKindOfRole`, whose table has "half-signed-in admin is a requester" and the same case for staff. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) (test: backend/internal/domain/viewer/viewer_test.go#TestKindOfRole)

## Flows

Not applicable: the package holds values and two pure functions.

## Interfaces

### REST

Not applicable: no routes.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Not applicable: the package reads no settings.

## Events and audit

Not applicable: the package writes no events or audit entries.

## Security notes

- A half-signed-in administrator is a `Requester` (Rule 1). Authority comes from a fully signed-in session. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
- Zero values are the least-privileged values: `Anonymous`, and `Unknown` in `Who`. (src: backend/internal/domain/viewer/viewer.go#Anonymous)

## Tests that pin it

- `backend/internal/domain/viewer/viewer_test.go#TestKindOfRole`: the role mapping (name only; body not read).
- `backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous`: the zero value.
- `backend/internal/domain/viewer/viewer_test.go#TestViewer_IsStaffAndWho`: `IsStaff` and `Who` (name only).
- `backend/internal/domain/viewer/viewer_test.go#TestKind_String`: the names of the kinds (name only).

## Rebuild checklist

- [ ] C1 n/a: no tables
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 n/a
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0013-viewer-layer]]
- [ ] C10 open questions flagged
- [ ] C11 the kinds, the channels, the credential kinds and the role mapping are stated here
- [ ] A rebuild has the same five kinds in the same order, the same zero value, and the same role mapping.

## Open questions

> [!question] The `Machine` field is documented but not set in this package. Where the middleware and server set it was not traced in this note; [[viewer-layer]] is the chapter for that.
