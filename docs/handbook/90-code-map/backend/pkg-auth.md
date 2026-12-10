---
title: Package auth
type: package
area: code-map
owner_area: security
status: draft
verified_at: 77ea943e4f5d8972c9df203dafea4d00cc39ee6a
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/**
design_sections:
  - Local Auth (Default)
  - SAML (Optional, Off by Default)
  - OIDC (Optional, Off by Default)
migrations: []
openapi_tags:
  - Authentication
  - Single sign-on
  - Account
aliases: [auth package, authentication package]
---
# Package auth

`backend/internal/domain/auth`

## Responsibility

The package holds the rules that decide how a person or a machine proves who it is. It decides what a sign-in still owes after the password or the identity provider (the second-step table), how fresh a provider's proof is, how a session's pending state and its deadlines work, how API keys and OAuth access tokens are shaped and checked, which scopes exist and what each role may hold, and how the SAML and OIDC protocols are set up and verified. It does not store sessions or keys (the stores do), and it does not write the HTTP responses (the handlers do). Several of its files import the protocol libraries, which is a departure from the layering rule (see [[layering-and-dependencies]], rule 16).

## Imports

- Allowed: the standard library, `github.com/google/uuid`, and `internal/domain/user` (the role type and the account type).
- Departures: the protocol libraries `github.com/crewjam/saml`, `github.com/crewjam/saml/samlsp`, `github.com/coreos/go-oidc/v3/oidc`, `golang.org/x/oauth2`, `github.com/golang-jwt/jwt/v5`, and `net/http` (for the SAML middleware and the OIDC discovery fetch).
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`. The stores are `SecretStore`, `APIKeyStore` and `OAuthClientStore` interfaces here.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `SignInFacts` | type | Everything that decides what a sign-in still owes: the role's enforcement, the passkey policy and its availability, the account's factors, and the provider's assertions (src: backend/internal/domain/auth/secondstep.go#SignInFacts) |
| `Owed` | type | What a sign-in must still do: enter a TOTP code, use a passkey, enrol TOTP, enrol a passkey, or is stranded (src: backend/internal/domain/auth/secondstep.go#Owed) |
| `SecondStep` | func | The one table behind password sign-in, signup verification, SAML and OIDC (src: backend/internal/domain/auth/secondstep.go#SecondStep) |
| `SSOProvedAt`, `SSOFresh`, `SSOFreshProofWindow`, `ProofClockSkew` | func, const | When a provider's sign-in counts as proof, and how fresh it must be (src: backend/internal/domain/auth/session.go#SSOFresh) |
| `SessionData`, `SessionName`, `SessionDataKey` | type, const | The session payload and its cookie name (src: backend/internal/domain/auth/session.go#SessionData) |
| `PendingDeadline`, `MFACodeWindow`, `MFAEnrolWindow` | func, const | The deadline for a half-signed-in session: 5 minutes to enter a code, 15 minutes to enrol (src: backend/internal/domain/auth/session.go#PendingDeadline) |
| `SessionData.PendingExpired` | method | Whether a half-signed-in session is past its deadline (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) |
| `DeriveSessionKeys`, `SecureCookies`, `ErrSessionSecretTooShort` | func, var | The session's hash and block keys from the secret, and the cookie's Secure attribute (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) |
| `APIKey`, `APIKeyWithOwner`, `HashToken`, `GenerateToken`, `MaxKeysPerAccount` | type, func, const | API key records, the token hash and generator, and the limit of 25 keys per account (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) |
| `Scope`, `Action`, `ParseScope`, `ValidateScopes`, `Allows`, `ScopesForRole`, `KeyCeiling`, `WithinRole` | type, func | The scope type, its parser and validator, the test a granted set must pass, the scopes a role may hold, and the role's ceiling (src: backend/internal/domain/auth/scope.go#ParseScope) (src: backend/internal/domain/auth/scope.go#KeyCeiling) |
| `ResolveJWTSecret` | func | Uses the environment's JWT secret, or generates one once and stores it (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) |
| `OAuthClient`, `Claims`, `IssueAccessToken`, `VerifyAccessToken`, `SecretVersion` | type, func | An OAuth client row, the access token's claims, and the issue and verify pair (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) |
| `OIDCConfig`, `OIDCProvider`, `NewOIDCProvider`, `OIDCProvider.AuthorizationURL`, `OIDCProvider.Exchange`, `OIDCProvider.VerifyIDToken`, `OIDCClaims`, `ErrNonceMismatch` | type, func, var | The OIDC configuration, the provider, the request and the token checks (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.VerifyIDToken) |
| `SAMLConfig`, `NewSAMLMiddleware`, `HandoverCodec`, `SAMLHandoverMaxAge` | type, func, const | The SAML configuration, the middleware, the handover codec and its five-minute limit (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/domain/auth/saml.go#SAMLHandoverMaxAge) |
| `ParseIdPMetadataXML`, `MaxIdPMetadataXMLBytes`, `IdPSigningCertExpiry`, `AddedSigningCerts` | func, const | Identity-provider metadata parsing, with a 256 KiB cap, and the certificate checks (src: backend/internal/domain/auth/saml_metadata.go#ParseIdPMetadataXML) |
| `GenerateSPCertificate`, `SPCertificateInfo` | func | The SAML service-provider certificate and its reader (src: backend/internal/domain/auth/saml_spcert.go#GenerateSPCertificate) |
| `SAMLAssertedMFA`, `SAMLAssertedPasskey`, `OIDCClaims.AssertedPasskey`, `SAMLAuthnInstant` | func | Whether a provider says MFA or a passkey ran (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedMFA) |
| `SessionData.ProvedWith`, `SessionData.CleanupOnly`, `AccountFactors`, `TOTPFingerprint` | field, type, func | The factor the session last proved, the restricted flag computed at load, what the account holds now, and the TOTP fingerprint a `totp:` proof carries (src: backend/internal/domain/auth/session.go#SessionData.ProvedWith) (src: backend/internal/domain/auth/session.go#TOTPFingerprint) |
| `Restricted`, `ProofLost`, `ProvesFactor` | func | Whether a signed-in session is confined to the cleanup screen, whether its proof names a factor the account no longer holds, and whether its proof names one it still holds (src: backend/internal/domain/auth/session.go#Restricted) |
| `SessionData.OwingEnrolment`, `SessionData.OwingPasskeyAfterCode` | method | The session a caller is left with when its own write removes the last factor, or a correct code leaves a passkey owed (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) |

## Rules

1. A sign-in owes nothing when the passkey policy does not apply and either the sign-in came through an identity provider, or the account holds no second factor and the role does not require one. An account that holds a factor is asked for it whatever the instance setting says. A provider's sign-in counts as having passed MFA. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
2. When the passkey policy applies, TOTP proves a factor but never passes MFA. The account must end with a passkey, and a passkey registration needs a proved factor when the account holds one. A single-sign-on sign-in whose provider asserts a passkey (`SSOPasskeyGrade`) owes nothing under the policy. (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestOwed_PasskeyHeld)
3. When TOTP and a passkey both exist and the passkey policy does not apply, the second step asks for TOTP first. Under the passkey policy it asks for the passkey (`passkeyRequiredStep`). (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
4. An account whose only second factor is a passkey, while passkeys cannot be checked on this server, is stranded. The sign-in is refused rather than let in on the password alone. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
5. An SSO proof is fresh when its time is at most 5 minutes old and at most one minute ahead of the server's clock. (src: backend/internal/domain/auth/session.go#SSOFresh) (test: backend/internal/domain/auth/provedat_test.go#TestSSOFresh)
6. A provider that gives no authentication time gives a zero time, not the current time, so a silent sign-in is not a fresh proof. A time ahead of now is set to now. (src: backend/internal/domain/auth/session.go#SSOProvedAt) (test: backend/internal/domain/auth/provedat_test.go#TestSSOProvedAt)
7. A half-signed-in session has 15 minutes to enrol a factor and 5 minutes to enter a code. (src: backend/internal/domain/auth/session.go#PendingDeadline) (test: backend/internal/domain/auth/session_test.go#TestPendingDeadline)
8. A half-signed-in session with no deadline is treated as expired. (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) (test: backend/internal/domain/auth/session_test.go#TestSessionData_PendingExpired)
9. The session keys come from a secret of at least 32 characters. A shorter secret is refused with `ErrSessionSecretTooShort`. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
10. The session cookie is Secure only when the base URL begins with `https://`. (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies)
11. An account holds at most 25 API keys. A refusal names the limit. (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) (test: backend/internal/domain/auth/keyceiling_test.go#TestKeyInsertRefusals_AreToldApartThroughWrapping)
12. A token is hashed with SHA-256 for storage. `GenerateToken` draws 32 random bytes. (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/apikey.go#GenerateToken) (No test pins the token length or the hash form directly in this package.)
13. `ParseScope` refuses an unknown scope, so a typo fails at credential creation. (src: backend/internal/domain/auth/scope.go#ParseScope) (test: backend/internal/domain/auth/scope_test.go#TestParseScope)
14. The scopes a role may hold are its key ceiling. `KeyCeiling` returns the role's offered scopes as strings. (src: backend/internal/domain/auth/scope.go#KeyCeiling) (test: backend/internal/domain/auth/keyceiling_test.go#TestKeyCeiling_IsScopesForRoleAsStrings)
15. No wildcard scope exists, and the audit trail has no write scope. (test: backend/internal/domain/auth/scope_test.go#TestNoWildcardScopeExists) (test: backend/internal/domain/auth/scope_test.go#TestAuditHasNoWriteScope)
16. A JWT secret in the environment of 32 bytes or more wins. A shorter or absent one is ignored: the first caller generates and stores one, and a caller that loses the race reads the stored value. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue)
17. The identity-provider metadata XML is capped at 256 KiB. (src: backend/internal/domain/auth/saml_metadata.go#MaxIdPMetadataXMLBytes) (test: backend/internal/domain/auth/saml_metadata_test.go#TestParseIdPMetadataXML_CapIsExact)
18. The SAML handover is valid for five minutes. (src: backend/internal/domain/auth/saml.go#SAMLHandoverMaxAge) (test: backend/internal/domain/auth/saml_test.go#TestNewSAMLMiddleware_HandoverCookieLivesFiveMinutes)
19. `VerifyIDToken` refuses a token whose nonce does not match the request. (src: backend/internal/domain/auth/oidc.go#ErrNonceMismatch) (test: backend/internal/domain/auth/oidc_test.go#TestVerifyIDToken)
20. A signed-in session is restricted to the cleanup screen only when its account holds a second factor and the session passed MFA. An SSO sign-in (`ProvedWith` of `sso`) is never restricted. A session that did not verify a factor is restricted. Any other session is restricted when its proof is lost (rule 21). (src: backend/internal/domain/auth/session.go#Restricted) (test: backend/internal/domain/auth/restricted_test.go#TestRestricted)
21. A proof is lost when the factor it names is no longer held. A `totp:` proof is lost when the account has no TOTP or its fingerprint differs from the current one. A `passkey:` proof is lost when its ID does not parse or is not one of the account's passkeys. A `none` proof and any unrecognised value are lost. An empty `ProvedWith` (a session saved before the field) is not lost, and nor is an `sso` proof. All of this applies only to a session that verified a factor, on an account that holds one; otherwise `ProofLost` is false. The userstore calls `ProofLost` on its own (`liveCaller` in `backend/internal/database/userstore/factor_change.go`), outside `Restricted`, so these preconditions matter there too. (src: backend/internal/domain/auth/session.go#ProofLost) (test: backend/internal/domain/auth/restricted_test.go#TestProofLost)
22. A session proves a factor the account still holds only when it verified a factor and its `ProvedWith` names a registered passkey or the current TOTP fingerprint. A session that did not verify a factor proves none. (src: backend/internal/domain/auth/session.go#ProvesFactor) (test: backend/internal/domain/auth/provesfactor_test.go#TestProvesFactor)
23. The TOTP fingerprint is the first 16 hex characters of the SHA-256 of the plaintext secret. It is stored in `users.mfa_fp`, written in the same statement as the sealed secret, and `GetSession` reads that column (`CASE WHEN u.mfa_enabled THEN u.mfa_fp END`). It does not recompute the value in SQL. A DB test checks that the stored column equals the Go value. (src: backend/internal/domain/auth/session.go#TOTPFingerprint) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/queries/sessions.sql:51) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo) (DB test)
24. When a caller's own write removes the account's last factor, the session clears `MFAPassed` and `FactorVerified`, sets `ProvedWith` to `none`, clears the pending TOTP secret and passkey, and sets `PasskeyOwed` from the caller's choice and clears `PasskeyHeld`. Its pending window is 15 minutes from now, or ends at `ProvedAt` plus `RecentAuthWindow` (15 minutes) if that is sooner. (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) (test: backend/internal/domain/auth/owingenrolment_test.go#TestOwingEnrolment)
25. `OwingPasskeyAfterCode` clears `MFAPassed`, sets `PasskeyOwed`, clears `PasskeyHeld` and the pending passkey, and sets the pending window the same way as rule 24. It leaves `FactorVerified`, `ProvedWith` and `ProvedAt` as they were, so the code stays the proved factor. (src: backend/internal/domain/auth/session.go#SessionData.OwingPasskeyAfterCode) (test: backend/internal/domain/auth/owingpasskeyaftercode_test.go#TestOwingPasskeyAfterCode)

## Edge cases

1. A session secret of 31 characters is refused. (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
2. `NewSAMLMiddleware` refuses pasted identity-provider metadata that is not valid XML, with `ErrIdPMetadataInvalid`. (test: backend/internal/domain/auth/saml_test.go#TestNewSAMLMiddleware_RefusesInvalidMetadataXML)
3. An API key whose expiry has passed is expired. (test: backend/internal/domain/auth/apikey_expired_test.go#TestAPIKey_Expired)

> [!question] Edge 1 states 31 characters. The code compares the byte length, not characters, against 32 (`len(secret)`). Confirm which the rebuild must match and state it in the test.

## Who calls it

- `backend/internal/server/` (`handler_auth.go`, `handler_oidc.go`, `handler_admin_sso.go`, `handler_me_sessions.go`, `handler_passkeys.go`, `handler_me_apikeys.go`, `handler_oauth_token.go`, `routes.go` and others): the sign-in, SSO, key and session handlers.
- `backend/internal/middleware/auth.go` and `reauth.go` read session and key values.
- `backend/internal/database/authstore/` implements `APIKeyStore` and `OAuthClientStore`, and `backend/internal/database/secretstore.go` implements `SecretStore`. `sessionstore/` stores `SessionData`. `userstore` imports this package: `TOTPFingerprint` in `userstore/totp_seal.go` and `userstore.go`, and `ProofLost`, `Restricted`, `ProvesFactor`, `AccountFactors`, `SessionData` and `TOTPFingerprint` in `factor_change.go`, and `authstore/authstore.go` imports it (the store that implements `APIKeyStore` and `OAuthClientStore`).
- `backend/cmd/server/jwtsecret.go` and `main.go` import the package. `jwtsecret.go` is where `ResolveJWTSecret` is reached from `run`.
- `backend/internal/mcp/server.go` and `envelope.go` read scopes.
- The domain packages `admin`, `capability`, `connection`, `passwordreset`, `registration` and `ticket` import it (`ticket` in `filter.go` and `guesttoken.go`).

## Tests

- `backend/internal/domain/auth/secondstep_test.go`: `TestSecondStep` (a table) and `TestOwed_PasskeyHeld`.
- `backend/internal/domain/auth/session_test.go`: the pending and deadline rules.
- `backend/internal/domain/auth/provedat_test.go`: the freshness and proof rules, and the step-up windows.
- `backend/internal/domain/auth/oauth_json_test.go`, `oauth_secret_version_test.go`: the OAuth client JSON shape and the secret version carried in access tokens.
- `backend/internal/domain/auth/sessionkeys_test.go`: key derivation, the length rule, the golden values and the cookie rule.
- `backend/internal/domain/auth/restricted_test.go`: `TestRestricted`, `TestProofLost`, `TestAccountFactorsAny`, `TestTOTPFingerprint`.
- `backend/internal/domain/auth/provesfactor_test.go`: `TestProvesFactor`. `provedwith_test.go`: the `ProvedWith` gob round trip and the old payload decode.
- `backend/internal/domain/auth/owingenrolment_test.go`, `owingpasskeyaftercode_test.go`: the owing windows.
- `backend/internal/domain/auth/totpfingerprint_db_test.go`: `TestTOTPFingerprint_ColumnMatchesGo`: the stored `users.mfa_fp` column equals the Go fingerprint (needs Postgres).
- `backend/internal/domain/auth/apikey_expired_test.go`, `keyceiling_test.go`, `scope_test.go`, `jwtsecret_test.go`: keys, scopes and the JWT secret.
- `backend/internal/domain/auth/oidc_test.go`, `oidc_amr_test.go`, `oidc_exchange_timeout_test.go`, `ssofactor_test.go`: the OIDC checks.
- `backend/internal/domain/auth/saml_test.go`, `saml_metadata_test.go`, `saml_metadata_cap_test.go`, `saml_spcert_test.go`, `saml_nameid_test.go`, `saml_https_only_test.go`, `saml_cert_expiry_test.go`: the SAML checks.

## Chapters it serves

- [[local-auth-and-passwords]], [[mfa-totp]], [[passkeys]] and [[passkey-required-roles]]: the second-step table.
- [[sessions-and-jwt]]: the session payload and the pending state.
- [[saml]], [[oidc]] and [[idp-lockout-guard]]: the single-sign-on flows.
- [[api-keys]] and [[oauth-clients-and-service-users]]: keys and scopes.
- [[adr-0006-sessions-are-server-rows]], [[adr-0007-security-epoch]], [[adr-0008-secrets-stored-as-hashes]] and [[adr-0012-jwt-key-stored-unencrypted]].

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] Rule 23: the doc comment on `TOTPFingerprint` still says the value "must match the SQL in the GetSession query". `GetSession` no longer computes it; it reads `users.mfa_fp`, which the Go code writes. The comment is stale, and the code is what this note states. Fix the comment when the file is next edited.

> [!question] Rule 12: no test pins the 32-byte token length or the SHA-256 hash form in this package. A rebuild should add one.

> [!question] Rule 2 and rule 4: `passkeyRequiredStep` does not read `PasskeysUsable`. The caller folds availability into `PasskeyRequired` (the field comment says so). Confirm that the caller always does, or a stranded account is not refused on this path.
