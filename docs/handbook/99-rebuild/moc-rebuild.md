---
title: Rebuild
type: moc
area: rebuild
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Rebuild

How to rebuild the system from this handbook: the build order in eleven milestones, and the
tests that prove each one. Read [[rebuild-guide]] first; it sends the reader into the
architecture, data model, feature and security notes milestone by milestone, and each
milestone ends at its gate in [[rebuild-acceptance]].

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

1. [[rebuild-guide]]: Build order, milestone by milestone (skeleton and configuration, schema,
   identity, tickets, catalogue and groups, authorisation and parity, notifications and
   outbox, features, MCP and connections, frontend, operations): what to read and what to
   build.
2. [[rebuild-acceptance]]: Per milestone, the existing tests and behaviours that prove a
   rebuild, whether each needs Postgres, the final gate (parity and email goldens, full
   suites), and which test names in DESIGN.md exist.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a
note.

- DESIGN.md, section "Tech Stack"
- DESIGN.md, section "Tests that define done"
- DESIGN.md, section "9. Tests"
