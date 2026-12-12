---
title: "Review: pkg-viewer"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-viewer

Accuracy review of [[pkg-viewer]] at the pinned commit. Reviewer: Fable. Zero-tolerance area (authorisation: the viewer layer).

## Summary verdict

**PASS WITH FIXES.**

Every numbered rule was checked and all eight are true, as are the type descriptions. Nothing is wrong. One callout says no test pins the half-signed-in administrator; the test the note already cites has that case by name. The field list of `Viewer` misses one field.

Counts: 16 claims checked, 0 wrong, 2 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit). No Go test was run: the shared Postgres is in use by another agent. Test bodies were read instead. Numbers were recounted with `ls`, `grep -c`, `wc -l`, `find` and `go list`. Files opened: `viewer.go` and `viewer_test.go` in `backend/internal/domain/viewer` (both in full); declarations of `backend/internal/middleware/viewer.go` and `backend/internal/server/viewer.go`. Importers counted with `grep`.

## Claims

| # | Claim | Where in the note | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | `Kind` is an `int` enum; `Anonymous`, `Guest`, `Requester`, `Staff`, `Admin` in that order from zero | key table | TRUE | `iota` block | none |
| 2 | `Via`: `web`, `api`, `mcp`, `guest`, `system`, `cli` | key table | TRUE | six constants | none |
| 3 | `CredentialKind`: empty, `session`, `api_key`, `oauth_client`, `oauth_token` | key table | TRUE | five constants | none |
| 4 | `ScopeRule`: a category and an optional type; nil type is category-level | key table | TRUE | struct and comment | none |
| 5 | `Viewer`: "kind, user ID, guest ticket, levels, scope, channel, credential, machine flag and scopes" | key table | IMPRECISE | nine of ten fields. `CredentialID` (the id of the key, client or token) is missing | add `CredentialID` |
| 6 | Rule 1: `KindOfRole` is `Requester` for any session not fully signed in | Rules | TRUE | `if !fullySignedIn { return Requester }` | none |
| 7 | Rule 2: `Admin` for admin, `Staff` for staff, when fully signed in | Rules | TRUE | `switch role` | none |
| 8 | Rule 3: `Requester` for an unrecognised role | Rules | TRUE | default return; `TestKindOfRole` cases "unrecognised role" and "empty role" | none |
| 9 | Rule 4: `IsStaff` is true for `Staff` and `Admin` only | Rules | TRUE | `v.Kind == Staff \|\| v.Kind == Admin` | none |
| 10 | Rule 5: `Who` maps staff and admin to `catalogue.Staff`, requester to `Requester`, guest to `Guest`, everything else to `Unknown` | Rules | TRUE | `switch`; `TestViewer_IsStaffAndWho` includes `Kind(99)` | none |
| 11 | Rule 6: the zero `Viewer` is `Anonymous` | Rules | TRUE | `Anonymous Kind = iota`; `TestViewer_ZeroValueIsAnonymous` | none |
| 12 | Rule 7: `Scope.Enforced` false means staff see every ticket and the lists are not loaded | Rules | TRUE | comment on `Scope` | none |
| 13 | Rule 8: `Machine` is documented, and the package does not set it | Rules | TRUE | field comment; no function in the package writes it | none |
| 14 | Edge case 2 callout: "no test is named that pins the half-signed-in admin case specifically" | Edge cases | IMPRECISE | `TestKindOfRole` has the table case `{"half-signed-in admin is a requester", user.RoleAdmin, false, viewer.Requester}`, and the same for staff and user. The citation on the edge case is right; the callout under it is not needed | see fix 1 |
| 15 | The middleware has `WithViewer`, `ViewerFrom`, `GetViewer`, `BuildViewer`; the server has `buildViewer`, `buildCatalogueViewer`, `viewerForUser`, `loadScope` | Who calls it | TRUE | all eight are declared in the two files | none |
| 16 | `ticket`, `customfield` and `capability` import the package; `mcp` reads it | Who calls it | TRUE | non-test importers: `capability` 1 file, `customfield` 2, `ticket` 9, `mcp` 2, `middleware` 4, `server` 7 | none |

## Gaps a rebuilder would have to guess

- What "fully signed in" means is not stated: the comment on `KindOfRole` says a session is not fully signed in while MFA is owed or a password change is owed. A rebuilder needs both conditions.
- A guest `Viewer` carries `GuestTicketID`, "the one ticket a guest token opens", and `UserID` is `uuid.Nil` for Anonymous and Guest. Stated in the code, not in the note.
- `Kind.String` returns `kind(?)` for a value outside the five.
- There is no CC kind; the code comment says a CC is a per-ticket party (`capability.Party`). Worth one line, because a rebuilder will look for it.

## Diagram check

No diagram in the note. Nothing to check.

## Citations and uncited statements

All sampled citations support their sentences.

## Open questions in the note

The `Machine` question is real: the package does not set the field.

## Required fixes

1. Edge case 2 callout (claim 14).

Old:

````text
> [!question] The test name `TestKindOfRole` is cited for edge 2. Its body was not read for this note; no test is named that pins the half-signed-in admin case specifically.
````

New:

````text
`TestKindOfRole` pins this by name: its table has "half-signed-in admin is a requester", and the same case for staff and for user.
````

2. Key table, `Viewer` (claim 5).

Old:

````text
One request's caller: kind, user ID, guest ticket, levels, scope, channel, credential, machine flag and scopes.
````

New:

````text
One request's caller: kind, user ID, guest ticket, levels, scope, channel, credential kind, credential ID, machine flag and scopes.
````

## What could not be checked

No test was run (the package's tests need no database, and the bodies were read in full instead). Where the server sets `Machine`, `Via` and `Credential` was not traced; that belongs to [[viewer-layer]].
