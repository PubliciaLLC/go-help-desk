---
title: Accepted risks review
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
---
# Accepted risks review

Accuracy review of [[accepted-risks]] at the pinned commit. Reviewer: Fable. Zero-tolerance note: every row's risk, source and ADR link was checked. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 26 claims checked (22 rows, 4 others): 21 true, 0 wrong, 5 imprecise, 0 unverifiable. Every risk is stated as its source states it, and every `spec:` citation names the section the passage is really in. The imprecise items are all in the ADR column: four rows link an ADR that exists but does not record the risk, and the "(when written)" wording is out of date now that ADR-0005 to ADR-0028 are in the vault.

## Rows

"Source" means I found the passage in the cited DESIGN.md section or symbol and it says what the row says. "ADR" means I opened the linked ADR and looked for the risk.

| Id | Source | ADR link | Verdict | Evidence and fix |
|---|---|---|---|---|
| AR-01 | TRUE | holds it | TRUE | `backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment` comment: "Absent is allowed… browsers older than Chrome 80, Firefox 90 and Safari 16.4… That is a gap". `adr-0004` Consequences says the same |
| AR-02 | TRUE | holds it | TRUE | same comment ("Page script can fetch the bytes itself"); `.claude/CLAUDE.md`; `frontend/src/pages/attachments-download-only.test.tsx` exists |
| AR-03 | TRUE | holds it | TRUE | DESIGN "Authentication Methods": "stored unencrypted in `instance_secrets`, on purpose (#454)" with both reasons; `domain/auth/jwtsecret.go#ResolveJWTSecret` (`len(env) >= 32`) |
| AR-04 | TRUE | holds it | TRUE | DESIGN "Other protections": "deliberately *not* address-checked"; `routes.go` puts `DenyMachineCredentials` and `RequireRecentAuth` on `PUT /admin/saml` and `PUT /admin/oidc`; `adr-0027` Decision |
| AR-05 | TRUE | holds it | TRUE | DESIGN "Other protections": "The list is closed and cannot be complete… `2001::/23` is not refused as a whole… Outbound ports are not restricted"; `adr-0027` |
| AR-06 | TRUE | holds it | TRUE | same passage: "That is accepted: only an administrator can configure a hook"; `adr-0027` Consequences |
| AR-07 | TRUE | none yet | TRUE | DESIGN "Identity provider lockout guard (#300)": "**A narrow race is accepted.**" |
| AR-08 | TRUE | does not hold it | IMPRECISE | DESIGN "Credential Scopes": "that remains accepted". `adr-0009-credentials-follow-owner` exists (the row says "when written") and mentions promotion only in a `[!question]` about tracing; it does not record this risk. Fix: drop "(when written)"; either add the consequence to ADR-0009 or mark the row "ADR: none yet" |
| AR-09 | TRUE | none yet | TRUE | DESIGN "A credential's life follows its owner's (C-03, F5)": "which is accepted: it is a tidiness cap"; `domain/auth/apikey.go#MaxKeysPerAccount` = 25 |
| AR-10 | TRUE | does not hold it | IMPRECISE | DESIGN "Endpoints": "can still appear in a reverse proxy's access log. That is accepted". `adr-0021-mcp-connections-oauth-pkce` exists and has no mention of the handle or an access log. Fix as AR-08 |
| AR-11 | TRUE | holds it | TRUE | DESIGN "Connections die with the owner's authority, and with recovery"; `adr-0007` Consequences. Fix: drop "(when written)" |
| AR-12 | TRUE | none yet | TRUE | DESIGN "Guest Submission (Optional, Off by Default)", two paragraphs each ending "Recorded rather than claimed closed." The row merges them correctly |
| AR-13 | TRUE | does not hold it | IMPRECISE | DESIGN "The bus": "Delivery is therefore 'at least once'… a duplicate mail is accepted." `adr-0025-consumer-is-a-channel-row` exists and says nothing about at-least-once or duplicates; neither does `adr-0024-one-event-transactional-outbox`, the nearer subject. The note's own second open question lists AR-13 among rows with **no** ADR, which contradicts the row. Fix: "none yet", or add the consequence to ADR-0024 and link that |
| AR-14 | TRUE | none yet | TRUE | DESIGN "Notifications (v1)": "about 0.4 s of worker CPU per megabyte… about three times that on a slower server, per attempt; that is accepted (#389)". The source says "on an Apple M4"; the row drops the reference machine. Add it |
| AR-15 | TRUE | none yet | TRUE | DESIGN "5. How each consumer matches": "That is accepted." |
| AR-16 | TRUE | none yet | TRUE | same section: "names are written by administrators, and this is accepted" |
| AR-17 | TRUE | none yet | TRUE | DESIGN "User Management (Admin)": "**The residual race, stated plainly:**…"; the test is `backend/internal/database/userstore/admin_create_replaces_deleted_test.go#TestUsersEmail_TwoRowsCannotHoldTheSameAddress`. Give the path |
| AR-18 | TRUE | holds it | TRUE | DESIGN "Routes: one table of who may call what": "That runtime default stays (inverting it would touch every route group)"; `adr-0017` Decision. Drop "(when written)" |
| AR-19 | TRUE | does not hold it | IMPRECISE | DESIGN "MCP Interface": "harmless only because the response is opaque to that page. A DNS-rebound page holds no credential". `adr-0018-one-request-policy` exists and does not mention the stream `GET`, no-cors or `/mcp/sse`. Fix as AR-08. The pinning note "(the cross-origin case only)" is accurate |
| AR-20 | TRUE | none yet | TRUE | DESIGN "Credential Scopes": "is not a hole this rule closes"; `domain/user/service.go#canAdoptByEmail` |
| AR-21 | TRUE | none yet | TRUE | DESIGN "OIDC (Optional, Off by Default)": "The check is made at sign-in only: sessions already issued when the setting is turned on are not revoked, which is the same for passwords." |
| AR-22 | TRUE | none yet | TRUE | `backend/internal/middleware/auth.go#BearerAuth` comment: "One that names none predates the claim and is accepted until it expires (owner decision D16)"; `domain/auth/oauth.go#accessTokenTTL` = 1 h |

## Other claims

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| Warning callout: "each row gets an ADR link when its ADR is written" and six rows marked "(when written)" | IMPRECISE (stale) | `95-decisions/` holds `adr-0005` to `adr-0028` at this commit; ADR-0007, 0009, 0017, 0018, 0021 and 0025 are written (status draft) | Remove "(when written)" and re-check each link against the ADR's text, as above |
| Configuration line (AR-03, AR-04, AR-07, AR-21) | TRUE | the settings and `JWT_SECRET` named are the ones the rows turn on | none |
| Open question 1: DESIGN has no heading "Accepted risk", "Known gaps" or "Decisions you may want to overrule" | TRUE | no such heading or phrase in `docs/DESIGN.md` | none |
| Open question 2: rows with no ADR | TRUE, with the AR-13 contradiction above | | align with the row |

## Gaps and omissions

1. The note's own admission rule ("The source must say the risk is accepted, or 'remains accepted', or 'recorded rather than claimed closed'") is stricter than its rows: AR-01, AR-02, AR-03, AR-04, AR-20, AR-21 and AR-22 rest on "on purpose", "deliberately not", "That is a gap" or an owner decision, not on the word "accepted". The Spec paragraph already allows "is deliberately not done"; make rule 1 under "How to add a row" say the same.
2. Accepted risks in the sources that have no row. I found two while tracing other notes; E3 should add them or rule them out:
   - `GET /api/v1/site` discloses whether guest uploads are on and the effective limit, which the guest routes hide: "Accepted (low sensitivity…)" in the comment on `backend/internal/server/server.go#Server.handleGetSiteConfig`.
   - DESIGN "Fresh proof for actions that make credentials (C-02)" and the pending-window rules were not harvested; nor were the four reputation and attachment sections the note itself lists as unread.
3. "Pinned by" for AR-05 names `TestCheckIP_RefusesTheC15Ranges`, which pins the ranges that are refused, not the gap. That is the right nearest test; say "nearest test" as AR-19 does.

## Diagram check

No diagram.

## Required fixes

1. AR-08, AR-10, AR-13, AR-19: the linked ADR does not record the risk. Add the consequence to the ADR, or write "none yet".
2. AR-11, AR-18 (and the four above): delete "(when written)".
3. Reconcile AR-13 with the second open question.
4. AR-14: add "on an Apple M4". AR-17: give the test's path.
5. Align "How to add a row" rule 1 with the Spec paragraph.

## What I could not check

- Whether the register is complete. I verified the rows that exist and found the two candidates above by chance; a full harvest of DESIGN.md's "accepted" passages was not done.
- Issue numbers (#454, #389, #358, #300) against GitHub; they were checked only against DESIGN.md's text.
