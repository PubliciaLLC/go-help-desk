---
title: "ADR-0001: server.Server holds concrete service pointers, not interfaces"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 886631b18f9ba3a9c5a949dc7a1539b284799d34
reviewed_by: ""
code_sources:
  - backend/internal/server/server.go
design_sections: []
migrations: []
openapi_tags: []
aliases: [ADR-0001, concrete service pointers]
---
# ADR-0001: server.Server holds concrete service pointers, not interfaces

- **Decision status:** Proposed
- **Date:** 2026-09-12 (the decision first appears in source in commit e67f74f7, "docs: record why Server holds concrete services, and close out F3 (#87)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded (the rationale is written in the code comment; no owner ruling is cited)

## Context

The HTTP server in `backend/internal/server` needs its domain services. Raised earlier as an architecture finding (#73), the proposal was to put interfaces between `Server` and each service so that HTTP tests could run without Postgres. The code comment above `Server.ProtectMCP` records the measurements that led to keeping concrete types. The comment's reasons: the handlers call a large number of service methods, so an interface per service means a long list of interface declarations and fake methods; the slow-test problem was bcrypt cost at production settings (#68), not coupling; and the project rule is not to mock the database, because service-level fakes hide the bugs that matter (missing claims, unique-index behaviour, foreign-key violations). (src: backend/internal/server/server.go#Server.ProtectMCP)

The comment's counts were true when it was written. Commit bb366a97 (#721) rewrote them; at 886631b1 they match the code (fourteen services, about 260 methods); see Consequences.

## Decision

`server.Server` holds its domain services as concrete `*Service` pointers. The fields that are interfaces are narrow contracts that cross a package boundary, and they are not seams added for testing. (src: backend/internal/server/server.go#Server)

## Consequences

- Handlers call services directly. A new HTTP test needs Postgres, as the project's testing rules already require.
- Changing a service's method set changes `Server` callers in the same package with no interface to update.
- The struct also holds `setup *setupstore.Store`, a concrete store that is not a `*Service`. It is not counted in the 14 service pointers above. (src: backend/internal/server/server.go#Server)
- The comment no longer names a count of interface fields. It describes them as "the fields that ARE interfaces (the stores and lookups)" and lists `AuthStoreIface`, `OAuthClientLookup`, `APIKeyAuthFunc`, `SessionStore` and `audit.Store`. The struct has more interface-typed fields than that list, among them `passkeyStore webauthn.Store`, `emailTemplates emailtemplate.Store`, `templateMailer TemplateMailer`, `siteIcons siteicon.Store`, `rateStore ratelimit.Store`, `plugins plugin.Registry`, `repStore reputation.Store`, `emailHealth notification.HealthReader` and `webhookRedeliverer WebhookRedeliverer`. Each is a store, registry or narrow contract at a package boundary, which fits the comment's reason. The list is not claimed to be complete. (src: backend/internal/server/server.go#Server)
- The comment's counts match the code at 886631b1: it says fourteen services and about 260 methods. The struct has 14 concrete `*X.Service` pointer fields (`connections`, `users`, `tickets`, `registration`, `passwordReset`, `categories`, `passkeys`, `groups`, `tags`, `adminSvc`, `customFields`, `slaPolicies`, `cannedResponses`, `reports`). A grep of non-test files in `backend/internal/server` finds 258 distinct `s.<service>.<Method>(` call pairs at 886631b1 (255 at the pinned sha e732b69b). That grep is a text match and was not checked against the compiler.


## Code that enforces it

Nothing enforces this at compile time or by a check. The shape is the code itself: the `Server` struct declares concrete `*Service` fields (src: backend/internal/server/server.go#Server), and the comment that records the reasoning sits above `Server.ProtectMCP` (src: backend/internal/server/server.go#Server.ProtectMCP).

## Tests that pin it

No test pins this choice. The server package's tests run against a real database, which is the project rule, and the server package has no fake that stands in for a domain service: a grep of the server tests for fake types finds only identity-provider fakes (`fakeOIDC`, `fakeIdP`). A test that required an interface would be the way to pin the reverse.

## Do not "fix"

Do not add interfaces for the `*Service` fields so that HTTP tests can run without Postgres, and do not replace the database in handler tests with service fakes. Both are the change the comment rejected. Do not "clean up" the interface-typed fields by making them concrete either: they cross a package boundary.

## What would reverse it

The comment names its own revisit conditions: a service grows behaviour worth testing at the HTTP layer without a database, or the integration suite becomes slow again. Either one needs a new ADR that supersedes this one. The comment's measured numbers (bcrypt cost, CI time) are the evidence to re-measure first.

## Sources

- (src: backend/internal/server/server.go#Server)
- (src: backend/internal/server/server.go#Server.ProtectMCP)
- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (doc: .claude/CLAUDE.md, section "Testing Conventions")
- Introducing commit e67f74f7 (2026-09-12), cited for the date only.
