---
title: Decisions
type: moc
area: decisions
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
aliases: []
---
# Decisions

Architecture decision records (ADRs). Each ADR states its decision status in its body. Every ADR is **Proposed** until the owner marks it Accepted; no author or reviewer may set Accepted (see [[conventions#Status values]]).

Every note below is listed in [[note-inventory]]. The candidate list that feeds later ADRs lives in the meta folder.

## Index

| ID | Title | Decision status | Date and its source | Area |
|---|---|---|---|---|
| ADR-0001 | server.Server holds concrete service pointers, not interfaces | Proposed | 2026-09-12 (decider not recorded) | backend, server wiring |
| ADR-0002 | ticket.Service.Close does not call CanTransitionStatus | Proposed | 2026-04-10 (initial commit; called a recorded decision from 2026-09-12; decider not recorded) | backend, tickets |
| ADR-0003 | ticket.Atomic hands its transaction both a Store and an audit.Store | Proposed | 2026-09-12 (decider not recorded) | backend, tickets, data |
| ADR-0004 | Attachments are download-only, with no previewer | Proposed | 2026-09-23 (decider not recorded) | security, attachments |
| ADR-0005 | Account-recovery audit entries are written after the change, best effort and detached | Proposed | 2026-09-28 (decider not recorded) | backend, users, audit |
| ADR-0006 | Browser sessions are rows in Postgres, not self-contained tokens | Proposed | 2026-09-13 (decider not recorded) | security, sessions |
| ADR-0007 | Each account has a security epoch, and a session minted under an older epoch is dead | Proposed | 2026-11-30 (decider not recorded) | security, sessions |
| ADR-0008 | Issued bearer secrets are random and stored as a hash, with three exceptions | Proposed | 2026-04-10 for API keys (decider not recorded) | security, credentials |
| ADR-0009 | A credential lives only as long as its owner's authority, ended in the same statement | Proposed | owner approval 2026-11-26 (owner, per DESIGN); first in source 2026-11-28 | security, keys, connections |
| ADR-0010 | Making a credential needs a proof of identity from the last 15 minutes; disabling an account never does | Proposed | 2026-11-28 (decider not recorded) | security, step-up |
| ADR-0011 | Every rate limit on a client counts in Postgres, per key window, and fails closed | Proposed | 2026-11-11 (decider not recorded) | backend, rate limits |
| ADR-0012 | A generated JWT signing key is stored unencrypted in `instance_secrets` | Proposed | 2026-10-13 (decider not recorded) | security, secrets |
| ADR-0013 | One rule per question, decided in the domain by who is asking | Proposed | 2026-11-29 (owner, per DESIGN) | backend, authorisation |
| ADR-0014 | What the code does not recognise, or cannot read, refuses | Proposed | 2026-11-29 (decider not recorded) | security, authorisation |
| ADR-0015 | Persona by capability is one Go table, and the only permission source | Proposed | 2026-11-29 (decider not recorded) | backend, authorisation |
| ADR-0016 | The parity matrix is the test contract for who may call what | Proposed | 2026-11-30 (decider not recorded) | backend, testing |
| ADR-0017 | Every route has a recorded class, held by a test and not by the router | Proposed | 2026-11-28 (decider not recorded) | security, API |
| ADR-0018 | One origin guard, one body rule and one error shape for every request | Proposed | 2026-11-27 (decider not recorded) | security, API |
| ADR-0019 | Every setting key is one row that says who may write it and what the dump shows | Proposed | 2026-11-28 (decider not recorded) | security, settings |
| ADR-0020 | MCP does what the person can do on the web, through the same doors, and marks ticket text as untrusted | Proposed | 2026-11-29 (owner, per DESIGN) | security, MCP |
| ADR-0021 | Assistants connect through OAuth 2.1 authorization code with PKCE, and their tokens work only at `/mcp` | Proposed | 2026-11-27 (owner, per DESIGN) | security, MCP |
| ADR-0022 | Replies are append-only, and a correction is a new reply | Proposed | 2026-10-13 (DESIGN, "Decided on #468"; decider not recorded) | backend, tickets |
| ADR-0023 | Closed is terminal by default, and a requester can never reopen it | Proposed | not recorded; decider not recorded | backend, tickets |
| ADR-0024 | One event per ticket per committed transaction, written to the outbox inside that transaction | Proposed | 2026-10-14 (DESIGN: the owner's goal; the in-transaction write was ruled 2026-10-15) | backend, events |
| ADR-0025 | A consumer is a channel row, with no shared event log, no ordering and no broker | Proposed | not recorded; decider not recorded | backend, events |
| ADR-0026 | The audit log is for administrators only, shown through an allow-list, kept forever by default, and stamped with its door by the store | Proposed | 2026-11-03 (DESIGN: the owner's access rule; provenance and retention dates not recorded) | security, audit |
| ADR-0027 | Webhook targets are checked at connect time, and identity-provider URLs are not | Proposed | 2026-09-14 (decider not recorded) | security, SSRF |
| ADR-0028 | Existing behaviour does not change; a security fix that must break it is recorded as a breaking change | Proposed | not recorded; decider not recorded | backend, compatibility |
| ADR-0029 | The last-administrator guard counts administrators, not the ways they sign in | Proposed | 2026-09-26 (CLAUDE.md bullet, commit 2da52897; decider not recorded) | security, users, sign-in |
| ADR-0030 | CIRCL's KnownMalicious field and hashlookup:trust are not read, and CIRCL never returns a detection | Proposed | 2026-09-24 (CLAUDE.md bullet, commit 6e05b818; decider not recorded) | security, reputation |
| ADR-0031 | Stored secrets are sealed under SESSION_SECRET, and the server refuses to start with a key that cannot open them | Proposed | 2026-12-06 (first in source 8fddedfc; no owner ruling in the repository) | security, secrets |

The date column says where each date comes from. A plain date is the day the decision first appears in source, not the day it was taken; the ADR body names the commit. A date marked DESIGN is a day that `docs/DESIGN.md` states for that decision: ADR-0022 (issue #468), ADR-0024 (the owner's goal and ruling) and ADR-0026 (the owner's access rule). ADR-0009's approval date is DESIGN's too. "Not recorded" means the ADR body gives no day: DESIGN states none, and the ADR does not name a first commit. For ADR-0023, DESIGN says only "Decided in #349". For two of these a first commit exists in git and the ADR body does not yet carry it: the per-channel outbox rows of ADR-0025 first appear in commit cbe98585 (2026-10-16, #510), and the "No breaking changes" rule of ADR-0028 first appears in `.claude/CLAUDE.md` in commit 1760c785 (2026-04-11). The table has no decided-by column. The decider is in each row's date cell: the cell names the owner where the ADR body cites an owner ruling, and says "decider not recorded" where it does not. The owner rulings are ADR-0009, ADR-0013 (the principle), ADR-0020, ADR-0021, ADR-0024 and ADR-0026 (the access rule). Each ADR body says who decided.

## Notes

- [[adr-0001-concrete-service-pointers]]: server.Server holds concrete *Service pointers, not interfaces.
- [[adr-0002-close-skips-transition-check]]: ticket.Service.Close does not call CanTransitionStatus.
- [[adr-0003-atomic-takes-audit-store]]: ticket.Atomic hands its transaction both a Store and an audit.Store.
- [[adr-0004-attachments-download-only]]: Attachments are download-only; there is no previewer.
- [[adr-0005-account-audit-best-effort]]: Account-recovery audit entries are written after the change, best effort and detached.
- [[adr-0006-sessions-are-server-rows]]: Browser sessions are rows in Postgres, not self-contained tokens.
- [[adr-0007-security-epoch]]: Each account has a security epoch, and a session minted under an older epoch is dead.
- [[adr-0008-secrets-stored-as-hashes]]: Issued bearer secrets are random and stored as a hash, with three exceptions.
- [[adr-0009-credentials-follow-owner]]: A credential lives only as long as its owner's authority, ended in the same statement.
- [[adr-0010-fresh-proof-for-credentials]]: Making a credential needs a proof of identity from the last 15 minutes; disabling an account never does.
- [[adr-0011-rate-limits-in-database]]: Every rate limit on a client counts in Postgres, per key window, and fails closed.
- [[adr-0012-jwt-key-stored-unencrypted]]: A generated JWT signing key is stored unencrypted in `instance_secrets`.
- [[adr-0013-viewer-layer]]: One rule per question, decided in the domain by who is asking.
- [[adr-0014-fail-closed-defaults]]: What the code does not recognise, or cannot read, refuses.
- [[adr-0015-capability-table]]: Persona by capability is one Go table, and the only permission source.
- [[adr-0016-parity-matrix-contract]]: The parity matrix is the test contract for who may call what.
- [[adr-0017-route-policy-table]]: Every route has a recorded class, held by a test and not by the router.
- [[adr-0018-one-request-policy]]: One origin guard, one body rule and one error shape for every request.
- [[adr-0019-settings-one-table]]: Every setting key is one row that says who may write it and what the dump shows.
- [[adr-0020-mcp-mirrors-the-person]]: MCP does what the person can do on the web, through the same doors, and marks ticket text as untrusted.
- [[adr-0021-mcp-connections-oauth-pkce]]: Assistants connect through OAuth 2.1 authorization code with PKCE, and their tokens work only at `/mcp`.
- [[adr-0022-replies-append-only]]: Replies are append-only, and a correction is a new reply.
- [[adr-0023-closed-is-terminal]]: Closed is terminal by default, and a requester can never reopen it.
- [[adr-0024-one-event-transactional-outbox]]: One event per ticket per committed transaction, written to the outbox inside that transaction.
- [[adr-0025-consumer-is-a-channel-row]]: A consumer is a channel row, with no shared event log, no ordering and no broker.
- [[adr-0026-audit-access-retention-provenance]]: The audit log is for administrators only, shown through an allow-list, kept forever by default, and stamped with its door by the store.
- [[adr-0027-outbound-address-checks]]: Webhook targets are checked at connect time, and identity-provider URLs are not.
- [[adr-0028-no-breaking-changes]]: Existing behaviour does not change; a security fix that must break it is recorded as a breaking change.
- [[adr-0029-last-admin-credential-guard]]: The last-administrator guard counts administrators, not the ways they sign in.
- [[adr-0030-circl-known-malicious-unread]]: CIRCL's KnownMalicious field and hashlookup:trust are not read, and CIRCL never returns a detection.
- [[adr-0031-secrets-sealed-under-session-secret]]: Stored secrets are sealed under SESSION_SECRET, and the server refuses to start with a key that cannot open them.
- `adr-candidates` (meta folder): decisions stated in docs/DESIGN.md that are not yet ADRs. Each row is a candidate, not a decision. Triage decides which become ADRs.

## How decisions are numbered

- File name: `adr-NNNN-slug.md`, with four digits and a short kebab-case slug. Title: `ADR-NNNN: <decision in a few words>`.
- Numbers run in order of creation and are never reused. A superseded ADR keeps its number.
- `.claude/CLAUDE.md` at the pinned sha has seven bullets under "Recorded architecture decisions". (The checkout on `main` has only four.) ADR-0001 to ADR-0004 come from bullets 1, 2, 3 and 5 (the fifth is attachments, ADR-0004). Bullet 4 is the `writeAuditEntry` exception, ADR-0005. The last two bullets are ADR-0029 (bullet 6, the last-administrator guard) and ADR-0030 (bullet 7, CIRCL `KnownMalicious`). ADR-0031 (secrets at rest) does not come from a bullet. The next free number is ADR-0032.

## Proposed to Accepted

- Every ADR starts Proposed, including the seven that come from CLAUDE.md (ADR-0001 to ADR-0005, ADR-0029 and ADR-0030).
- Only the owner marks an ADR Accepted. Authors and reviewers never set it.
- A decision that is later replaced is marked `Superseded by ADR-NNNN` in the old ADR's body, and the new ADR says what it supersedes. A rejected proposal is marked `Rejected`.
- The note's own status (`draft`, `reviewed`, `verified`) is separate from the decision status in the body.

## Related DESIGN.md sections

Each ADR lists its own DESIGN.md sections in its Sources. [[design-map]] maps every DESIGN.md heading to a note.
