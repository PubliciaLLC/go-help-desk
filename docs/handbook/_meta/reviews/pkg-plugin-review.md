---
title: "Review: pkg-plugin"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-plugin

Accuracy review of [[pkg-plugin]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files.

## Verdict

**PASS WITH FIXES.** 12 claims checked: 0 wrong, 1 imprecise, 0 unverifiable.

Twelve claims: none wrong, one imprecise. The registry rules and the routes are true. The first open question is already answered by the DESIGN.md section the note cites.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports `notification` and five standard packages (Imports) | TRUE | `go list`: context, errors, fmt, sync, time. | none |
| 2 | `Register` refuses a duplicate ID and names it (rule 1) | TRUE | `registry.Register`. | none |
| 3 | `Register` stores the plugin enabled (rule 2) | TRUE | `enabled: true`. | none |
| 4 | Unknown ID wraps `ErrNotFound` (rule 3) | TRUE | `Enable`, `Disable`. | none |
| 5 | `Dispatch` filters on enabled and subscribed, under the read lock, in map order (rules 4, 5) | TRUE | `registry.Dispatch`. | none |
| 6 | `Dispatch` discards handler errors and returns nil (rule 6) | TRUE | `_ = p.handler(ctx, event)`. | none |
| 7 | `List` sets only the manifest and the flag (rule 7) | TRUE | `registry.List`. | none |
| 8 | Four routes, with `RequireResource` and `DenyMachineCredentials` on POST only (Interfaces) | TRUE | `routes.go` lines 400 to 408. | none |
| 9 | No non-test call to `Register` or `Dispatch` (Who calls it) | TRUE | grep. | none |
| 10 | The route comment quoted in the callout (Interfaces) | TRUE | `routes.go`. | none |
| 11 | Two tests (Tests) | TRUE | One in each test file; `registry_test.go` holds no other test. | none |
| 12 | "Is the package a deliberate stub for v2, and should it be listed as such?" (Open questions) | IMPRECISE | DESIGN.md, section "Plugin Infrastructure (v2)", first paragraph: deferred from v1, the data model and admin routes exist, nothing registers a plugin, install and uninstall return 501, `Dispatch` is never called. The specification already lists it as a stub. | See fixes. |

## Gaps

- "The other tests in `registry_test.go` were not read": there are none.
- The Spec paragraph presents the v2 heading and the v1.3.0 code as a possible conflict. DESIGN.md describes exactly the code as it stands.

## Diagram check

The state diagram matches the registry: no unregister method exists.

## Required fixes

1. Old text:

   ````text
   Is the package a deliberate stub for v2, and should it be listed as such?
   ````

   New text:

   ````text
   DESIGN.md says it is: the section opens "Deferred from v1; 1.x has no working plugin system" and describes the registry and routes as they are in the code. Delete this callout and state the fact in Responsibility.
   ````

2. Old text:

   ````text
   The other tests in `registry_test.go` were not read for this note.
   ````

   New text:

   ````text
   `registry_test.go` holds no other test.
   ````

## Not checked

- The OpenAPI operation ids of the four routes, as the note says.
