---
title: "Review: adr-0022-replies-append-only"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0022-replies-append-only

Accuracy review of [[adr-0022-replies-append-only]] at the pinned commit.

## Summary verdict

**PASS.** No WRONG and no IMPRECISE claim. One source line cites a document that does not mention the decision.

Counts: 13 claims checked, 0 wrong, 0 imprecise, 0 unverifiable.

Method: read `backend/internal/domain/ticket/store.go` (the `Store` interface), `backend/queries/tickets.sql` around line 187, `backend/internal/server/routes.go` (the reply routes), `backend/internal/database/replyindex/replyindex.go` (the two `UPDATE` statements), migration `000001`, and DESIGN.md line "Replies/thread" in section "Tickets (v1)". Searched every `.sql` and non-test `.go` file under `backend/queries` and `backend/internal` for `UPDATE ticket_replies`, `DELETE FROM ticket_replies` and a ticket delete.

## Claims

| # | Claim | Where | Verdict | Evidence | Fix |
|---|---|---|---|---|---|
| 1 | Date 2026-10-13, "Decided on #468 (2026-10-13)" | header | TRUE | DESIGN, "Replies/thread" bullet, verbatim | none |
| 2 | Decider not recorded | header | TRUE | DESIGN gives the issue and the date only | none |
| 3 | A reply cannot be edited or deleted by anyone; a correction is a new reply | Decision | TRUE | DESIGN: "**Append-only by design.** A reply cannot be edited or deleted, by anyone; a correction is a new reply." | none |
| 4 | The reply store exposes only `CreateReply` and `ListReplies` | Decision | TRUE | `Store` interface, "Replies" block: those two. `ReplyMatches` is a search read, not a write | none |
| 5 | The router has only `POST` and `GET` on `/tickets/{id}/replies` | Decision | TRUE | `routes.go`: `r.Post("/replies", s.handleAddReply)`, `r.Get("/replies", s.handleListReplies)` | none |
| 6 | Plus `POST` on the guest route | Decision | TRUE | `routes.go`: `r.Post("/replies", s.handleGuestAddReply)` in the guest router | none |
| 7 | `tickets.sql:187` is the insert | Decision | TRUE | line 187 is `-- name: CreateReply :exec`; the `INSERT INTO ticket_replies` follows | none |
| 8 | After insert, rows are changed only by the search-index maintenance, which rewrites `body_tsv` from `body` | Decision | TRUE | the only `UPDATE ticket_replies` statements in non-test code are in `replyindex.go` (three, all `SET body_tsv = ...`) | none |
| 9 | No statement deletes a reply row | Decision | TRUE | no `DELETE FROM ticket_replies` in `backend/queries` or non-test `backend/internal` | none |
| 10 | DESIGN names no rejected alternative | Alternatives rejected | TRUE | the bullet states the rule only | none |
| 11 | `ticket_replies.ticket_id` is `ON DELETE CASCADE` (migration 000001); no route deletes a ticket | Consequences | TRUE | `000001`: `ticket_id UUID NOT NULL REFERENCES tickets (id) ON DELETE CASCADE`; no ticket delete query exists (`DeleteTicketLink` is the only match) | none |
| 12 | Question callout: no erasure path is decided | Consequences | TRUE (a real open question) | nothing in the "Tickets (v1)" section answers it | none |
| 13 | "No test pins this" | Tests | TRUE | no test asserts the absence of a reply update or delete route. A new route would need a `routePolicy` row and golden rows (see [[adr-0017-route-policy-table]]), which records it but does not forbid it | none |

## Citation check

The Sources list ends with `.claude/CLAUDE.md`, section "Recorded architecture decisions". None of the seven bullets there is about replies. Remove the line, or say what it supports.

## Gaps

1. `author_id` is null only for a guest reply (query comment). Not needed for the decision, but it is the one nullable identity on the row.
2. The frontmatter `migrations` list was not checked against the body; the body cites migration 000001 for the cascade.
3. `body_format` has no column default since migration 000055 (query comment); every writer names it. Out of scope for the ADR, noted for the data note.

## Diagram check

No diagram in the note.

## Required fixes

None required. Recommended: remove the CLAUDE.md source line.

## Could not check

- Whether a migration ever rewrote reply bodies (a one-off data fix). Migrations were not searched for `UPDATE ticket_replies`; the ADR's claim is about application statements.
- No scratch database was built.
