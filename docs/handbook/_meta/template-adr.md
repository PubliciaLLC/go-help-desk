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
Template for type: adr. Name: adr-NNNN-short-slug (four digits, next free number;
check the decisions map of content). Title: "ADR-NNNN: <decision in a few words>".
When you use it: set type: adr, area: decisions, owner_area, code_sources (the code that
carries the decision), design_sections, status: draft, verified_at.
Decision status starts Proposed. Only the owner sets Accepted.
Delete this comment.
-->
# {{title}}

- **Decision status:** Proposed
- **Date:** YYYY-MM-DD (when the decision was taken, from the source; not today's date)
- **Decided by:** who took it, from the source (owner ruling, founding answer, or "not recorded")

## Context

The problem and the forces, in plain language. What made a decision necessary.
Cite where the context is recorded. (spec: DESIGN.md, section "Heading")

## Decision

What was decided, in one or two sentences, active voice.

## Consequences

What follows, good and bad. Name any accepted risk explicitly and add it to
`[[accepted-risks]]`.

## Tests that pin it

- `path#TestName`: what it holds in place.

## Do not "fix"

The change that looks like an improvement and would undo this decision, stated plainly, so
that nobody makes it without a new ADR.

## Sources

- (spec: DESIGN.md, section "Heading")
- (src: path#Symbol)
- (doc: path, section "Heading")
