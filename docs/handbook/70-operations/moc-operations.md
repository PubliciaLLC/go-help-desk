---
title: Operations
type: moc
area: operations
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Operations

Running, building, configuring, upgrading and releasing the system.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[env-vars]]: Every environment variable: type, default, required, effect, since.
- [[docker-and-compose]]: Dockerfile stages, compose files, services, profiles, volumes.
- [[cli-subcommands]]: unlock, reset-factors, prepare-reply-search, email-twins, the three secrets commands (rotate, adopt, unseal), unknown-argument refusal.
- [[schema-changes]]: Adding a migration, regenerating sqlc, the migration check.
- [[upgrade-and-rollback]]: General upgrade and rollback procedure.
- [[release-process]]: Release workflow, image tags, version stamping.
- [[ci-pipelines]]: The five workflows, their jobs, what blocks a merge.
- [[website-and-openapi-sync]]: How the website and its OpenAPI copy are published.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "Tech Stack"
