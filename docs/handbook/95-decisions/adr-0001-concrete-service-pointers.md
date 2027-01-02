---
title: "ADR-0001: server.Server holds concrete service pointers, not interfaces"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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

The comment's counts were true when it was written. Commit bb366a97 (#721) rewrote them to fourteen services and about 260 methods. The service count still matches at 075d1109; the method count has grown since (see Consequences).

## Decision

`server.Server` holds its domain services as concrete `*Service` pointers. The fields that are interfaces are narrow contracts that cross a package boundary, and they are not seams added for testing. (src: backend/internal/server/server.go#Server)

## Consequences

- Handlers call services directly. A new HTTP test needs Postgres, as the project's testing rules already require.
- Changing a service's method set changes `Server` callers in the same package with no interface to update.
- Besides the services, the struct holds concrete non-service pointers: the limiters, `setup *setupstore.Store`, `cfg`, `router`, `origin`, `repBudget` and the SSO handlers. None of them is counted in the 14 service pointers above. (src: backend/internal/server/server.go#Server)
- The comment does not name a count of interface fields. It describes them as "the fields that ARE interfaces (the stores and lookups: AuthStoreIface, OAuthClientLookup, APIKeyAuthFunc, SessionStore, audit.Store and the like)". At 075d1109 the struct has 13 interface-typed fields and two function-typed ones: `sessions SessionStore`, `authStore AuthStoreIface`, `oauthClientStore OAuthClientLookup`, `auditStore audit.Store`, `passkeyStore webauthn.Store`, `emailTemplates emailtemplate.Store`, `templateMailer TemplateMailer`, `siteIcons siteicon.Store`, `rateStore ratelimit.Store`, `plugins plugin.Registry`, `repStore reputation.Store`, `emailHealth notification.HealthReader` and `webhookRedeliverer WebhookRedeliverer`, with `apiKeyLookup authmw.APIKeyAuthFunc` the function type; the other, `reopenTargetCheck`, is a test seam that is nil in production. Each is a store, registry or narrow contract at a package boundary, which fits the comment's reason. (src: backend/internal/server/server.go#Server)
- The struct has 14 concrete `*X.Service` pointer fields, the same fourteen the comment names: `connections`, `users`, `tickets`, `registration`, `passwordReset`, `categories`, `passkeys` (a `*webauthn.Service`), `groups`, `tags`, `adminSvc`, `customFields`, `slaPolicies`, `cannedResponses`, `reports`. The count of service methods called from the package is now larger than the comment's "about 260": a text match over the non-test files of `backend/internal/server` finds 295 distinct `s.<service>.<Method>(` pairs at 075d1109 (284 at 8e0829e9, 258 at 886631b1, 255 at e732b69b). The match was not checked against the compiler. The direction of the comment's argument holds, because more methods make an interface per service costlier, but the figure in the comment is out of date. (src: backend/internal/server/server.go#Server)
> [!question] The comment above `ProtectMCP` in `server.go` still says "about 260 methods called from this package at 1.3.0"; the count at 075d1109 is 295 by the match described above. The decision is unaffected. Whether to update the comment is a code change outside the handbook.


## Code that enforces it

Nothing enforces this at compile time or by a check. The shape is the code itself: the `Server` struct declares concrete `*Service` fields (src: backend/internal/server/server.go#Server), and the comment that records the reasoning sits above `Server.ProtectMCP` (src: backend/internal/server/server.go#Server.ProtectMCP).

## Tests that pin it

No test pins this choice. The server package's tests run against a real database, which is the project rule, and the server package has no fake that stands in for a domain service: a grep of the server tests for `fake`, `stub` and `mock` types finds the identity-provider fakes (`fakeOIDC`, `fakeOIDCClaims`, `fakeIdP`) and two one-method lookups for the API key credential check (`fakeKeys`, `fakeOwners`), which stand in for narrow stores, not services (src: backend/internal/server/credential_lookup_test.go#fakeKeys). One more stub, `stubTicketStore`, embeds `ticket.Store` and answers one `GetByID` call, for a real `ticket.Service` built on it; it is a store, not a service (src: backend/internal/server/store_error_text_test.go#stubTicketStore). A test that required an interface would be the way to pin the reverse.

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
