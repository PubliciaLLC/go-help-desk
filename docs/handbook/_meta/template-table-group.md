---
title: "{{title}}"
type: template
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
owner_area: data
code_sources: []
design_sections: []
migrations: []
openapi_tags: []
aliases: []
---
<!--
Template for type: table-group (data model). Name: data-<group>.
Every table in the schema is an H2 in exactly one data-* note (the checker counts them).
When you use it: set type: table-group, area: data-model, owner_area: data, code_sources
(migrations that create or alter the tables, the queries/*.sql file, the store package),
migrations (quoted six-digit strings), status: draft, verified_at.
Find every change to a table: the CREATE TABLE migration and every ALTER TABLE <name>.
Delete this comment.
-->
# {{title}}

One paragraph: what these tables hold together and which feature owns them.

```mermaid
erDiagram
    parent ||--o{ child : "has"
```

Caption: the tables in this group and their relations to each other and to tables in
other groups. (src: backend/internal/database/migrations/NNNNNN_name.up.sql:1)

## table_name

One or two sentences: what one row is.

| Column | Type | Null | Default | Constraints | Since migration |
|---|---|---|---|---|---|
| `id` | `uuid` | no | `gen_random_uuid()` | primary key | 000001 |

- **Indexes**: name, columns, unique or not, partial condition, why it exists. (src: migration:line)
- **Foreign keys**: column -> table.column, ON DELETE action. (src: migration:line)
- **CHECK constraints**: name and condition, in words and as written. (src: migration:line)
- **Triggers**: name, when it fires, what it does; "None." if none.
- **Data-repair migrations** that touched this table, and what they fixed.
- **Queries**: `backend/queries/<file>.sql`, and the store package that wraps them.
- **Used by**: the feature chapters that read or write this table, as wikilinks.

## Rules

Invariants the schema enforces (not the application), numbered and cited.

1. Invariant. (src: backend/internal/database/migrations/NNNNNN_name.up.sql:12)

## Rebuild checklist

- [ ] Every table in the group is an H2
- [ ] Every column: type, null, default, constraints, introducing migration
- [ ] Every index, foreign key (with ON DELETE), CHECK and trigger listed
- [ ] Data-repair migrations explained
- [ ] Query file and store package named
- [ ] Chapters that use each table linked
- [ ] Diagram matches the foreign keys

## Open questions

> [!question] Question, if any.
