---
title: "{{title}}"
type: template
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: backend
code_sources: []
design_sections: []
migrations: []
openapi_tags: []
aliases: []
---
<!--
Template for type: chapter (features) and type: note (cross-cutting notes).
When you use it: set type, area, owner_area, code_sources, design_sections, migrations,
openapi_tags; set status: draft; set verified_at to the sha you read at.
Keep every section. A section that does not apply gets one line: "Not applicable: <why>."
Rules: see the conventions note (citations, writing standard, rebuild checklist).
Delete this comment.
-->
# {{title}}

One paragraph: what this part of the system is for and who uses it.

**Spec:** `DESIGN.md`, sections "<heading>" and "<heading>". This note maps the spec to the
code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: what this note covers.
Out: what it does not cover, and the note that does (`[[other-note]]`).

## Concepts

Each term in one line, linked to its glossary entry (`[[glossary#Term]]`).

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `table_name` | reads and writes `column` | `[[data-group-note#table_name]]` |

## Rules

Numbered. One sentence each, present tense, with at least one `src:`, `test:` or `spec:`
citation (see the conventions note, "How a rule or an edge case must be cited").

1. Rule. (src: path#Symbol) (spec: DESIGN.md, section "Heading")

## Edge cases

Numbered. One input or situation and the system's answer, with the test that pins it.

1. Situation: answer. (test: path#TestName)

## Flows

A mermaid diagram (sequence for flows, state for lifecycles), at most about 25 nodes.

```mermaid
sequenceDiagram
    participant A as Actor
    participant S as Service
    A->>S: request
    S-->>A: answer
```

Caption: what the diagram shows. (src: path#Symbol)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call (capability row and cell) |
|---|---|---|---|

### MCP tools

| Tool | REST twin | Who may call |
|---|---|---|

### UI

Pages and components by path (`frontend/src/pages/...`), linked to the code-map note.

Screenshots, if the rig has the screen: see [[conventions#Screenshots]].

## Configuration

Settings keys (`[[settings-keys#key]]`) and environment variables (`[[env-vars#VAR]]`) this
part reads, with what each changes here.

## Events and audit

Events raised (link the events note) and audit actions written, each by its exact name.

## Security notes

Threats this part meets and how. Accepted risks, each linked to its ADR.

## Tests that pin it

- `path#TestName`: what it proves.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes listed with operationId and capability cell
- [ ] C3 MCP twins listed
- [ ] C4 settings keys and environment variables linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit actions listed
- [ ] C7 UI pages and components named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs linked
- [ ] C10 open questions flagged, not guessed
- [ ] C11 every fact a rebuilder needs is stated here, not only cited
- [ ] Feature-specific: (copy from the work package brief)

## Open questions

> [!question] Question, with what was checked and where the sources disagree.
