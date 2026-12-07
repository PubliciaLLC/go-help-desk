---
title: "ADR-0022: Replies are append-only, and a correction is a new reply"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 35d81b6a9055b94482a280c846fa433113b0535e
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/tickets.sql
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/routes.go
design_sections:
  - "Tickets (v1)"
migrations:
  - "000001"
openapi_tags:
  - "Tickets"
  - "Guest"
aliases: [ADR-0022, append-only replies]
---
# ADR-0022: Replies are append-only, and a correction is a new reply

- **Decision status:** Proposed
- **Date:** 2026-10-13 (DESIGN: "Decided on #468 (2026-10-13)")
- **Decided by:** not recorded (DESIGN gives the issue and the date, not a decider)

## Context

A reply is what the requester and staff said to each other, and the ticket history is read as a record of it. If a reply could be edited, the person who reads the thread later could not tell what was said when. DESIGN records the rule in the Tickets section, under the reply and thread bullet, and points to #468 as the decision. (spec: DESIGN.md, section "Tickets (v1)")

## Decision

A reply cannot be edited or deleted by anyone, the administrator included. A correction is a new reply. The reply store exposes only `CreateReply` and `ListReplies`, and the router has only `POST` and `GET` on `/tickets/{id}/replies`, plus `POST` on the guest route. (src: backend/internal/domain/ticket/store.go#Store) (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.guestRouter)

The insert is the only statement that writes a reply's content. The `ticket_replies` rows are changed after insert only by the search-index maintenance, which rewrites the derived full-text column `body_tsv` from `body` and never changes `body` itself. No statement deletes a reply row. (src: backend/queries/tickets.sql:187) (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare) (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne)

## Alternatives rejected

DESIGN does not name a rejected alternative for this rule. The reply rule is stated without one.

## Consequences

- The thread and the activity history can be relied on. An entry that was written stays as it was written.
- A mistake in a reply is corrected by a second reply. A requester or staff member who wants a reply hidden has no route to do it.
- DESIGN's account-deletion rule says there is no hard delete and no anonymisation, and that replies keep the person's display name. That is how the thread is kept. DESIGN does not say how a request to erase a person's words in a reply is handled. This is an open question, not an answer. See the callout below.
- A reply row's `author_id` is null only for a reply written by a guest. (src: backend/queries/tickets.sql:188)
- Deleting a ticket row would cascade to its replies (`ticket_replies.ticket_id` is `ON DELETE CASCADE`, migration 000001). No route deletes a ticket, so the cascade is not reachable through the API.

> [!question] No erasure path for reply text.
> DESIGN does not say what happens when a person asks for their words in a reply to be removed. This ADR forbids editing and deleting replies through the application. Whether an erasure path exists, and who may use it, is not decided in any source read here.

## Tests that pin it

> [!question] No test pins this.
> No test asserts that a reply has no update or delete route, and none fails if one is added.

## Do not "fix"

- Do not add `PATCH` or `DELETE` on `/tickets/{id}/replies`, or an `UpdateReply` or `DeleteReply` method, to correct a typo or to remove an abusive reply. A correction is a new reply.
- Do not add a reply-edit path for staff or administrators without a new ADR. Permission to edit does not change the rule.

## What would reverse it

A new ADR that supersedes this one, with a decision on erasure and moderation. Until that exists, the rule holds for every role.

## Sources

- (spec: DESIGN.md, section "Tickets (v1)")
- (src: backend/internal/domain/ticket/store.go#Store)
- (src: backend/internal/database/ticketstore/ticketstore.go#Store.CreateReply)
- (src: backend/internal/database/ticketstore/ticketstore.go#Store.ListReplies)
- (src: backend/queries/tickets.sql:187)
- (src: backend/internal/server/handler_tickets.go#Server.handleAddReply)
- (src: backend/internal/server/handler_tickets.go#Server.handleListReplies)
- (src: backend/internal/server/routes.go#Server.ticketRouter)
- (src: backend/internal/server/routes.go#Server.guestRouter)
- (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare)
- (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne)
