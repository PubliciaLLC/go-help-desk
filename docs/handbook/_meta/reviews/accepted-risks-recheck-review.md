---
title: "Review: accepted-risks (rows AR-24 to AR-29)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: accepted-risks (rows AR-24 to AR-29)

Accuracy review of the six rows that [[secrets-and-crypto]] added to [[accepted-risks]], at the pinned commit. Reviewer: Fable. Zero-tolerance note: every cell of each row (risk, reason, source, ADR, pinning test) was traced. Rows AR-01 to AR-23 were reviewed in [[accepted-risks-review]] and were not re-read here. The note was not edited.

## Summary verdict

**PASS WITH FIXES.** 20 claims checked (6 rows as risk, reason and source, plus 2 others): 18 true, 0 wrong, 2 imprecise, 0 unverifiable. Each quoted passage is in the DESIGN.md section or the code comment the row names. AR-28 states a risk that holds only for a value of 32 bytes or more and names only one of the two variables it applies to. The second open question was not extended to the new rows.

## Rows

| Id | Risk | Reason and source | Pinned by | Verdict | Evidence and fix |
|---|---|---|---|---|---|
| AR-24 | TRUE | TRUE | TRUE | TRUE | `backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline` returns `false` on a read error or a `time.RFC3339` parse error; its comment reads "Failing open is deliberate: the alternative is locking everyone out over a damaged row"; `backend/internal/domain/user/service.go#Service.resetRequired` returns false on `!ok`. DESIGN "Local Auth (Default)": "No deadline recorded, or one that cannot be read, means no refusal." The test exists in `backend/internal/domain/admin/password_rehash_test.go` |
| AR-25 | TRUE | TRUE | TRUE | TRUE | `resetRequired` ends `return u.Role != RoleAdmin`; `verifyPassword` then calls `rehashIfBelowTarget`. DESIGN, same section: "administrators are who reset everyone else, setup does not reopen, and email may be off. An earlier version exempted only the last active administrator". "Below cost 12" matches `ProductionBcryptCost` |
| AR-26 | TRUE | TRUE | none named | TRUE | DESIGN "OAuth token endpoint (C-09)": "**No failure limit.** Client secrets are 256 random bits compared through SHA-256 ... would let one caller stop every integration's token refresh. The per-actor limit does not apply either: there is no actor yet." `backend/internal/server/handler_oauth_token.go` has no limiter call. The row cites the spec only; add (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) |
| AR-27 | TRUE | TRUE | none named | TRUE | `backend/internal/domain/auth/oauth.go#IssueAccessToken` sets `Subject`, `IssuedAt`, `ExpiresAt` only. DESIGN, same section: "a second service sharing `JWT_SECRET`, which is not a supported topology, and revocation is already the client lookup plus the `sv` claim" |
| AR-28 | IMPRECISE | TRUE | TRUE | IMPRECISE | The start is refused for any `SESSION_SECRET` under 32 bytes (`auth.DeriveSessionKeys`), and two of the four published examples are under 32 (`change-me-in-production`, 23; `dev-jwt-secret-change-me`, 24). The risk exists only for a value of 32 bytes or more. The same acceptance covers a `JWT_SECRET` of 32 bytes or more that looks like a placeholder without being an exact example: it signs and is only flagged (`backend/internal/config/insecure.go#Config.InsecureSecrets`; DESIGN "Authentication Methods": "is used (it is the key), so it is flagged in the admin warnings like `SESSION_SECRET`"). Both quotations in the Reason cell are exact |
| AR-29 | TRUE | TRUE | TRUE | TRUE | `backend/internal/server/notify/webhook.go#WebhookDispatcher.post` sets `X-GHD-Signature` and `X-OHD-Signature` to the body-only HMAC on every signed delivery; its comment calls them "deprecated (body-only, replayable)". DESIGN "Webhooks (C-08, DE-7, C-15)": "a captured delivery verified for ever ... deprecated: removed no earlier than 2.0". `checkWebhookSecret` applies the floor only to a secret being set; `webhooksWithShortSecret` lists stored ones under 16 runes. `TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged` exists |

## Other claims

| Claim | Verdict | Evidence | Fix |
|---|---|---|---|
| "Sources still to harvest": "[[secrets-and-crypto]] (harvested: AR-24 to AR-29; it also explains AR-03 and AR-22)" | TRUE | that note's Security notes name AR-03, AR-22 and AR-24 to AR-29 | none |
| Second open question lists the rows with no ADR as "AR-07 to AR-10, AR-12 to AR-17 and AR-19 to AR-23" | IMPRECISE (stale) | AR-24 to AR-29 all say "none yet" and are not in the list | extend the list to AR-29 |

## Gaps and omissions

1. Accepted behaviours in [[secrets-and-crypto]] with no row: write-only secret settings, TOTP secrets, the SAML private key, the OIDC client secret and webhook signing secrets are stored in clear. DESIGN gives a reason only for the JWT key, and that note asks the question; until the owner answers, no row is right, and the register should say so under "Sources still to harvest".
2. `VerifyAccessToken` accepting HS384 and HS512 is called harmless in [[secrets-and-crypto]]. No source accepts it, so it is rightly not a row.
3. The Configuration section still names only AR-03, AR-04, AR-07 and AR-21. AR-24 and AR-25 depend on `password_rehash_started_at` and `password_rehash_grace_days`; AR-28 on `SESSION_SECRET` and `JWT_SECRET`.

## Diagram check

No diagram.

## Required fixes

1. AR-28, old: "An example or placeholder `SESSION_SECRET` does not stop the server: it is logged at ERROR at start and named in `GET /admin/security-warnings`." New: "A `SESSION_SECRET` of 32 bytes or more that is a published example or looks like a placeholder does not stop the server (a shorter one does): it is logged at ERROR at start and named in `GET /admin/security-warnings`. The same holds for a `JWT_SECRET` of 32 bytes or more that looks like a placeholder without being an exact example: it signs, and is flagged." Add (src: backend/internal/config/insecure.go#Config.InsecureSecrets).
2. Second open question, old: "AR-19 to AR-23". New: "AR-19 to AR-29".
3. AR-26: add the `src:` citation above.
4. Configuration: add the settings and variables of gap 3.

## What I could not check

- Whether a proxy or middleware outside the handler limits `POST /api/v1/auth/oauth/token` (AR-26): I read the handler and the route registration, not every wrapper on the public group.
- No database-backed test was run.
