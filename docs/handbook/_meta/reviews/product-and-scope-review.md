---
title: Product and scope review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Product and scope review

Accuracy review of [[product-and-scope]] at the pinned commit. Reviewer: Fable. Every numbered rule, every non-goal row and both edge cases were checked. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 37 claims checked: 35 true, 0 wrong, 2 imprecise, 0 unverifiable. The v1 list, the later versions, the plugin state and all thirteen non-goals match DESIGN.md and the code. Two sentences need tightening: "Every route lives under `/api/v1` except `/health`", and the wording of the `email` source channel.

## Rules (12)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | TRUE | DESIGN "Versioning Roadmap" v4 row; `docs/design-questions.md` "3. Multi-tenancy": "v1 will be single-org (self-hosted)… v4 a SaaS product" | none |
| 2 | TRUE | `backend/internal/server/rootmux.go#NewRootMux`; DESIGN "Tech Stack" | none |
| 3 | TRUE | `backend/internal/ui/ui.go#FS` (`embed.FS`, sub-filesystem `dist`) | none |
| 4 | TRUE | DESIGN "Tech Stack", database row | none |
| 5 | TRUE | DESIGN "Tech Stack", deployment row ("Upgrade path to Kubernetes for v4") | The `doc:` citation to "9. Deployment target" supports only "Docker" (the answer is "docker? if this is a bad idea, let me know"); Kubernetes comes from the spec citation |
| 6 | TRUE | `NewRootMux`: seven patterns | none |
| 7 | TRUE | DESIGN "Versioning Roadmap" v1 row, item for item | none |
| 8 | TRUE | same section: "built ahead of the original v2 schedule and are shipped" | none |
| 9 | TRUE | `backend/internal/server/handler_admin_plugins.go`: list returns `s.plugins.List()`, install and uninstall answer 501 `not_implemented`, update calls `Enable` or `Disable`; `cmd/server/main.go` builds `plugin.NewRegistry()` and nothing calls `Register`; no caller of the registry's `Dispatch` outside the package; no admin page in `frontend/src` | Add that `POST /admin/plugins` is session-only while PATCH and DELETE stay machine-writable (`routes.go`, "R-16, the owner's call") |
| 10 | TRUE | DESIGN "Versioning Roadmap", last paragraph | none |
| 11 | TRUE | DESIGN "Users & Roles" and v3 row | none |
| 12 | TRUE | `backend/internal/domain/capability/tools.go#ToolCaps` holds the eleven tools; the "no tool" reasons are in `table.go` (`staffOnlyScreen`, `adminConsole`, `sessionAction`) | The citation shows which tools exist, not the "no tool" cells; cite the table too |

## Edge cases (2)

| # | Verdict | Evidence | Fix |
|---|---|---|---|
| 1 | IMPRECISE | "`email` is a reserved source channel that no entry point produces". In the code `email` is not a channel at all: `backend/internal/domain/ticket/ticket.go#SourceChannel` has `web`, `api`, `mcp`, `guest`, `phone`, and `ErrInvalidSourceChannel` lists those five. DESIGN "Tickets (v1)": "`email` is reserved for inbound mail and is a migration away". A reader could take "reserved channel" to mean the value exists and is unused | "`email` is not a source channel: the CHECK and the Go type allow five values, and DESIGN reserves the name for inbound mail, which would need a migration" (same wording in the non-goals row) |
| 2 | TRUE | `#Server.handleInstallPlugin` | none |

## Non-goals (13)

| Row | Verdict | Evidence |
|---|---|---|
| Attachment previewer | TRUE | `.claude/CLAUDE.md` "Recorded architecture decisions"; `handler_attachments.go#Server.handleDownloadAttachment` |
| Multi-tenancy, knowledge base, custom roles, working plugins | TRUE | DESIGN "Versioning Roadmap" |
| Inbound email | TRUE (wording as edge case 1) | DESIGN "Tickets (v1)" |
| Passwordless passkey sign-in | TRUE | DESIGN "Passkeys (WebAuthn)": "Passwordless sign-in is **not built**" |
| Passkey attestation | TRUE | same section: "**Attestation is deliberately not built** (#616 part a)" |
| IdP-initiated SAML | TRUE | DESIGN "SAML": sign-in "always opens a new request at the IdP… and accepts no return address" |
| Editing or deleting a reply | TRUE | DESIGN "Tickets (v1)": "**Append-only by design.**" |
| Hard delete or anonymisation | TRUE | DESIGN "User Management (Admin)": "There is no hard delete and no anonymisation" |
| MCP `resources/list` and `prompts/list` | TRUE | DESIGN "MCP hardening (1.3.0)": "stay unsupported" |
| Optimistic concurrency | TRUE | DESIGN "One request policy": "**Not done, deliberately (C-12):** no `ETag`/`If-Match` on `PATCH`" |

## Other claims (10)

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Flow diagram | TRUE | `NewRootMux`; outbound parties match the v1 row | none |
| REST: "Every route lives under `/api/v1` except `/health`" | IMPRECISE | Rule 6 of the same note lists `/.well-known/` and `/oauth/` at the root (`backend/internal/server/oauth_server.go#Server.OAuthHandler`: five discovery paths, `/oauth/register`, `/oauth/authorize`, `/oauth/token`, `/oauth/revoke`), and `/mcp` | "Every route of the REST API lives under `/api/v1` except `/health`; the OAuth endpoints and MCP are at the root (rule 6)" |
| MCP: eleven tools; `/mcp`, `/mcp/sse`, `/mcp/message` | TRUE | `ToolCaps`; `rootmux.go` comments | none |
| UI embedded | TRUE | `ui.go` | none |
| Security note (the owner's rule) | TRUE | `docs/upgrade-notes-1.3.0.md` line 11 | none |
| Later versions table | TRUE | DESIGN "Versioning Roadmap", row for row | none |
| Audience and scale | TRUE | `docs/design-questions.md` "17. Scale expectations" | none |
| Scope guards | TRUE | `.claude/CLAUDE.md` "Scope Guards" | none |
| Open question 1 | TRUE | design-questions: "custom fields, and canned responses in v2"; "16. Search": "v3 feature" | none |
| Open question 2 | TRUE | design-questions "14. API auth" | none |

## Gaps a rebuilder would have to guess

Few, as this note draws a boundary and owns no behaviour.

1. Whether the plugin routes must be built at all in a rebuild. The note says they exist and do nothing; it should say the OpenAPI contract and the route-policy table include them, so a rebuild that leaves them out fails those tests.
2. `prepare-reply-search`, `unlock` and `reset-factors`: the binary is also a console tool (`cmd/server/args.go#serverSubcommands`). Rule 2 says "single binary that serves…" and does not mention the subcommands; a pointer to [[cli-subcommands]] would do.
3. The v1 list names "MFA by TOTP or passkey" without saying a passkey is a second factor only; the non-goals table covers it, so this is minor.

## Diagram check

One flowchart, 11 nodes: correct. The guest arrow is labelled `/api/v1/guest`, which matches `guestRouter`.

## Required fixes

1. REST sentence, as above.
2. `email` channel wording in edge case 1 and the non-goals table.
3. Rule 12: add a citation to the table (`backend/internal/domain/capability/table.go`), or to `capability.go#Rule.MCP`.

## The note's question callouts

Both edge-case callouts are honest ("No test pins the absence of inbound email"; "No test was found that pins the `501`"). I did not find a plugin test either: no `*plugins*_test.go` under `backend/internal/server`.

## What I could not check

- The frontend for the absence of a plugin page beyond a search for "plugins" in `frontend/src` (three files, none an admin page).
- Issue numbers against GitHub.
