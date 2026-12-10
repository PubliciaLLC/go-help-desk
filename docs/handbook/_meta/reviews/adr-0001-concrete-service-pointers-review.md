---
title: "Review: adr-0001-concrete-service-pointers"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: adr-0001-concrete-service-pointers

Accuracy review of [[adr-0001-concrete-service-pointers]] at the pinned sha. Reviewer: Fable. Not a zero-tolerance note.

## Verdict

**PASS WITH FIXES.** 14 claims checked: 0 wrong, 2 imprecise, 0 unverifiable. The decision statement matches the code. Both imprecise claims are in the list of interface-typed fields.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | The decision first appears in commit e67f74f7, 2026-09-12 (header) | TRUE | `git log -S"holds its domain services as concrete types" -- backend/internal/server/server.go` gives e67f74f7, dated 2026-09-12 | none |
| 2 | Decided by: not recorded (header) | TRUE | The comment and `.claude/CLAUDE.md` cite #73 and #68 and name no owner ruling | none |
| 3 | The comment sits above `Server.ProtectMCP`, and gives #73, bcrypt cost (#68) and the do-not-mock rule (Context) | TRUE | `backend/internal/server/server.go` lines 54 to 80, a free-standing comment block directly above the `ProtectMCP` doc comment | none |
| 4 | `Server` holds its domain services as concrete `*Service` pointers (Decision) | TRUE | `type Server struct` in `server.go` | none |
| 5 | 14 concrete `*X.Service` fields, named (Consequences) | TRUE | Counted in the struct: connections, users, tickets, registration, passwordReset, categories, passkeys, groups, tags, adminSvc, customFields, slaPolicies, cannedResponses, reports | none |
| 6 | The comment says eleven services, 140 methods, three interfaces (Consequences, question) | TRUE | Comment text, lines 61, 73 and 76 | none |
| 7 | 255 distinct `s.<service>.<Method>(` pairs in non-test files (Consequences) | TRUE | Reproduced with grep over the 14 field names: 255 | none |
| 8 | "The fields that are interfaces are `oauthClientStore OAuthClientLookup`, `authStore AuthStoreIface` and `apiKeyLookup authmw.APIKeyAuthFunc`" (Consequences) | IMPRECISE | `APIKeyAuthFunc` is a function type, not an interface: `backend/internal/middleware/auth.go` line 178, `type APIKeyAuthFunc func(...)`. The comment calls all three interfaces; the note repeats that without saying one is a func type | Say: two are interfaces and the third is a function type that the comment counts with them |
| 9 | The other interface-typed fields are the eight listed (Consequences) | IMPRECISE | Three more are interfaces and are not listed: `sessions SessionStore` (`server.go` line 755), `templateMailer TemplateMailer` (`handler_admin_email_templates.go` line 30), `webhookRedeliverer WebhookRedeliverer` (`handler_admin_webhook_history.go` line 17) | Add the three, or say the list is not complete |
| 10 | Nothing enforces the shape at compile time or by a check (Code that enforces it) | TRUE | No test or lint refers to the struct shape | none |
| 11 | No test pins it; the server tests have only identity-provider fakes `fakeOIDC`, `fakeIdP` (Tests) | TRUE | grep for `type fake`, `type stub`, `type mock` in `backend/internal/server/*_test.go` finds `fakeOIDCClaims`, `fakeOIDC`, `fakeIdP` only | none |
| 12 | The revisit conditions are the comment's own (What would reverse it) | TRUE | Comment lines 79 to 80 | none |
| 13 | A new HTTP test needs Postgres, as the testing rules require (Consequences) | TRUE | `.claude/CLAUDE.md`, "Testing Conventions": "Do not mock the DB" | none |
| 14 | The three named interface fields "cross a package boundary" (Do not fix) | TRUE | The comment's own reason, lines 73 to 76 | none |

## Alternatives, reversal, date and decider

- The rejected alternative (interfaces per service, #73) is the comment's own and is cited to it. Correct.
- "What would reverse it" matches the comment's revisit sentence.
- Date and decider carry a stated source (the introducing commit; "not recorded").

## Gaps a rebuilder would have to guess

- `.claude/CLAUDE.md` says "~280 method signatures"; the comment says "~140 interface declarations plus ~140 fake methods". The note gives neither figure. Minor.
- The struct also holds `setup *setupstore.Store`, a concrete store that is not a `*Service`. The note does not need it, but a reader counting "concrete pointers" will meet it.

## Diagram check

No diagram.

## Required fixes

1. Consequences, third bullet. Old: `The struct also holds other interface-typed fields, not named by the comment: ... and emailHealth notification.HealthReader.` New: add `sessions SessionStore`, `templateMailer TemplateMailer` and `webhookRedeliverer WebhookRedeliverer` to the list.
2. Same bullet. Add: `apiKeyLookup` is a function type (`authmw.APIKeyAuthFunc`), which the comment counts as an interface.

## Open questions in the note

The one question (stale counts in the comment) is real: the comment says eleven and three; the struct has 14 service pointers and at least 13 interface-typed or func-typed fields.

## Not checked

- The 255 figure against the compiler (the note says the same).
- Issue #73, #68 and #87 text on GitHub.
