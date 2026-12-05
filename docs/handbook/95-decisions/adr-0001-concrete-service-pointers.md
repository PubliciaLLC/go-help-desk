---
title: "ADR-0001: server.Server holds concrete service pointers, not interfaces"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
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

The comment's counts were true when it was written and are not true at this commit. See Consequences.

## Decision

`server.Server` holds its domain services as concrete `*Service` pointers. The fields that are interfaces are narrow contracts that cross a package boundary, and they are not seams added for testing. (src: backend/internal/server/server.go#Server)

## Consequences

- Handlers call services directly. A new HTTP test needs Postgres, as the project's testing rules already require.
- Changing a service's method set changes `Server` callers in the same package with no interface to update.
- The struct also holds `setup *setupstore.Store`, a concrete store that is not a `*Service`. It is not counted in the 14 service pointers above. (src: backend/internal/server/server.go#Server)
- The comment names three fields that are interfaces: `oauthClientStore OAuthClientLookup` and `authStore AuthStoreIface` are interfaces, and `apiKeyLookup authmw.APIKeyAuthFunc` is a function type (`func(ctx, hashed) (auth.APIKey, user.User, error)`) that the comment counts with them. The struct also holds other interface-typed fields, not named by the comment: `passkeyStore webauthn.Store`, `emailTemplates emailtemplate.Store`, `templateMailer TemplateMailer`, `siteIcons siteicon.Store`, `sessions SessionStore`, `webhookRedeliverer WebhookRedeliverer`, `rateStore ratelimit.Store`, `plugins plugin.Registry`, `auditStore audit.Store`, `repStore reputation.Store` and `emailHealth notification.HealthReader`. Each is a store, registry or narrow contract at a package boundary, which fits the comment's reason, but the comment's "three" is out of date. The list is not claimed to be complete.
- The comment's counts are out of date at this commit: it says eleven services and about 140 methods. The struct has 14 concrete `*X.Service` pointer fields (`connections`, `users`, `tickets`, `registration`, `passwordReset`, `categories`, `passkeys`, `groups`, `tags`, `adminSvc`, `customFields`, `slaPolicies`, `cannedResponses`, `reports`). A grep of non-test files in `backend/internal/server` finds 255 distinct `s.<service>.<Method>(` call pairs. That grep is a text match and was not checked against the compiler.

> [!question] The comment above `Server.ProtectMCP` gives "eleven services", "140 distinct methods" and "three fields that ARE interfaces". The code has 14 service pointers and more interface fields than three. Either the comment is updated, or the owner accepts the stale counts. This ADR does not decide which.

## Code that enforces it

Nothing enforces this at compile time or by a check. The shape is the code itself: the `Server` struct declares concrete `*Service` fields (src: backend/internal/server/server.go#Server), and the comment that records the reasoning sits above `Server.ProtectMCP` (src: backend/internal/server/server.go#Server.ProtectMCP).

## Tests that pin it

No test pins this choice. The server package's tests run against a real database, which is the project rule, and the server package has no fake that stands in for a domain service: a grep of the server tests for fake types finds only identity-provider fakes (`fakeOIDC`, `fakeIdP`). A test that required an interface would be the way to pin the reverse.

## Do not "fix"

Do not add interfaces for the `*Service` fields so that HTTP tests can run without Postgres, and do not replace the database in handler tests with service fakes. Both are the change the comment rejected. Do not "clean up" the three named interface fields by making them concrete either: they cross a package boundary.

## What would reverse it

The comment names its own revisit conditions: a service grows behaviour worth testing at the HTTP layer without a database, or the integration suite becomes slow again. Either one needs a new ADR that supersedes this one. The comment's measured numbers (bcrypt cost, CI time) are the evidence to re-measure first.

## Sources

- (src: backend/internal/server/server.go#Server)
- (src: backend/internal/server/server.go#Server.ProtectMCP)
- (doc: .claude/CLAUDE.md, section "Recorded architecture decisions")
- (doc: .claude/CLAUDE.md, section "Testing Conventions")
- Introducing commit e67f74f7 (2026-09-12), cited for the date only.
