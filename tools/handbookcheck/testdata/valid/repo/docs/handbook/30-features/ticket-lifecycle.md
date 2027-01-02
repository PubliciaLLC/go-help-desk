---
title: Ticket lifecycle
type: chapter
area: features
owner_area: backend
status: draft
verified_at: @SHA@
reviewed_by: ""
code_sources:
  - backend/internal/domain/ticket/**
design_sections:
  - Ticket Lifecycle
  - MCP connections > Audit
migrations: ["000001", "000002"]
openapi_tags: [Tickets]
aliases: []
---
# Ticket lifecycle

A ticket moves between states. Its rows live in [[data-tickets#tickets]]. The term is defined in [[glossary#Ticket]].

## Scope

In: ticket states. Out: the audit trail, which is in [[moc-features]].

## Rules

1. Closing a ticket is an operation on the ticket service. (src: backend/internal/domain/ticket/ticket.go#Service.Close) (spec: DESIGN.md, section "Ticket Lifecycle")
2. Ticket states are a typed string. (src: backend/internal/domain/ticket/ticket.go#Status)
   The first state is a named constant. (src: backend/internal/domain/ticket/ticket.go#StatusNew)

## Edge cases

1. Closing is tested. (test: backend/internal/domain/ticket/ticket_test.go#TestClose)
2. Filter door names keep their order. (test: frontend/src/lib/door.test.ts#"names every door the filter offers, in its order, and nothing else")

## Interfaces

The REST route is in OpenAPI. (src: docs/api/openapi.yaml#getTicket) The parity rule is in (doc: CONTRIBUTING.md, section "The parity matrix (routes, tools, and who may call them)"). The audit field is in (spec: DESIGN.md, section "MCP connections > Audit").

The table starts on line 2. (src: backend/internal/database/migrations/000001_init.up.sql:2)
