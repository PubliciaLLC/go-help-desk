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
Template for type: package (code map). One note per Go package or frontend source folder.
Name: pkg-<package> for Go (pkg-ticket), fe-<folder> for the frontend (fe-lib).
When you use it: set type: package, area: code-map, owner_area, code_sources (the package
folder, e.g. backend/internal/domain/ticket/**), status: draft, verified_at.
Delete this comment.
-->
# {{title}}

`<repo path of the package>`

## Responsibility

Two or three sentences: what this package owns and what it deliberately does not.

## Imports

- Allowed: packages it imports, and why each is allowed by the layering rule
  (`[[layering-and-dependencies]]`).
- Forbidden: packages it must not import (for a domain package: database, server, any
  infrastructure package).

## Key types and functions

One line each, with a citation. List what a rebuilder must recreate, not every symbol.

| Symbol | Kind | What it does |
|---|---|---|
| `Service` | type | (src: path#Service) |
| `Service.Method` | method | (src: path#Service.Method) |

## Who calls it

Packages and entry points that use it (handlers, other services, workers, commands).

## Tests

- `path` (`TestName`): what the tests in this package prove.

## Chapters it serves

The feature chapters and notes this package implements, as wikilinks.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] Question, if any.
