---
title: "Review: pkg-auth (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: pkg-auth (recheck)

Second-pass accuracy review of [[pkg-auth]] at the pinned commit, after the fixes for the first review ([[pkg-auth-review]]). Reviewer: Fable. Zero tolerance applies to its security claims.

## Summary verdict

**PASS WITH FIXES.** No WRONG claim. All six first-round fixes are applied and are true in the code. One security rule is IMPRECISE (rule 16 leaves out the 32-byte condition); it was in the note before the fixer touched it and the first review did not sample it.

Counts: 24 claims checked, 0 wrong, 1 imprecise, 0 unverifiable.

Method: code read at the worktree HEAD (the pinned commit); `backend/` has no uncommitted change, so `secondstep.go` and the second-step table are the merged code at the pin, not unmerged work. Imports measured with `go list`; importers with a grep of the import path in non-test files. No Go test was run. Files opened: `secondstep.go`, `secondstep_test.go`, `session.go`, `sessionkeys.go`, `apikey.go`, `jwtsecret.go`, `scope.go`, `oidc.go` (`VerifyIDToken`), `keyceiling_test.go`, `cmd/server/jwtsecret.go`, `cmd/server/main.go`, `database/secretstore.go`, `database/authstore/authstore.go`.

## First-round findings

| # | First-round finding | Fixed | Evidence in code |
|---|---|---|---|
| 1 | Rule 3: TOTP first only outside the passkey policy | yes | `SecondStep` tests `HasTOTP` first; `passkeyRequiredStep` tests `Passkeys > 0` first |
| 2 | Edge 2: metadata refused by `NewSAMLMiddleware`, no handover involved | yes | `TestNewSAMLMiddleware_RefusesInvalidMetadataXML` exists in `saml_test.go` |
| 3 | Who calls it: which store implements what; `userstore` does not import the package | yes | importers: `authstore/authstore.go`, `sessionstore/sessionstore.go`; `secretstore.go` has `InsertIfAbsent` and `Get`; `userstore` is not in the list |
| 4 | Who calls it: the six domain importers | yes | grep: `admin`, `capability`, `connection`, `passwordreset`, `registration`, `ticket` (`filter.go`, `guesttoken.go`) |
| 5 | Tests: `session_test.go` and `provedat_test.go` split | yes | `session_test.go` has `TestSessionData_PendingExpired`, `TestPendingDeadline`; `provedat_test.go` has `TestSSOProvedAt`, `TestSSOFresh`, `TestStepUpWindows` |
| 6 | Tests: `saml_authninstant.go` removed from the test list | yes | the list names seven SAML test files, all present |

The fixer also added the passkey-grade SSO exit to rule 2 (first-round claim 10). It is true: `passkeyRequiredStep` returns `Owed{}` when `SSO && SSOPasskeyGrade`.

## Claims (new sample)

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | No MFA toggle, or SSO without the passkey policy, owes nothing (rule 1) | TRUE | `SecondStep`: policy branch first, then `f.SSO`, then `!f.MFAOn` | none |
| 2 | A provider asserting a passkey owes nothing under the policy (rule 2, added text) | TRUE | `passkeyRequiredStep` first statement | none |
| 3 | A passkey registration needs a proved factor when the account holds one (rule 2) | TRUE | `o.TOTP = !(f.SSO && f.SSOFactorProved)` with `PasskeyEnrol` | none |
| 4 | Under the policy the passkey is asked first (rule 3, added text) | TRUE | `case f.Passkeys > 0: o.Passkey = true` | none |
| 5 | Passkey-only account while passkeys cannot be checked is stranded (rule 4) | TRUE | `o.Stranded = !f.PasskeysUsable` | none |
| 6 | A half-signed-in session with no deadline is expired (rule 8) | TRUE | `PendingExpired`: `s.PendingUntil.IsZero() \|\| now.After(...)`, only for a session that is not `MFAPassed` and has a user | none |
| 7 | Cookie is Secure only when the base URL begins with `https://` (rule 10) | TRUE | `SecureCookies`; the comparison is trimmed and case-insensitive | none |
| 8 | 25 keys; the refusal names the limit (rule 11) | TRUE | `ErrTooManyKeys` text; `TestKeyInsertRefusals_AreToldApartThroughWrapping` requires the number in the message | none |
| 9 | `ParseScope` refuses an unknown scope (rule 13) | TRUE | unknown resource, bad action and a write on a read-only resource all return an error | none |
| 10 | `KeyCeiling` is `ScopesForRole` as strings (rule 14) | TRUE | `scope.go` | none |
| 11 | "The JWT secret in the environment wins." (rule 16) | IMPRECISE | `ResolveJWTSecret` uses the environment value only when `len(env) >= 32`. A shorter value is ignored and a generated key is used (`TestResolveJWTSecret_ShortEnv`). `cmd/server` also blanks an exact published example before the call. [[pkg-config]] rule 8 states this correctly | see fix 1 |
| 12 | The loser of the race reads the stored value (rule 16) | TRUE | `InsertIfAbsent` then `Get` | none |
| 13 | `VerifyIDToken` refuses a nonce mismatch (rule 19) | TRUE | constant-time compare; an empty expected nonce is refused too | none |
| 14 | An API key whose expiry has passed is expired (edge 3) | TRUE | `!now.Before(*k.ExpiresAt)`: the instant of expiry is already expired | none |
| 15 | Departures list of protocol libraries and `net/http` (Imports) | TRUE | `go list` | none |
| 16 | Only `uuid` and `domain/user` otherwise (Imports) | TRUE | `go list` | none |
| 17 | `authstore` implements `APIKeyStore` and `OAuthClientStore`; `secretstore.go` implements `SecretStore` (Who calls it) | TRUE | read | none |
| 18 | `middleware/auth.go` and `reauth.go`; `mcp/server.go` and `envelope.go` (Who calls it) | TRUE | grep | none |
| 19 | `cmd/server/jwtsecret.go` reaches `ResolveJWTSecret` (Who calls it) | TRUE | `resolveJWTSecret` wraps it; `main.go` calls the wrapper in `run` | none |
| 20 | Eight server files "and others" (Who calls it) | TRUE | 18 files in `internal/server` import it, plus `server/notify/webhook.go` | none |
| 21 | `provedat_test.go` also holds the step-up windows (Tests, added text) | TRUE | `TestStepUpWindows` | none |
| 22 | `oauth_json_test.go`, `oauth_secret_version_test.go` (Tests, added text) | TRUE | `TestOAuthClient_JSONContract`, `TestAccessToken_CarriesTheSecretVersion` | none |
| 23 | Every symbol in the key table exists in the file cited | TRUE | declarations grepped in `scope.go`, `oauth.go`, `oidc.go`, `saml.go`, `saml_metadata.go`, `saml_spcert.go`, `ssofactor.go`, `saml_authninstant.go` | none |
| 24 | The open question on `passkeyRequiredStep` and `PasskeysUsable` is real | TRUE | the function never reads `PasskeysUsable`; the field comment on `PasskeyRequired` says availability is already applied | none |

## Gaps

- `ssofactor_test.go` is listed under "the OIDC checks"; it holds `TestSAMLAssertedMFA` too.
- `RecentAuthWindow` (15 minutes) and `PreLoginWindow` (10 minutes) are in `session.go` and are not stated. The first review listed the first of them.
- `Subset`, `All`, `OIDCProvider.AuthorizationURLForReauth`, `DecodeClaims`, `OIDCClaims.AssertedMFA` and `OIDCClaims.AuthenticatedAt` are exported and not in the key table.

## Diagram check

No diagram in the note.

## Required fixes

1. Rule 16.

   Old text:

   ````text
   The JWT secret in the environment wins. Otherwise the first caller generates and stores one
   ````

   New text:

   ````text
   A JWT secret in the environment of 32 bytes or more wins. A shorter or absent one is ignored: the first caller generates and stores one
   ````

## Not checked

- The SAML and OIDC protocol rules beyond `VerifyIDToken` and the constants.
- No Go test was run.
