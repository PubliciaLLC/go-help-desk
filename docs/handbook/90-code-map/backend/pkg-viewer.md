---
title: "Package viewer"
type: package
area: code-map
status: stale
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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


> [!warning] Stale: `Viewer.TicketCCEnabled` was replaced by `Viewer.CopyReach` (type `viewer.CopyReach`). Change: the copy-access-honours-guest-position fix (branch fix/copy-access-honours-guest-cc-off). Re-check against the code before relying on it.

# Package viewer

`backend/internal/domain/viewer`

## Responsibility

The package defines the `Viewer`: the one value that describes who is making a request, what they are allowed to see, and how they proved it. It defines the kinds of caller (anonymous, guest, requester, staff, admin), the channels a request arrives by, the credential kinds, the staff scope, and, since 1.3.0, the tier a copy recipient holds on a ticket and the copy party a viewer reaches a ticket by. There is no `CC` kind: whether a requester is a copy is a per-ticket party, not a property of the caller. It maps an account's role to a kind. It does not decide what a viewer may do; the capability table and the ticket rules do that, and both read the `Viewer`. The viewer layer rule is in [[viewer-layer]].

**Spec:** `DESIGN.md`, section "One rule per question: the viewer layer (1.3.0)". DESIGN.md wins on conflict.

See also [[copy-reach]] for what a copy recipient sees at each copy reach.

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
| `Viewer` | type | One request's caller: kind, user ID, guest ticket (`GuestTicketID`), the copy row a copy's own link belongs to (`GuestCCID`, `uuid.Nil` for the guest's own link; set only with `GuestTicketID`), levels, scope, channel, credential kind, credential ID, machine flag, scopes, and the three copy fields below. (src: backend/internal/domain/viewer/viewer.go#Viewer) |
| `CCAccess`, `CCRead`, `CCReply`, `CCReplyNotes`, `CCAccess.String` | type, consts, method | What a copy recipient may do on one ticket, as an ordered `int`: read the public replies (`read`), reply and attach as the requester's side does (`reply`), and also read the internal notes (`reply_notes`). It lives here because the viewer carries it, and the ticket package aliases it, so the two cannot drift. (src: backend/internal/domain/viewer/viewer.go#CCAccess) (src: backend/internal/domain/viewer/viewer.go#CCAccess.String) |
| `CCParty` | type | Set on a viewer that reaches a ticket as a copy: `RowID` is the `ticket_ccs` row and `Access` the tier that row gives on that ticket. The viewer is a requester whatever role the account holds. (src: backend/internal/domain/viewer/viewer.go#CCParty) |
| `Viewer.CC`, `Viewer.TicketCCEnabled`, `Viewer.TicketCCAttachmentsEnabled` | fields | The copy party (nil unless the request reaches its ticket as a copy), and the `ticket_cc_enabled` and `ticket_cc_attachments_enabled` switches as the viewer was built: a copy row reaches nothing while the first is off, and a copy's upload is refused while the second is off. (src: backend/internal/domain/viewer/viewer.go#Viewer) |
| `Viewer.IsStaff` | method | True for `Staff` and `Admin`. (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff) |
| `Viewer.Who` | method | Maps the kind to a `catalogue.Who`. (src: backend/internal/domain/viewer/viewer.go#Viewer.Who) |
| `KindOfRole` | func | Maps a role and a fully-signed-in flag to a kind. (src: backend/internal/domain/viewer/viewer.go#KindOfRole) |

## Who calls it

- `internal/middleware` carries the `Viewer` on the request: `WithViewer`, `ViewerFrom`, `GetViewer`, and `BuildViewer`, which runs a build function per request. `guestauth.go` builds the guest viewer for a link (with `GuestTicketID` and `GuestCCID`), and `credential.go` and `provenance.go` also import the package. (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/middleware/viewer.go#GetViewer) (src: backend/internal/middleware/guestauth.go#GuestAuth)
- `internal/server` builds it for each actor: `buildViewer`, `buildCatalogueViewer` and `viewerForUser`, then `finish`, which sets the catalogue levels, the two copy switches (read with the other viewer settings in one snapshot) and, for staff, the scope through `loadScope`. (src: backend/internal/server/viewer.go#Server.buildViewer) (src: backend/internal/server/viewer.go#Server.finish) (src: backend/internal/server/viewer.go#Server.loadScope)
- `ticket.Access.AsCopy` installs `CC` on a viewer: a requester with the copy row attached and no staff scope, so every requester rule applies at once. (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy)
- `internal/mcp` reads it (`server.go`, `envelope.go`). The domain packages `ticket` (`actor.go`, `cc.go`, `cc_mail.go`, `cc_service.go`, `create_rules.go`, `filter.go`, `reply_rules.go`, `requester_view.go`, `scope.go`, `service.go`, `statuses_with_counts.go`, `visibility.go`), `customfield` (`service.go`, `viewer_rules.go`) and `capability` (`capability.go`) import the package and take a `Viewer` as an argument. Server files that import it include `doors.go`, `handler_ccs.go`, `handler_custom_fields.go`, `handler_dashboard.go`, `handler_tickets.go`, `source_channel.go` and `ticket_view.go`.

## Rules

1. `KindOfRole` returns `Requester` for any session that is not fully signed in, whatever its role. A session is not fully signed in while a second factor is owed or a password change is owed (the comment on `KindOfRole`). (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
2. `KindOfRole` returns `Admin` for the admin role and `Staff` for the staff role, when fully signed in. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
3. `KindOfRole` returns `Requester` for a role it does not recognise. (src: backend/internal/domain/viewer/viewer.go#KindOfRole)
4. `IsStaff` is true for `Staff` and `Admin` only. (src: backend/internal/domain/viewer/viewer.go#Viewer.IsStaff)
5. `Who` maps `Staff` and `Admin` to `catalogue.Staff`, `Requester` to `catalogue.Requester`, and `Guest` to `catalogue.Guest`. Every other kind, including `Anonymous`, maps to `catalogue.Unknown`. (src: backend/internal/domain/viewer/viewer.go#Viewer.Who)
6. The zero `Viewer` is `Anonymous`. (src: backend/internal/domain/viewer/viewer.go#Anonymous) (test: backend/internal/domain/viewer/viewer_test.go#TestViewer_ZeroValueIsAnonymous)
7. `Scope.Enforced` is false when the instance does not limit staff to their groups. The field comment says staff then see every ticket and the group and scope lists are not loaded. (src: backend/internal/domain/viewer/viewer.go#Scope)
8. `Viewer.Machine` is documented as true for a request that acts through a key, an OAuth client or a token rather than a web session. The package does not set it. The middleware sets `Actor.Machine` for an API key (`APIKeyAuth`), an OAuth client token (`BearerAuth`) and an MCP connection token (`ConnectionAuth`), and `Server.buildViewer` copies it to the viewer. (src: backend/internal/domain/viewer/viewer.go#Viewer) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/server/viewer.go#Server.buildViewer)
9. `CCAccess` is ordered: `CCRead` is zero, then `CCReply`, then `CCReplyNotes`, so a higher tier does everything a lower one does and the zero tier is the least. `String` gives `read`, `reply` and `reply_notes`, and `CCTier(n)` for a value nobody defined. (src: backend/internal/domain/viewer/viewer.go#CCAccess) (src: backend/internal/domain/viewer/viewer.go#CCAccess.String) (test: backend/internal/domain/ticket/cc_test.go#TestCCTier_String)
10. A viewer is a copy only when `CC` is non-nil, and `CC` is set by the ticket package for one ticket: it is set when a signed-in requester or staff member has no other access to the ticket and holds a live copy row while the copy switch is on. It is never set by this package. (src: backend/internal/domain/viewer/viewer.go#CCParty) (src: backend/internal/domain/ticket/visibility.go#Service.Access) (test: backend/internal/domain/ticket/access_test.go#TestAsCopy_IsRequesterShaped) (src: backend/internal/domain/ticket/visibility.go#Access.AsCopy)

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
- The copy tier and party are pinned in the ticket package: `backend/internal/domain/ticket/cc_test.go` (`TestCCTier_String`, `TestEffectiveCCAccess_Matrix`) and `access_test.go` (`TestAsCopy_IsRequesterShaped`, `TestAsCopy_CarriesTheTier`).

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
- [ ] C11 the kinds, the channels, the credential kinds, the copy tier and party, and the role mapping are stated here
- [ ] A rebuild has the same five kinds in the same order, the same zero value, and the same role mapping.

## Open questions

No open questions at the pinned commit.
