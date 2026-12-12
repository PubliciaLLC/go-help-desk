---
title: Package auth
type: package
area: code-map
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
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
- Departures: the protocol libraries `github.com/crewjam/saml`, `github.com/crewjam/saml/samlsp`, `github.com/coreos/go-oidc/v3/oidc`, `golang.org/x/oauth2`, `github.com/golang-jwt/jwt/v5`, and `net/http` (for the SAML middleware, the SAML metadata fetch and the OIDC discovery fetch, which caps each body). `secondstep.go` and `ssofactor.go` import nothing but the standard library.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`. The stores are `SecretStore`, `APIKeyStore` and `OAuthClientStore` interfaces here.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `SignInFacts` | type | Everything that decides what a sign-in still owes: the role's enforcement, the passkey policy and its availability, the account's factors, and the provider's assertions (src: backend/internal/domain/auth/secondstep.go#SignInFacts) |
| `Owed`, `Owed.Passed` | type, method | What a sign-in must still do: enter a TOTP code, use a passkey, enrol TOTP, enrol a passkey, or is stranded. `Owed.Passed` reports that nothing is owed, so the session is fully signed in (src: backend/internal/domain/auth/secondstep.go#Owed) (src: backend/internal/domain/auth/secondstep.go#Owed.Passed) |
| `SecondStep` | func | The one table behind password sign-in, signup verification, SAML and OIDC (src: backend/internal/domain/auth/secondstep.go#SecondStep) |
| `SSOProvedAt`, `SSOFresh`, `SSOFreshProofWindow`, `ProofClockSkew`, `RecentAuthWindow` | func, const | When a provider's sign-in counts as proof, and how fresh it must be: 5 minutes old at most, 1 minute ahead at most. `RecentAuthWindow` is 15 minutes (src: backend/internal/domain/auth/session.go#SSOFresh) (src: backend/internal/domain/auth/session.go#RecentAuthWindow) |
| `SessionData`, `SessionName`, `SessionDataKey` | type, const | The session payload and its cookie name (src: backend/internal/domain/auth/session.go#SessionData) |
| `PendingDeadline`, `MFACodeWindow`, `MFAEnrolWindow`, `PreLoginWindow` | func, const | The deadline for a half-signed-in session: 5 minutes to enter a code, 15 minutes to enrol. `PreLoginWindow` is 10 minutes (src: backend/internal/domain/auth/session.go#PendingDeadline) (src: backend/internal/domain/auth/session.go#PreLoginWindow) |
| `SessionData.PendingExpired` | method | Whether a half-signed-in session is past its deadline (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) |
| `DeriveSessionKeys`, `SecureCookies`, `ErrSessionSecretTooShort` | func, var | The session's hash and block keys from the secret, and the cookie's Secure attribute (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) |
| `APIKey`, `APIKey.Expired`, `APIKeyWithOwner`, `HashToken`, `GenerateToken`, `MaxKeysPerAccount` | type, method, func, const | API key records, the expiry test, the token hash and generator, and the limit of 25 keys per account (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) |
| `APIKeyStore`, `OAuthClientStore`, `SecretStore` | interface | The three ports the stores implement. `APIKeyStore` has `Create`, `GetByHash`, `UpdateLastUsed`, `Delete`, `DeleteForUser` and `ListByUser`. `SecretStore` has `InsertIfAbsent` and `Get` (src: backend/internal/domain/auth/apikey.go#APIKeyStore) (src: backend/internal/domain/auth/oauth.go#OAuthClientStore) (src: backend/internal/domain/auth/jwtsecret.go#SecretStore) |
| `ErrNotFound`, `ErrTooManyKeys`, `ErrRequesterCannotOwnKey` | var | The key refusals the handlers map (src: backend/internal/domain/auth/apikey.go#ErrTooManyKeys) |
| `Scope`, `Action`, `All`, `ParseScope`, `ValidateScopes`, `Allows`, `ScopesForRole`, `KeyCeiling`, `WithinRole`, `Resource…` and `Action…` constants | type, func, const | The scope type, the offered list, its parser and validator, the test a granted set must pass, the scopes a role may hold, and the role's ceiling. The constants name each resource (`ResourceTickets` = `tickets`, `ResourceCannedResponses` = `canned_responses`, and so on) and each action (`ActionRead`, `ActionWrite`). `WithinRole` refuses a scope outside what the role is offered (src: backend/internal/domain/auth/scope.go#ParseScope) (src: backend/internal/domain/auth/scope.go#All) (src: backend/internal/domain/auth/scope.go#WithinRole) (src: backend/internal/domain/auth/scope.go#KeyCeiling) |
| `ResolveJWTSecret` | func | Uses the environment's JWT secret, or generates one once and stores it (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) |
| `OAuthClient`, `ClientGroup`, `Claims`, `IssueAccessToken`, `VerifyAccessToken`, `SecretVersion` | type, func | An OAuth client row, the access token's claims, and the issue and verify pair. The token is an HS256 JWT valid for one hour, carrying the client id (`cid`), the scopes and `sv`, the first 16 characters of the client's secret hash, so rotating the secret ends its tokens (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (src: backend/internal/domain/auth/oauth.go#SecretVersion) |
| `OIDCConfig`, `OIDCProvider`, `NewOIDCProvider`, `AuthRequest`, `OIDCProvider.AuthorizationURL`, `OIDCProvider.AuthorizationURLForReauth`, `OIDCProvider.Exchange`, `OIDCProvider.VerifyIDToken`, `OIDCClaims`, `OIDCClaims.AuthenticatedAt`, `ErrNonceMismatch` | type, func, var | The OIDC configuration, the provider built by discovery, the authorisation request (state, a fresh nonce and an S256 PKCE verifier; the re-authentication form adds `prompt=login` and `max_age=0`), the code exchange and the token checks. The scopes asked for are `openid`, `profile` and `email` (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.AuthorizationURLForReauth) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.VerifyIDToken) |
| `SAMLConfig`, `NewSAMLMiddleware`, `HandoverCodec`, `NewHandoverCodec`, `SAMLHandoverMaxAge` | type, func, const | The SAML configuration (`BaseURL`, `MetadataURL`, `MetadataXML`, the certificate and key, `HTTPSOnly`, `HTTPClient`), the middleware, the handover codec (which adds a random `jti` to each mint) and its five-minute limit (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (src: backend/internal/domain/auth/saml.go#SAMLHandoverMaxAge) (src: backend/internal/domain/auth/saml.go#HandoverCodec.New) |
| `ParseIdPMetadataXML`, `MaxIdPMetadataXMLBytes`, `IdPSigningCertExpiry`, `AddedSigningCerts` | func, const | Identity-provider metadata parsing, with a 256 KiB cap, and the certificate checks (src: backend/internal/domain/auth/saml_metadata.go#ParseIdPMetadataXML) |
| `GenerateSPCertificate`, `SPCertificateInfo`, `SPCert` | func, type | The SAML service-provider certificate, its reader and the `SPCert` summary that the reader returns (src: backend/internal/domain/auth/saml_spcert.go#GenerateSPCertificate) (src: backend/internal/domain/auth/saml_spcert.go#SPCertificateInfo) (src: backend/internal/domain/auth/saml_spcert.go#SPCert) |
| `ErrIdPMetadataTooLarge`, `CertSummary` | var, type | The refusal of identity-provider metadata XML over 256 KiB, and the summary of a signing certificate read from metadata (src: backend/internal/domain/auth/saml_metadata.go#ErrIdPMetadataTooLarge) (src: backend/internal/domain/auth/saml_metadata.go#CertSummary) |
| `SAMLAssertedMFA`, `SAMLAssertedPasskey`, `OIDCClaims.AssertedMFA`, `OIDCClaims.AssertedPasskey`, `SAMLAuthnInstant` | func | Whether a provider says MFA or a passkey ran. SAML reads the Microsoft `authnmethodsreferences` attribute (`multipleauthn` for MFA, plus `fido` or `hwk` for a passkey). OIDC reads `amr` (`mfa`; `fido` or `hwk` for a passkey). `SAMLAuthnInstant` reads back the assertion's authn instant that the handover codec stored (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedMFA) (src: backend/internal/domain/auth/ssofactor.go#SAMLAssertedPasskey) (src: backend/internal/domain/auth/saml_authninstant.go#SAMLAuthnInstant) |
| `SessionData.ProvedWith`, `SessionData.CleanupOnly`, `AccountFactors`, `TOTPFingerprint` | field, type, func | The factor the session last proved, the restricted flag computed at load, what the account holds now, and the TOTP fingerprint a `totp:` proof carries (src: backend/internal/domain/auth/session.go#SessionData.ProvedWith) (src: backend/internal/domain/auth/session.go#TOTPFingerprint) |
| `Restricted`, `ProofLost`, `ProvesFactor` | func | Whether a signed-in session is confined to the cleanup screen, whether its proof names a factor the account no longer holds, and whether its proof names one it still holds (src: backend/internal/domain/auth/session.go#Restricted) |
| `Subset`, `DecodeClaims` | removed | Both no longer exist (#738). `Subset` (a machine credential may mint only within its own scopes) had no caller outside its package; `DecodeClaims` read an ID token's claims into `OIDCClaims`. |
| `SessionData.OwingEnrolment`, `SessionData.OwingPasskeyAfterCode` | method | The session a caller is left with when its own write removes the last factor, or a correct code leaves a passkey owed (src: backend/internal/domain/auth/session.go#SessionData.OwingEnrolment) |

## Rules

1. A sign-in owes nothing when the passkey policy does not apply and either the sign-in came through an identity provider, or the account holds no second factor and the role does not require one. An account that holds a factor is asked for it whatever the instance setting says. A provider's sign-in counts as having passed MFA. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
2. When the passkey policy applies, TOTP proves a factor but never passes MFA. The account must end with a passkey, and a passkey registration needs a proved factor when the account holds one. A single-sign-on sign-in whose provider asserts a passkey (`SSOPasskeyGrade`) owes nothing under the policy. (src: backend/internal/domain/auth/secondstep.go#passkeyRequiredStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestOwed_PasskeyHeld)
3. When TOTP and a passkey both exist and the passkey policy does not apply, the second step asks for TOTP first. Under the passkey policy it asks for the passkey (`passkeyRequiredStep`). (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
4. An account whose only second factor is a passkey, while passkeys cannot be checked on this server, is stranded. The sign-in is refused rather than let in on the password alone. (src: backend/internal/domain/auth/secondstep.go#SecondStep) (test: backend/internal/domain/auth/secondstep_test.go#TestSecondStep)
5. An SSO proof is fresh when its time is at most 5 minutes old and at most one minute ahead of the server's clock. (src: backend/internal/domain/auth/session.go#SSOFresh) (test: backend/internal/domain/auth/provedat_test.go#TestSSOFresh)
6. A provider that gives no authentication time gives a zero time, not the current time, so a silent sign-in is not a fresh proof. A time ahead of now is set to now. (src: backend/internal/domain/auth/session.go#SSOProvedAt) (test: backend/internal/domain/auth/provedat_test.go#TestSSOProvedAt)
7. A half-signed-in session has 15 minutes to enrol a factor and 5 minutes to enter a code. A pre-login window constant of 10 minutes also exists. (src: backend/internal/domain/auth/session.go#PendingDeadline) (test: backend/internal/domain/auth/session_test.go#TestPendingDeadline)
8. A half-signed-in session with no deadline is treated as expired. A session that has passed MFA, or has no user, is never pending, so it is never expired by this rule. (src: backend/internal/domain/auth/session.go#SessionData.PendingExpired) (test: backend/internal/domain/auth/session_test.go#TestSessionData_PendingExpired)
9. The session keys come from a secret of at least 32 characters. A shorter secret is refused with `ErrSessionSecretTooShort`. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
10. The session cookie is Secure only when the base URL begins with `https://`. (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies)
11. An account holds at most 25 API keys. A refusal names the limit. (src: backend/internal/domain/auth/apikey.go#MaxKeysPerAccount) (test: backend/internal/domain/auth/keyceiling_test.go#TestKeyInsertRefusals_AreToldApartThroughWrapping)
12. A token is hashed with SHA-256 for storage. `GenerateToken` draws 32 random bytes. (src: backend/internal/domain/auth/apikey.go#HashToken) (src: backend/internal/domain/auth/apikey.go#GenerateToken) (No test pins the token length or the hash form directly in this package.)
13. `ParseScope` refuses an unknown scope, so a typo fails at credential creation. (src: backend/internal/domain/auth/scope.go#ParseScope) (test: backend/internal/domain/auth/scope_test.go#TestParseScope)
14. The scopes a role may hold are its key ceiling. `KeyCeiling` returns the role's offered scopes as strings: an administrator is offered all 22 (13 `read` scopes and 9 `write` scopes), a staff member four (`tickets:read`, `tickets:write`, `groups:read`, `requester_search:read`), and any other role none. `WithinRole` refuses a scope outside that set. (src: backend/internal/domain/auth/scope.go#KeyCeiling) (src: backend/internal/domain/auth/scope.go#ScopesForRole) (src: backend/internal/domain/auth/scope.go#WithinRole) (test: backend/internal/domain/auth/keyceiling_test.go#TestKeyCeiling_IsScopesForRoleAsStrings)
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
26. A `write` scope on a resource also allows its `read`, and a granted scope that does not parse is skipped, not an error. (src: backend/internal/domain/auth/scope.go#Allows) (test: backend/internal/domain/auth/scope_test.go#TestAllows)
27. `ParseScope` accepts `users:write` and `settings:write` although `All` does not offer them, so a stored key or a script that names them keeps working. `audit` and `requester_search` have no `write` scope. (src: backend/internal/domain/auth/scope.go#ParseScope) (src: backend/internal/domain/auth/scope.go#All) (test: backend/internal/domain/auth/scope_test.go#TestUsersWriteIsNotOfferedButStillParses) (test: backend/internal/domain/auth/keyceiling_test.go#TestSettingsWrite_IsAcceptedButNotOffered)
28. An OAuth access token is an HS256 JWT valid for one hour. `VerifyAccessToken` refuses any other signing method, and the `sv` claim carries the first 16 characters of the client's secret hash, so a rotated secret ends the tokens it signed. (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/domain/auth/oauth_secret_version_test.go#TestAccessToken_CarriesTheSecretVersion) (test: backend/internal/domain/auth/oauth_secret_version_test.go#TestSecretVersion_ShortOrEmptyHashIsEmpty)
29. OIDC discovery and the key set are fetched with a 15-second timeout through one client that refuses a body over 1 MiB; one byte over is an error naming the limit. The token exchange has its own 15-second timeout. (src: backend/internal/domain/auth/oidc.go#NewOIDCProvider) (src: backend/internal/domain/auth/oidc.go#cappedBody) (test: backend/internal/domain/auth/oidc_test.go#TestNewOIDCProvider_RefusesAnOversizeDiscoveryDocument) (test: backend/internal/domain/auth/oidc_test.go#TestVerifyIDToken_RefusesAnOversizeKeySet) (test: backend/internal/domain/auth/oidc_cap_internal_test.go#TestCappedBody_StopsOneByteOverTheLimit) (test: backend/internal/domain/auth/oidc_exchange_timeout_test.go#TestExchange_GivesUpOnAnIdentityProviderThatNeverAnswers)
30. `VerifyIDToken` also refuses an empty nonce. The authorisation request carries a fresh nonce and an S256 PKCE challenge on every call. (src: backend/internal/domain/auth/oidc.go#OIDCProvider.VerifyIDToken) (test: backend/internal/domain/auth/oidc_test.go#TestAuthorizationURL_SendsNonceAndPKCE) (test: backend/internal/domain/auth/oidc_test.go#TestAuthorizationURL_IsUniquePerCall)
31. The SAML metadata fetch has a 15-second timeout and a 4 MiB body cap. An https metadata URL never follows a redirect to http, at any load (a save, the refresh or start-up), and the refusal names the URL's host. A stored http URL keeps the default redirect policy. With `HTTPSOnly` set (the unattended refresh) an http URL is refused before any request is made. (src: backend/internal/domain/auth/saml.go#fetchIdPMetadata) (test: backend/internal/domain/auth/saml_https_only_test.go#TestNewSAMLMiddleware_HTTPSOnly) (test: backend/internal/domain/auth/saml_metadata_cap_test.go#TestNewSAMLMiddleware_MetadataOver4MiBIsRefused) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
32. Fetched IdP metadata gets the same signing-certificate check that pasted XML gets, and a failure is `ErrIdPMetadataInvalid`. (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (test: backend/internal/domain/auth/saml_https_only_test.go#TestNewSAMLMiddleware_FetchedMetadataWithAnUnreadableCertificateIsRefused)
33. The SAML name-ID format asked for is persistent. When the provider answers with `InvalidNameIDPolicy`, the callback redirects to `/login?error=saml_nameid_format`. The request-tracking cookie is `SameSite=None` over https and unset over http, and the handover cookie is `SameSite=Lax`. (src: backend/internal/domain/auth/saml.go#onACSError) (src: backend/internal/domain/auth/saml.go#NewSAMLMiddleware) (test: backend/internal/domain/auth/saml_nameid_test.go#TestACSError_NameIDPolicyRefusalRedirectsToTheLoginPage) (test: backend/internal/domain/auth/saml_test.go#TestNewSAMLMiddleware_TrackingCookieIsSameSiteNoneOverHTTPS) (test: backend/internal/domain/auth/saml_test.go#TestNewSAMLMiddleware_HandoverCookieIsSameSiteLax)
34. `GenerateSPCertificate` makes a self-signed RSA 2048 certificate with a 128-bit random serial, SHA-256 signature and a ten-year life; an empty host falls back to a fixed common name. (src: backend/internal/domain/auth/saml_spcert.go#GenerateSPCertificate) (test: backend/internal/domain/auth/saml_spcert_test.go#TestGenerateSPCertificate_Certificate) (test: backend/internal/domain/auth/saml_spcert_test.go#TestGenerateSPCertificate_SerialsAndKeysAreUnique)

## Edge cases

1. A session secret of 31 characters is refused. (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
2. `NewSAMLMiddleware` refuses pasted identity-provider metadata that is not valid XML, with `ErrIdPMetadataInvalid`. (test: backend/internal/domain/auth/saml_test.go#TestNewSAMLMiddleware_RefusesInvalidMetadataXML)
3. An API key whose expiry has passed is expired. (test: backend/internal/domain/auth/apikey_expired_test.go#TestAPIKey_Expired)
4. An OIDC `auth_time` that is absent, not a number, zero, negative or absurdly large reads as no authentication time, and an `amr` claim that is one string reads as a list of one. (test: backend/internal/domain/auth/provedat_test.go#TestOIDCClaims_AuthenticatedAt) (test: backend/internal/domain/auth/oidc_amr_test.go#TestOIDCClaims_AMRDecodesFromStringOrArray)

> [!question] Edge 1 states 31 characters. The code compares the byte length, not characters, against 32 (`len(secret)`). Confirm which the rebuild must match and state it in the test.

## Who calls it

- `backend/internal/server/` (`handler_auth.go`, `handler_oidc.go`, `handler_admin_sso.go`, `handler_me_sessions.go`, `handler_passkeys.go`, `handler_me_apikeys.go`, `handler_oauth_token.go`, `routes.go` and others): the sign-in, SSO, key and session handlers.
- `backend/internal/middleware/auth.go` and `reauth.go` read session and key values.
- `backend/internal/database/authstore/` implements `APIKeyStore` and `OAuthClientStore`, and `backend/internal/database/secretstore.go` implements `SecretStore`. `sessionstore/sessionstore.go` stores `SessionData`. `userstore` imports this package: `TOTPFingerprint` in `userstore/totp_seal.go` and `userstore.go`, and `ProofLost`, `Restricted`, `ProvesFactor`, `AccountFactors`, `SessionData` and `TOTPFingerprint` in `factor_change.go`, and `authstore/authstore.go` imports it (the store that implements `APIKeyStore` and `OAuthClientStore`).
- `backend/cmd/server/jwtsecret.go` and `main.go` import the package. `jwtsecret.go` is where `ResolveJWTSecret` is reached from `run`.
- `backend/internal/mcp/server.go` and `envelope.go` read scopes.
- The domain packages `admin`, `capability` (`tools.go`), `connection` (`rules.go`), `passwordreset`, `registration` and `ticket` import it (`ticket` in `cc_link.go`, `filter.go` and `guesttoken.go`).
- `backend/internal/server/server.go` builds the OIDC provider (`NewOIDCProvider`) and the SAML middleware (`NewSAMLMiddleware`) from the stored settings; `handler_oidc.go` and `handler_admin_sso.go` use the claims and the metadata checks. `backend/internal/server/notify/webhook.go` also imports the package.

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
- `backend/internal/domain/auth/oidc_cap_internal_test.go`: the 1 MiB body cap.
- `backend/internal/domain/auth/saml_test.go`, `saml_metadata_test.go`, `saml_metadata_cap_test.go`, `saml_spcert_test.go`, `saml_nameid_test.go`, `saml_https_only_test.go`, `saml_cert_expiry_test.go`: the SAML checks, including the https-only fetch and the redirect-to-http refusal.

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
