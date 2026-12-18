---
title: API
type: moc
area: api
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# API

The contracts other programs depend on: REST conventions, error codes, authentication methods and scopes, the route map, MCP tools, OAuth endpoints and webhook payloads. The OpenAPI file `docs/api/openapi.yaml` is the REST contract; these notes state what it does not.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

- [[api-conventions]]: Decoder rules, pagination, filters, ids, time format.
- [[error-codes]]: The envelope and every error code: status, meaning, where raised.
- [[login-error-codes]]: Every code the single sign-on callbacks and the SPA put in /login?error= and /login?sso_step=: which provider writes it, what it means, the order each callback decides in, and the fixed text the login page shows.
- [[auth-methods-and-scopes]]: Cookie session, API key, OAuth client, connection token; scopes.
- [[route-map]]: OpenAPI tag to chapter; route groups; route-to-capability table.
- [[mcp-tools]]: Every MCP tool: arguments, persona cells, REST twin.
- [[oauth-and-well-known]]: The /oauth and /.well-known endpoints and metadata.
- [[webhook-payloads]]: Payload formats, signature V2, retries, ids-only raw payload.

## Related DESIGN.md sections

Plain-text references; DESIGN.md is outside this vault. [[design-map]] maps every heading to a note.

- DESIGN.md, section "API"
- DESIGN.md, section "REST API"
- DESIGN.md, section "MCP Interface"
- DESIGN.md, section "Authentication Methods"
- DESIGN.md, section "Credential Scopes"
