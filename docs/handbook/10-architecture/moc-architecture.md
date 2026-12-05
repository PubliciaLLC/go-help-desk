---
title: Architecture
type: moc
area: architecture
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Architecture

How the running system is put together: processes, the path of a request, the layering rule, transactions, events, errors, configuration and background work. Read this before any feature chapter.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[system-context]]: The system and everything it talks to (C4 levels 1 and 2).
- [[runtime-and-processes]]: Startup order in main, goroutines and workers, shutdown.
- [[request-lifecycle]]: One request from the root mux through middleware, handler, domain and store.
- [[layering-and-dependencies]]: The inward dependency rule, domain purity, interfaces at boundaries.
- [[transactions-and-atomic]]: Transactions, the tx runner, retries, and ticket.Atomic with audit in one transaction.
- [[events-and-outbox]]: One change, one event; the outbox and its consumers.
- [[errors-and-envelope]]: The error envelope, domain errors to HTTP, logging at the boundary only.
- [[configuration-loading]]: How configuration loads and validates; settings against environment variables.
- [[background-jobs]]: SLA evaluator, outbox delivery and retry, audit retention, update check, cleanup.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Tech Stack"
- DESIGN.md, section "Ticket Events: One Change, One Event"
- DESIGN.md, section "How it works"
- DESIGN.md, section "The event"
