---
title: "Review: pkg-auth"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-auth

Accuracy review of [[pkg-auth]] at the pinned sha. Reviewer: Fable. No database-backed Go test was run; test bodies were read. Imports and importers were measured with `go list` and a grep of the import path in non-test files. Zero tolerance applies to its security claims.

## Verdict

**FAIL.** 18 claims checked: 2 wrong, 4 imprecise, 0 unverifiable.

The constants and the second-step table are right, but 5 of 18 sampled claims are wrong or imprecise (28%), above the 10% limit. Two are plain errors: a store that does not implement anything of this package, and a source file listed as a test.

## Claims

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | Imports: uuid, `domain/user`, and the five protocol libraries (Imports) | TRUE | `go list`. | none |
| 2 | Code window 5 minutes, enrol window 15 minutes (rule 7) | TRUE | `MFACodeWindow`, `MFAEnrolWindow` in `session.go`. | none |
| 3 | SSO proof at most 5 minutes old and one minute ahead (rule 5) | TRUE | `SSOFresh`, `SSOFreshProofWindow`, `ProofClockSkew`. | none |
| 4 | No authentication time gives a zero time; a future time becomes now (rule 6) | TRUE | `SSOProvedAt`. | none |
| 5 | 25 keys per account (rule 11) | TRUE | `MaxKeysPerAccount = 25`. | none |
| 6 | SHA-256 token hash, 32 random bytes (rule 12) | TRUE | `HashToken`, `GenerateToken` in `apikey.go`. | none |
| 7 | Metadata cap 256 KiB; handover five minutes (rules 17, 18) | TRUE | `256 << 10`; `5 * time.Minute`. | none |
| 8 | Session secret shorter than 32 is refused, compared in bytes (rule 9, edge 1 callout) | TRUE | `len(secret) < sessionKeyLen`. | none |
| 9 | No MFA toggle, or SSO without the passkey policy, owes nothing (rule 1) | TRUE | `SecondStep`: `f.SSO` and `!f.MFAOn` return `Owed{}` once the policy branch is passed. | none |
| 10 | Under the passkey policy TOTP proves a factor but never passes (rule 2) | TRUE | `passkeyRequiredStep` sets `PasskeyEnrol` with `TOTP`. An SSO sign-in of passkey grade owes nothing; the note does not say so. | Add the passkey-grade SSO exit. |
| 11 | "When TOTP and a passkey both exist, the second step asks for TOTP first." (rule 3) | IMPRECISE | True only when the passkey policy does not apply. Under the policy `passkeyRequiredStep` tests `Passkeys > 0` first and asks for the passkey. | See fixes. |
| 12 | A passkey-only account is stranded when passkeys cannot be checked (rule 4) | TRUE | `o.Stranded = !f.PasskeysUsable`, in the branch without the policy. The open question on the policy branch is real. | none |
| 13 | "A SAML handover whose metadata is invalid XML is refused." (edge 2) | IMPRECISE | The cited test builds the middleware with pasted metadata `hello` and expects `ErrIdPMetadataInvalid`. No handover is involved. | See fixes. |
| 14 | "`authstore/`, `sessionstore/` and `userstore` implement the stores" (Who calls it) | WRONG | `userstore` does not import `domain/auth` at all. `authstore` implements `APIKeyStore` and `OAuthClientStore`; `database.SecretStore` (`internal/database/secretstore.go`) is the `SecretStore`; `sessionstore` only uses `SessionData`. | See fixes. |
| 15 | `cmd/server/jwtsecret.go` and `main.go` import it (Who calls it) | TRUE | grep. | none |
| 16 | `registration`, `connection` and `passwordreset` import it (Who calls it) | IMPRECISE | True, but `admin`, `capability` and `ticket` (`filter.go`, `guesttoken.go`) import it as well, and the sentence reads as the list of domain importers. | See fixes. |
| 17 | "`session_test.go`: the freshness, proof, pending and deadline rules" (Tests) | IMPRECISE | `session_test.go` holds `TestSessionData_PendingExpired` and `TestPendingDeadline`. Freshness and proof are in `provedat_test.go`, which the list does not name. | See fixes. |
| 18 | "`saml_authninstant.go`" in the list of SAML test files (Tests) | WRONG | It is a source file. No `saml_authninstant_test.go` exists. | See fixes. |

## Gaps

- The Tests list omits `provedat_test.go`, `oauth_json_test.go` and `oauth_secret_version_test.go`.
- Who calls it names eight server files "and others". Sixteen server files import the package, plus `server/notify/webhook.go`.
- The session cookie name (`ghd_session`) and the step-up window (`RecentAuthWindow`, 15 minutes) are used by other notes and are not stated here.

## Diagram check

No diagram in the note.

## Required fixes

1. Old text:

   ````text
   When TOTP and a passkey both exist, the second step asks for TOTP first.
   ````

   New text:

   ````text
   When TOTP and a passkey both exist and the passkey policy does not apply, the second step asks for TOTP first. Under the passkey policy it asks for the passkey (`passkeyRequiredStep`).
   ````

2. Old text:

   ````text
   A SAML handover whose metadata is invalid XML is refused.
   ````

   New text:

   ````text
   `NewSAMLMiddleware` refuses pasted identity-provider metadata that is not valid XML, with `ErrIdPMetadataInvalid`.
   ````

3. Old text:

   ````text
   `backend/internal/database/authstore/`, `sessionstore/` and `userstore` implement the stores.
   ````

   New text:

   ````text
   `backend/internal/database/authstore/` implements `APIKeyStore` and `OAuthClientStore`, and `backend/internal/database/secretstore.go` implements `SecretStore`. `sessionstore/` stores `SessionData`. `userstore` does not import this package.
   ````

4. Old text:

   ````text
   `backend/internal/domain/registration/service.go` and the `connection` and `passwordreset` packages import it.
   ````

   New text:

   ````text
   The domain packages `admin`, `capability`, `connection`, `passwordreset`, `registration` and `ticket` import it.
   ````

5. Old text:

   ````text
   `backend/internal/domain/auth/session_test.go`: the freshness, proof, pending and deadline rules.
   ````

   New text:

   ````text
   `backend/internal/domain/auth/session_test.go`: the pending and deadline rules. `provedat_test.go`: the freshness and proof rules.
   ````

6. Old text:

   ````text
   `saml_cert_expiry_test.go`, `saml_authninstant.go`: the SAML checks.
   ````

   New text:

   ````text
   `saml_cert_expiry_test.go`: the SAML checks.
   ````

## Not checked

- The SAML and OIDC protocol rules were not sampled beyond the constants.
- No Go test was run.
