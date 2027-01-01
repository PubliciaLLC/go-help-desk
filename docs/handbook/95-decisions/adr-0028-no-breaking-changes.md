---
title: "ADR-0028: Existing behaviour does not change; a security fix that must break it is recorded as a breaking change"
type: adr
area: decisions
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/server/ticket_access.go
  - backend/internal/server/notify/webhook.go
design_sections:
  - "MCP Interface"
  - "Admin-Wide Audit View"
  - "Closed is terminal and read-only"
  - "Ticket list views"
migrations: []
openapi_tags: []
aliases: [ADR-0028, no breaking changes, breaking change policy]
---
# ADR-0028: Existing behaviour does not change; a security fix that must break it is recorded as a breaking change

- **Decision status:** Proposed
- **Date:** not recorded
- **Decided by:** not recorded. CLAUDE.md states the rule without a decider or a date. DESIGN says the 404 change was "made deliberately in this beta's bug-fix branch" and does not name who decided it.

## Context

The project's rule is in `.claude/CLAUDE.md`, section "No breaking changes": "When extending a feature, existing behavior must not change. Tests that pass before your change must still pass after it. If something must be removed, deprecate with an explicit comment explaining why, then remove in a separate commit." `docs/code-conventions.md` repeats the same section with the same text. Neither states an exception. (doc: .claude/CLAUDE.md, section "No breaking changes") (doc: docs/code-conventions.md, section "No breaking changes")

DESIGN and the 1.3.0 upgrade notes do not follow that rule without exception. Three examples:

- DESIGN, section "MCP Interface", records that the REST API now answers `404 not found`, not `403 forbidden`, for a ticket that exists and that the caller may not see. This closes an enumeration of sequential tracking numbers. DESIGN calls it "a breaking change to the REST API's published contract, made deliberately in this beta's bug-fix branch rather than deferred to a major version", and cites #174. (spec: DESIGN.md, section "MCP Interface")
- DESIGN, section "Admin-Wide Audit View", says a 365-day retention default would delete the first year of history from a setting the operator never touched, and names the "existing behaviour must not change" rule as the reason. (spec: DESIGN.md, section "Admin-Wide Audit View")
- `docs/upgrade-notes-1.3.0.md` has an operator checklist at the top, then a "Breaking changes (read first)" section. Its first entry is an API hardening change that refuses what keys and clients used to do, and it lists each change that makes a request fail or changes what a script or receiver sees. (doc: docs/upgrade-notes-1.3.0.md, section "Breaking changes (read first)")

## Decision

The rule as the code and DESIGN apply it:

1. A change keeps existing behaviour and existing tests, as CLAUDE.md says. (doc: .claude/CLAUDE.md, section "No breaking changes")
2. A new setting keeps the old behaviour when its key is absent. DESIGN's examples: an absent `closed_reopen_policy` reads as `off` (spec: DESIGN.md, section "Closed is terminal and read-only"), and an absent `audit_retention_days` means keep forever (spec: DESIGN.md, section "Admin-Wide Audit View"). A ticket-list setting whose key is absent reads as admins only, with no migration (spec: DESIGN.md, section "Ticket list views").
3. Where a security fix must change a published answer, it is made on purpose, it is listed under "Breaking changes" in the release's upgrade notes, and it is not deferred to a major version. This item is the exception. It comes from DESIGN and the upgrade notes. CLAUDE.md does not contain it. (spec: DESIGN.md, section "MCP Interface") (doc: docs/upgrade-notes-1.3.0.md, section "Breaking changes (read first)")
4. Removal is deprecated first, with a comment that says why, and the removal is a separate commit. (doc: .claude/CLAUDE.md, section "No breaking changes") An example of the deprecated state: the body-only webhook signature header `X-GHD-Signature` is marked `Deprecated`, kept unchanged so receivers that have not moved keep validating, and is to be removed in a future release. (src: backend/internal/server/notify/webhook.go#SignatureHeader) (src: backend/internal/server/notify/webhook.go#LegacySignatureHeader)

#738 shortened the deprecation window once. Four settings keys (`attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider`, `attachment_reputation_api_key`) were marked `Deprecated: unused`, with a comment saying they would be removed in the release after. They were added and retired inside the unreleased 1.3.0 beta, so #738 removed the constants and the table rows in the same release, after the commits that deprecated them, and migration 000080 deletes any row a beta database still holds. Nothing that shipped lost behaviour, which is why this is not a break. A key that had shipped would have to wait a release, as the rule says. (src: backend/internal/database/migrations/000080_retired_beta_keys.up.sql:1)

The 404 change is the example DESIGN names for item 3; the helper that answers "not found" for a ticket the caller may not see is its reference. It is not the only one: the 1.3.0 "Breaking changes" section lists other security changes made in code, such as the origin guard and the routes that became session only. (src: backend/internal/server/origin_guard.go#originGuard.wrap) (src: backend/internal/server/ticket_access.go#ticketNotFound)

## Since then

The 1.3.0 upgrade notes grew after the last pin, and the changes show the practice item 3 describes. This ADR does not sort them into security fixes and others. Each is a change to a published answer that is listed under "Breaking changes (read first)" or in the notes' "Changed behaviour", and each is labelled in the notes "From 1.2" (a break for an install that runs 1.2 now) or "Beta only" (a break only for an install that ran a 1.3.0 beta). (doc: docs/upgrade-notes-1.3.0.md, section "Breaking changes (read first)")

- Email addresses ignore case. Migration 000090 **refuses to run** while two live accounts hold one address in different capitals, before it changes anything, so the database stays at the version it was at. Otherwise it lower-cases every address and adds the CHECK `users_email_lower`. A deleted account that shares an address with another one in other capitals gives the address up (it becomes `deleted-<id>@invalid`, audited as `email_released`) and is not lower-cased. The server's `email-twins` command runs the same check read-only with the new image against the old database before the upgrade, and exits 1 while any live pair would stop the upgrade; `email-twins rename` and `email-twins retire` resolve a pair from the console, each a dry run unless `--confirm` is given. (src: backend/cmd/server/main.go#main) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57)
- The reopen target cannot be Resolved or Closed, and a stored value of either reopens into New (see [[adr-0023-closed-is-terminal]]). (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestUpdateSettings_ReopenTargetRefusesTerminalStatuses)
- A signed-in requester may reply 20 times an hour per ticket over REST and MCP together, where 1.2 had no limit; the 21st is `429 rate_limited`. Staff and copy recipients are not charged it. (src: backend/internal/server/server.go#Server.requesterReplyLimiter)
- Three new settings turn the Item and Type levels on for an upgraded install (migration 000082), because 1.2 served them; a fresh install stores nothing, so they read off. This is the opposite of a new setting that keeps the old behaviour when absent, and it is done in a migration so that the old behaviour is kept for an upgrade. (src: backend/internal/domain/admin/settings.go#KeyUsersShowItems) (src: backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql:18)
- A settings read that fails is no longer taken as "off" or as a default for five decisions: a password change, a password-reset mail, the API key lifetime, the scan policy and the scan address. Each now answers `500` or is retried, and the notes list them. The old answer was a silent wrong decision, so the change is a fix that changes an answer. (src: backend/internal/domain/admin/service.go#Service.ReadAPIKeyMaxLifetimeYears)
- An administrator's password reset sets `must_change_password`, so the account signs in with the password the administrator chose and may then do one thing, change it; 1.2 left the flag as it was and the account kept that password indefinitely. (src: backend/queries/users.sql:764)

The rule that a removal is deprecated first, then removed in its own commit, was not exercised again in this range.

## Alternatives rejected

- Deferring a security-driven contract change to a major version. Inferred from the code comment on `ticketNotFound`, not from DESIGN: the probe this closes was judged worse than the break. (src: backend/internal/server/ticket_access.go#ticketNotFound) (spec: DESIGN.md, section "MCP Interface")
- A default audit retention period, such as 365 days, because it would delete history on upgrade. (spec: DESIGN.md, section "Admin-Wide Audit View")

## Consequences

- The sources disagree, and this ADR records both. CLAUDE.md states no exception. DESIGN and the 1.3.0 notes make one, for security fixes that cannot be made without breaking a published answer. Only the owner can decide which of the two is the rule. Until then, item 3 above is practice that CLAUDE.md does not describe.
- The upgrade notes' "Breaking changes" list is the only record of what a release broke for scripts and receivers. A break that is not in that list is not covered by item 3.
- The sources do not say, for each listed break, whether it was a security fix. This ADR does not sort them. A reader who wants to know why a specific change was made should read its entry in DESIGN.
- Nothing in the test suite enforces this rule. Item 3 depends on the author listing the change.

> [!question] Which rule governs a security break?
> CLAUDE.md says no exception. DESIGN and the 1.3.0 upgrade notes make one for security fixes. Owner decision needed: either CLAUDE.md gets the exception, with its conditions, or the 1.3.0 breaks are re-read against CLAUDE.md. This is an open owner question.

## Tests that pin it

> [!question] No test pins this.
> No test checks that a change keeps existing behaviour, and none checks that a break is listed in the upgrade notes. The rule is enforced by review. Removal is not checked either.

## Do not "fix"

- Do not restore `403` for a ticket the caller may not see. That reopens the enumeration of sequential tracking numbers that the 404 closes. (src: backend/internal/server/ticket_access.go#ticketNotFound)
- Do not read item 3 as permission to break behaviour for any reason. It covers a security fix that cannot be made without breaking a published answer, and that is listed in the upgrade notes.
- Do not add a default retention period to the audit log to make it match other tools. See [[adr-0026-audit-access-retention-provenance]].
- Do not remove a field, route or status in place. Deprecate first, and remove in a separate commit.

## What would reverse it

An owner decision that changes CLAUDE.md, either to add the security exception with its conditions or to drop the exception that DESIGN practises. A new ADR would then supersede this one. Until that decision, both sources stay in force as written.

## Sources

- (doc: .claude/CLAUDE.md, section "No breaking changes")
- (doc: docs/code-conventions.md, section "No breaking changes")
- (spec: DESIGN.md, section "MCP Interface")
- (spec: DESIGN.md, section "Admin-Wide Audit View")
- (spec: DESIGN.md, section "Closed is terminal and read-only")
- (spec: DESIGN.md, section "Ticket list views")
- (doc: docs/upgrade-notes-1.3.0.md, section "Breaking changes (read first)")
- (src: backend/internal/server/ticket_access.go#ticketNotFound)
