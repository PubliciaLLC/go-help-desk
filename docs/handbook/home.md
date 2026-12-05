---
title: Go Help Desk handbook
type: home
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: [handbook, start here]
---
# Go Help Desk handbook

This handbook is the design notebook for Go Help Desk. Its goal is that a capable team could
rebuild the application from these notes alone. It maps the specification to the code and
adds what the specification does not hold: architecture, data model, code map, operations,
testing and a rebuild guide.

The specification is `docs/DESIGN.md` in the repository. It stays the source of truth: where
a note summarises a DESIGN.md rule and the two disagree, DESIGN.md wins and the note is
fixed. DESIGN.md is outside this vault, so notes cite it in plain text, for example
`DESIGN.md, section "SLA Tracking (v1)"`, and state the facts a reader needs rather than
sending the reader away. [[design-map]] maps every DESIGN.md heading to the note that
covers it.

Every note records the commit it was checked against (`verified_at`) and its status
(`planned`, `draft`, `reviewed`, `verified`, `stale`). The rules for writing and reviewing
notes are in [[conventions]]. The list of every note, written or planned, is
[[note-inventory]].

On GitHub, links between notes (`[[note-name]]`) show as plain text. Open the folder
`docs/handbook/` as an Obsidian vault to follow them.

## Reading paths

- **New engineer**: [[moc-overview]], then [[moc-architecture]], then the feature chapter
  you will work on from [[moc-features]], then its code-map note from [[moc-code-map]].
- **Rebuilding the system**: [[moc-rebuild]] first; it gives the build order and points
  into the architecture, data model and feature chapters milestone by milestone.
- **Security review**: [[moc-security]], starting with [[threat-model]], then
  [[moc-decisions]] for the accepted risks.
- **Changing the schema**: [[schema-changes]], [[migration-history]] and the `data-*` note
  for the tables you touch, from [[moc-data-model]].
- **Writing or reviewing a note**: [[conventions]] and the templates in [[moc-meta]].

## Maps of content

1. [[moc-overview]]: what the product is, who uses it, the glossary.
2. [[moc-architecture]]: processes, request path, layering, transactions, events, errors.
3. [[moc-data-model]]: every table, the migration history, settings keys, indexes.
4. [[moc-features]]: one chapter per feature.
5. [[moc-security]]: threat model and cross-cutting defences.
6. [[moc-api]]: REST conventions, error codes, auth methods, MCP tools, webhooks.
7. [[moc-frontend]]: the React application.
8. [[moc-operations]]: environment variables, Docker, CLI, releases, CI.
9. [[moc-testing]]: test strategy and how to run each suite.
10. [[moc-code-map]]: one note per package and frontend folder.
11. [[moc-decisions]]: architecture decision records.
12. [[moc-rebuild]]: build order and acceptance checks.
13. [[moc-meta]]: conventions, templates, inventory, generated maps.

## Status board

The checker generates [[status-board]]: every note with its status and `verified_at`. It is
not kept by hand.
