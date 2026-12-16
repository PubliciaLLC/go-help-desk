---
title: "ADR-0022: Replies are append-only, and a correction is a new reply"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/store.go
  - backend/internal/database/ticketstore/ticketstore.go
  - backend/queries/tickets.sql
  - backend/internal/database/replyindex/replyindex.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/routes.go
design_sections:
  - "Tickets (v1)"
migrations:
  - "000001"
  - "000079"
  - "000087"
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

See also [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Decision

A reply cannot be edited or deleted by anyone, the administrator included. A correction is a new reply. The reply store writes a reply only through `CreateReply`, and reads one through `ListReplies` and, for an idempotency replay, `GetReplyByID`; it has no update or delete for a reply. The router has only `POST` and `GET` on `/tickets/{id}/replies`, plus `POST` on the guest route. (src: backend/internal/domain/ticket/store.go#Store) (src: backend/internal/server/routes.go#Server.ticketRouter) (src: backend/internal/server/routes.go#Server.guestRouter)

The insert is the only statement that writes a reply's content. (src: backend/queries/tickets.sql:177) The `ticket_replies` rows are changed after insert in two ways, and neither touches `body`. The search-index maintenance rewrites the derived full-text column `body_tsv` from `body`. (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare) (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne) And the foreign key `ticket_replies.cc_id` (migration 000079, `ON DELETE SET NULL`) clears the link to a copy-recipient row when that row is removed. The reply keeps its words, its `cc_email` and its side (`by_cc`), which the insert fixes, so removing a copy changes who the reply points at and nothing it says. (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:49) No statement deletes a reply row.

An `Idempotency-Key` retry does not write a second reply, and it does not edit the first. The key is claimed as the first statement of the reply's own transaction, so a key exists exactly when its reply does. A retry with the same key and the same request finds the claim and answers with the reply the first request made, read back by `GetReplyByID` as it is now and shaped for the caller: nothing is written, mailed or announced. A reply the caller can no longer hold, such as an internal note for someone who may no longer read the notes, answers not found. The claim row (`idempotency_keys`, migration 000087) carries the reply's id with no foreign key, so it neither points at the reply in a way that could cascade nor blocks anything; the hourly sweep deletes keys older than 24 hours and never touches a reply. (src: backend/internal/domain/ticket/idempotency.go#claim) (src: backend/internal/server/doors.go#Server.replayReply) (src: backend/internal/domain/ticket/idempotency.go#Service.SweepExpiredIdempotencyKeys) (src: backend/internal/database/migrations/000087_idempotency_keys.up.sql:19) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ReplyTwiceMakesOneReply) (test: backend/internal/server/handler_idempotency_test.go#TestIdempotencyKey_ConcurrentDuplicateRepliesMakeOneReply)

## Alternatives rejected

DESIGN does not name a rejected alternative for this rule. The reply rule is stated without one.

## Consequences

- The thread and the activity history can be relied on. An entry that was written stays as it was written.
- A mistake in a reply is corrected by a second reply. A requester or staff member who wants a reply hidden has no route to do it.
- DESIGN's account-deletion rule says there is no hard delete and no anonymisation, and that replies keep the person's display name. That is how the thread is kept. DESIGN does not say how a request to erase a person's words in a reply is handled. This is an open question, not an answer. See the callout below.
- A reply row's `author_id` is null only for a reply written by someone with no account: a guest, or a copy recipient writing through their own link (a signed-in copy has an author). (src: backend/internal/domain/ticket/service.go#Service.AddCopyReplyByLink) (spec: DESIGN.md, section "Dashboard")

> [!question] The comments on `CreateReply` (backend/queries/tickets.sql, lines 171 and 172, unchanged at 075d1109), on `Reply.AuthorID` and on `Service.AddGuestReply` still say that a guest's reply is the only one with no author. Since #737 a copy recipient's reply by link has none either. Should those comments be corrected? (src: backend/internal/domain/ticket/ticket.go#Reply) (src: backend/internal/domain/ticket/service.go#Service.AddGuestReply)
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
- (src: backend/queries/tickets.sql:177)
- (src: backend/internal/server/handler_tickets.go#Server.handleAddReply)
- (src: backend/internal/server/handler_tickets.go#Server.handleListReplies)
- (src: backend/internal/server/routes.go#Server.ticketRouter)
- (src: backend/internal/server/routes.go#Server.guestRouter)
- (src: backend/internal/database/replyindex/replyindex.go#Preparer.prepare)
- (src: backend/internal/database/replyindex/replyindex.go#Preparer.fillRowsOneByOne)
