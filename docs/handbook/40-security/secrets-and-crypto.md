---
title: Secrets and cryptography
type: note
area: security
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/config/config.go
  - backend/internal/config/insecure.go
  - backend/cmd/server/jwtsecret.go
  - backend/cmd/server/unlock.go
  - backend/internal/domain/auth/jwtsecret.go
  - backend/internal/domain/auth/sessionkeys.go
  - backend/internal/domain/auth/oauth.go
  - backend/internal/domain/auth/apikey.go
  - backend/internal/domain/auth/saml.go
  - backend/internal/domain/auth/saml_spcert.go
  - backend/internal/domain/auth/oidc.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/connection/rules.go
  - backend/internal/database/sessionstore/sessionstore.go
  - backend/internal/database/secretstore.go
  - backend/internal/database/migrations/000036_instance_secrets.up.sql
  - backend/internal/middleware/auth.go
  - backend/internal/server/handler_setup.go
  - backend/internal/server/handler_oauth_token.go
  - backend/internal/server/handler_admin_credentials.go
  - backend/internal/server/notify/webhook.go
  - backend/internal/atrest/atrest.go
  - backend/internal/database/atreststore/**
  - backend/internal/domain/audit/audit.go
  - backend/internal/database/dbretry/dbretry.go
  - backend/internal/database/adminstore/adminstore.go
  - backend/internal/database/authstore/authstore.go
  - backend/internal/database/userstore/totp_seal.go
  - backend/internal/domain/user/totp.go
  - backend/cmd/server/secrets.go
  - backend/queries/sessions.sql
  - backend/queries/users.sql
  - backend/internal/database/migrations/000077_totp_last_step.up.sql
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
design_sections:
  - Authentication Methods
  - Local Auth (Default)
  - Forgot password (#451)
  - OAuth token endpoint (C-09)
  - First-run setup and signup links (C-16, C-17)
  - "Settings: one table (C-04, DE-9, C-20)"
  - Webhooks (C-08, DE-7, C-15)
  - SAML (Optional, Off by Default)
  - "Tokens (`POST /oauth/token`)"
migrations: ["000001", "000020", "000036", "000044", "000077", "000078"]
openapi_tags: []
aliases: [secrets, cryptography, key management, bcrypt cost]
---
# Secrets and cryptography

This note lists every secret and key Go Help Desk holds at `verified_at`, and for each
one says how the server makes it (algorithm, length, encoding), where it keeps it (plain,
hashed or encrypted), how it is compared and how it is replaced. It also states the password
hashing parameters, the token and signature algorithms, and where randomness comes from. A
rebuilder reads it to reproduce the formats byte for byte: several of them (the JWT key text,
the session key labels, the API key prefix) decide whether existing tokens, cookies and keys
keep working after a rebuild.

**Spec:** `DESIGN.md`, sections "Authentication Methods", "Local Auth (Default)", "Forgot
password (#451)", "OAuth token endpoint (C-09)", "First-run setup and signup links (C-16,
C-17)", "Settings: one table (C-04, DE-9, C-20)", "Webhooks (C-08, DE-7, C-15)", "SAML
(Optional, Off by Default)" and "Tokens (`POST /oauth/token`)". This note maps the spec to
the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the two environment secrets (`SESSION_SECRET`, `JWT_SECRET`) and the generated JWT key;
the example-secret checks; session ids and the session cookie; API keys, OAuth client
secrets, guest links, reset and signup links, MCP connection secrets; TOTP secrets; passkey
material; the SAML service-provider key and the SAML hand-over records; OIDC state, nonce and
PKCE verifier; webhook signing secrets; the SMTP password; `SETUP_TOKEN`; the write-only
settings and the step-up writer class; the sealing of stored secrets at rest (#729) and its
start check; TOTP replay protection; password hashing; randomness.

Out: who may create or revoke each credential and when it dies with its owner
([[credential-lifecycle]], [[api-keys]], [[oauth-clients-and-service-users]],
[[mcp-connections]]); the fresh-proof window itself ([[fresh-proof-reauth]]); rate limits
([[rate-limits]]); outbound address checks and SMTP TLS in depth ([[ssrf-and-outbound]],
[[notifications-and-email]]); the column-by-column tables ([[data-identity-and-sessions]],
[[data-credentials]], [[data-instance-and-misc]], [[data-notifications]],
[[data-mcp-connections]]).

The MFA rework known as S1 / World B (restricted sessions and the owner's own factor
changes) is in the code. The one thing it adds here is the TOTP fingerprint, which is
stored in `users.mfa_fp` (rule 48); the rules themselves are in [[authn-overview]] and
[[credential-lifecycle]].

## Concepts

- **Secret held in clear**: a value the server must use as itself (to sign, to decrypt, to log in to something else), so it cannot keep only a hash. Examples: the generated JWT key, and the webhook URL (for Slack, Teams and Discord the URL is the credential). The SAML private key, a webhook signing secret and a TOTP secret are also used as themselves, but they are stored sealed at rest (rule 51).
- **Bearer secret stored as a hash**: a value the server only has to recognise, so it keeps the SHA-256 and looks the hash up. See [[adr-0008-secrets-stored-as-hashes]].
- **Write-only secret**: a setting the API accepts and never returns; the settings dump says only `<key>_set`. See [[glossary#Write-only secret]].
- **Step-up**: the settings writer class that needs a session which proved itself in the last 15 minutes. See [[glossary#Step-up]] and [[fresh-proof-reauth]].
- **Secret version (`sv`)**: the first 16 characters of an OAuth client's stored secret hash, carried in its tokens so that rotating the secret refuses older tokens.
- **Example secret**: one of the four values the code treats as an example (`exampleSecrets`, rule 4). The file `docker/.env.example` publishes two of them, and `CONTRIBUTING.md` shows the other two (`dev-session-secret-change-me-32c`, `dev-jwt-secret-change-me`). (src: backend/internal/config/insecure.go#IsExampleSecret)
- **Sealed value**: a stored secret held as an envelope `enc:v1:<key id>:<base64url>`, encrypted under the at-rest key that is derived from `SESSION_SECRET` (rules 49 to 52). The empty string is never sealed.

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `instance_secrets` | the generated JWT key, `name = 'jwt_signing'`, `value` raw bytes | [[data-instance-and-misc#instance_secrets]] |
| `settings` | the five write-only secret settings (stored sealed), the SAML certificate, the scanner address, the rehash clock | [[data-instance-and-misc#settings]], [[settings-keys]] |
| `secret_key_check` | one row: the key id (16 hex characters) of the `SESSION_SECRET` that sealed the stored secrets, and a canary sealed under it (migration 000078) | [[data-instance-and-misc]] |
| `sessions` | `id` (the raw session id), `data` (the gob payload, including staged TOTP secrets and OIDC state) | [[data-identity-and-sessions#sessions]] |
| `users` | `password_hash` (bcrypt), `mfa_secret` (TOTP secret, base32 text, stored sealed), `mfa_fp` (TOTP fingerprint, clear), `totp_last_step` (the time step of the last accepted code, migration 000077) | [[data-identity-and-sessions#users]] |
| `webauthn_credentials` | `public_key` (COSE public key, not a secret), `sign_count` | [[data-identity-and-sessions#webauthn_credentials]] |
| `api_keys` | `hashed_token` (SHA-256 hex) | [[data-credentials#api_keys]] |
| `oauth_clients` | `hashed_secret` (SHA-256 hex), `client_id` (public) | [[data-credentials#oauth_clients]] |
| `guest_access_tokens` | `token_hash` (SHA-256 hex); `cc_id` on a guest copy recipient's link | [[data-instance-and-misc#guest_access_tokens]] |
| `password_reset_tokens` | `token_hash` (SHA-256 hex) | [[data-identity-and-sessions#password_reset_tokens]] |
| `pending_registrations` | `token_hash` (SHA-256 hex); legacy `token` (a UUID stored as sent) | [[data-identity-and-sessions#pending_registrations]] |
| `spent_saml_handovers` | `token_hash` (32 raw SHA-256 bytes) | [[data-identity-and-sessions#spent_saml_handovers]] |
| `oauth_tokens`, `oauth_authorization_requests` | token, code, handle and binding hashes (SHA-256 hex) | [[data-mcp-connections]] |
| `webhook_configs` | `secret` (the signing secret, stored sealed) | [[data-notifications#webhook_configs]] |

### Inventory

One row per secret. "Clear" means the database (or the process) holds the value itself.

| Secret | Made by | Form | Held as | Replaced by |
|---|---|---|---|---|
| `SESSION_SECRET` | the operator | any text of 32 bytes or more | environment only; it also derives the at-rest key (below) | changing the variable: every cookie stops decoding, and the start refuses while a stored secret is sealed under the old value (`rotate-secrets` or `adopt-secrets-key`, rule 56) |
| `JWT_SECRET` | the operator | any text; used only when 32 bytes or more and not an example | environment only | changing the variable |
| Generated JWT key | the server, once | 32 bytes from `crypto/rand`; used as its unpadded standard base64 text | clear, `instance_secrets` | deleting the row (regenerated at next start) |
| At-rest key | the server, from `SESSION_SECRET` | HKDF-SHA256 output of 32 bytes (AES-256-GCM); its key id is 8 bytes, shown as 16 hex characters | never stored; its key id is in `secret_key_check` | changing `SESSION_SECRET` (rule 56) |
| Session id | the server | 32 bytes from `crypto/rand`, unpadded base64url (43 characters) | clear, `sessions.id` | rotated on sign-in and privilege change; deleted on revocation |
| API key | the server | `GHD_` + 64 hex characters (32 random bytes) | SHA-256 hex of the whole key | not rotated; revoke and create another |
| OAuth client secret | the server | 64 hex characters (32 random bytes) | SHA-256 hex | `POST /admin/oauth-clients/{id}/rotate-secret` |
| OAuth client id | the server | first 16 hex characters of a second random 32 bytes | clear (public) | never |
| Client-credentials token | the server | HS256 JWT, one hour | not stored | expires; refused early by client deletion, secret rotation, or a disabled or deleted service user |
| Guest link token (the guest requester's, and each guest copy recipient's) | the server | 64 hex characters | SHA-256 hex | rotated at each send on an open ticket |
| Reset link token | the server | 64 hex characters | SHA-256 hex | a newer link replaces it; single use; 30 minutes |
| Signup link token | the server | 64 hex characters | SHA-256 hex of the lower-cased token | each send replaces it; 24 hours |
| MCP access, refresh tokens | the server | `ghd_at_` / `ghd_rt_` + 32 random bytes, unpadded base64url | SHA-256 hex of the whole string | refresh rotates both |
| MCP code, handle, binding | the server | 32 random bytes, unpadded base64url | SHA-256 hex | single use or short-lived |
| TOTP secret | `pquerna/otp` | 20 random bytes, unpadded base32 | sealed, `users.mfa_secret` (location `users.mfa_secret/<user id>`), with its fingerprint in `users.mfa_fp`; while staged, in `sessions.data` (clear) | re-enrolment, or an administrator's Reset MFA |
| Passkey | the authenticator | COSE public key | clear (not a secret) | registration and removal |
| SAML SP private key | the server or the administrator | generated: RSA 2048, PKCS#8 PEM; pasted: any PEM pair that `tls.X509KeyPair` accepts (otherwise `400 invalid_cert_key`); building the SAML middleware also needs the key to be a `crypto.Signer` | sealed, setting `saml_key_pem` | `regenerate_cert` on `PUT /admin/saml`, or a pasted pair |
| OIDC client secret | the identity provider | as issued | sealed, setting `oidc_client_secret` | `PUT /admin/oidc` |
| Reputation API keys (three settings: `attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key`, `attachment_reputation_polyswarm_key`) | the provider | as issued | sealed, settings | `PATCH /admin/settings` |
| Webhook signing secret | the administrator | at least 16 characters (runes) when set | sealed, `webhook_configs.secret` (an unreadable one pauses the hook) | webhook update |
| `SMTP_PASSWORD` | the operator | as issued | environment only | changing the variable |
| `SETUP_TOKEN` | the operator | at least 16 bytes when set | environment only | changing the variable |
| Unlock password | `unlock` subcommand | 24 characters from a 57-character alphabet | bcrypt hash only | the next password change |

## Rules

### Environment secrets and the JWT key

1. `SESSION_SECRET` is required; the server refuses to start when it is shorter than 32 bytes (`len`, so bytes, although both messages say "SESSION_SECRET must be at least 32 characters"). The first refusal at start is the at-rest key derivation (`secretsKey`, rule 49), which `run` calls after the config and the logger and before the migrations, so a short secret leaves the database as it was; the session key derivation applies the same floor later in `run`. (src: backend/internal/config/config.go#Config.SessionSecret) (src: backend/cmd/server/main.go#secretsKey) (src: backend/internal/atrest/atrest.go#ErrSecretTooShort) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_RejectsShortSecret)
2. The server derives two 32-byte keys from `SESSION_SECRET` with HKDF-SHA256, no salt, info labels `ghd session hmac v1` (the HMAC key) and `ghd session encrypt v1` (the encryption key). Changing a label changes the key and signs everyone out; a golden-value test pins both outputs. (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys) (src: backend/internal/domain/auth/sessionkeys.go#sessionHashKeyLabel) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_GoldenValues) (test: backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys)
3. At start `SESSION_SECRET` is read in three places in `run`: the session key derivation, the at-rest key derivation (rule 49), and the example-secret check. It does not touch the JWT key. The `rotate-secrets` command also reads `SESSION_SECRET_PREVIOUS` (rule 56). (src: backend/cmd/server/main.go#run) (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (spec: DESIGN.md, section "Authentication Methods")
4. A `JWT_SECRET` that equals one of the four example values in `exampleSecrets`, ignoring case and surrounding space, is discarded at start and treated as unset, and the start logs a warning. (src: backend/internal/config/insecure.go#IsExampleSecret) (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns) (spec: DESIGN.md, section "Authentication Methods")
5. A `JWT_SECRET` of 32 bytes or more that is not an example is the signing key, used as its own bytes, and the database is not touched. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins) (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_RealLongValueStillWins)
6. Otherwise the server reads 32 bytes from `crypto/rand`, inserts them into `instance_secrets` under `jwt_signing` with insert-if-absent, reads the stored row back, and uses the unpadded standard base64 text of the stored bytes (43 characters) as the HMAC key. The first insert wins, so replicas that start together share one key. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/queries/instance_secrets.sql:2) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue) (spec: DESIGN.md, section "Authentication Methods")
7. The generated key is stored unencrypted, on purpose. The table allows only the name `jwt_signing` and refuses a value under 32 bytes. Nothing rotates the stored key. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:5) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:6) (spec: DESIGN.md, section "Authentication Methods")
8. At start the server logs at ERROR, and `GET /admin/security-warnings` reports in `insecure_secrets`, the names (never the values) of the secrets that look like placeholders: `SESSION_SECRET` when it is empty, an example, or contains `change-me`, `changeme`, `insecure`, `example` or `placeholder`; `JWT_SECRET` only when it is 32 bytes or more, not an exact example, and matches those markers. The server still starts. (src: backend/internal/config/insecure.go#InsecureSecret) (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/cmd/server/main.go#run) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_NamesNotValues) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ExampleJWTSecretIsDiscardedNotFlagged)

### Sessions

9. A session id is 32 bytes from `crypto/rand`, encoded as unpadded base64url, and is the primary key of its `sessions` row as it is, not hashed. (src: backend/internal/database/sessionstore/sessionstore.go#newSessionID) (src: backend/internal/database/sessionstore/sessionstore.go#sessionIDBytes) (src: backend/internal/database/migrations/000020_sessions.up.sql:16)
10. The `ghd_session` cookie carries only the id, encoded by `gorilla/securecookie` with the two derived keys: encrypted with AES-256 in CTR mode under a random IV, and authenticated with HMAC-SHA256. A cookie that does not decode, names no row, or names an expired row yields a fresh empty session, the same in every case. A row that cannot be read (a database fault) is not a fresh session: `Store.New` returns an error with the empty session, and the caller treats it as a fault, not as a signed-out browser (see [[authn-overview]]). (src: backend/internal/database/sessionstore/sessionstore.go#New) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession) (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_ExpiredRowDoesNotLoad) (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_AReadFaultIsAnError) (test: backend/internal/database/sessionstore/read_fault_test.go#TestNew_ANotFoundRowIsStillAFreshSession)
11. The session payload (`auth.SessionData`) is gob-encoded into `sessions.data` in clear. It holds, among other fields, a staged TOTP secret (`PendingMFASecret`), a staged passkey challenge (`PendingPasskey`), the OIDC `state`, nonce and PKCE verifier, and `ProvedWith`, which names the factor the session last proved: `password`, `sso`, `totp:<fingerprint>` (rule 48), `passkey:<credential row id>`, or `none` once a proof is withdrawn. (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save) (src: backend/internal/domain/auth/session.go#SessionData)
12. The cookie is `HttpOnly`, `SameSite=Lax` and path `/`; the store's default lifetime is 7 days (a half-signed-in session is given less, see [[sessions-and-jwt]]); and it is `Secure` exactly when `BASE_URL` starts with `https://`. The store sets these attributes on every cookie it writes, from its own configuration. (src: backend/cmd/server/main.go#run) (src: backend/internal/domain/auth/sessionkeys.go#SecureCookies) (test: backend/internal/domain/auth/sessionkeys_test.go#TestSecureCookies) (test: backend/internal/database/sessionstore/cookie_attributes_test.go#TestCookie_CarriesTheConfiguredAttributes)

### Issued bearer secrets

13. `auth.GenerateToken` reads 32 bytes from `crypto/rand` and returns the 64-character lower-case hex text and its SHA-256 hex; `auth.HashToken` is the SHA-256 hex of the text as given. (src: backend/internal/domain/auth/apikey.go#GenerateToken) (src: backend/internal/domain/auth/apikey.go#HashToken) (spec: DESIGN.md, section "Authentication Methods")
14. An API key is `GHD_` followed by the hex text of `GenerateToken`; the row stores `HashToken` of the whole 68-character key, prefix included. A request sends `Authorization: ApiKey <key>`, and the server hashes everything after `ApiKey ` and looks the hash up. (src: backend/internal/server/handler_admin_credentials.go#Server.issueAPIKey) (src: backend/internal/middleware/auth.go#APIKeyAuth)
15. An OAuth client secret is the hex text of `GenerateToken`, shown once; the row stores its SHA-256 hex. The public `client_id` is the first 16 hex characters of a second `GenerateToken`. The client is written only while the administrator's account still has the security epoch of the session asking (its row read `FOR SHARE` first in the transaction); otherwise `401 session_ended` and nothing is written. (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateOAuthClient) (src: backend/internal/database/authstore/authstore.go#Store.CreateOAuthClientFromSession) (test: backend/internal/server/factor_write_epoch_test.go#TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten)
16. At the token endpoint the server hashes the presented secret before the client lookup, then compares the hex digests with `subtle.ConstantTimeCompare`. An unknown client and a wrong secret both answer `401 invalid_client` "invalid client credentials", with the same body. Only after the secret matches is a client whose service user is disabled, deleted or not a service account told `401 invalid_client` "this client is switched off". A client lookup that fails is not a credentials answer: it is a `500` (`handleError`), with no `invalid_client` and no `WWW-Authenticate` challenge. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_refusals_test.go#TestOAuthToken_Refusals) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance) (test: backend/internal/server/handler_oauth_token_lookup_test.go#TestOAuthToken_LookupFailureIsNotBadCredentials) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
17. Rotating an OAuth client secret stores a new hash at once and returns the new raw secret once; the client id and service user stay. As for a new client, the rotation is refused `401 session_ended`, with nothing written, when the administrator's security epoch has moved since the session asking was minted; the epoch is checked before the client is read. (src: backend/internal/server/handler_admin_credentials.go#Server.handleRotateOAuthClientSecret) (src: backend/internal/database/authstore/authstore.go#Store.RotateOAuthClientSecretFromSession) (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_ReplacesTheSecretAndRevokesTokens) (test: backend/internal/server/factor_write_epoch_test.go#TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten) (test: backend/internal/database/authstore/oauth_client_epoch_test.go#TestOAuthClientWritesFromSession_WaitForARecoveryOfTheActor)
18. Guest link, reset link and signup link tokens are `GenerateToken` values, made when the mail is sent, and only the hash is stored. A guest copy recipient ([[copy-recipients]]) gets a link of its own, made the same way and stored in `guest_access_tokens` with its `cc_id` (`Service.IssueCCLink`). The signup token is lower-cased before hashing on lookup. Lifetimes: guest link 30 days, reset link 30 minutes, signup link 24 hours. (src: backend/internal/domain/ticket/guesttoken.go#GuestTokenTTL) (src: backend/internal/domain/ticket/guesttoken.go#Service.IssueCCLink) (src: backend/internal/domain/passwordreset/passwordreset.go#TokenTTL) (src: backend/internal/domain/registration/registration.go#tokenTTL) (src: backend/internal/domain/registration/service.go#Service.find) (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_IsStoredHashedNotRaw) (test: backend/internal/domain/passwordreset/service_test.go#TestSend_MailsALinkWhoseTokenIsStoredHashed) (test: backend/internal/domain/registration/service_test.go#TestSendVerification_MailsARawTokenAndStoresItsHash) (spec: DESIGN.md, section "Forgot password (#451)") (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")
19. MCP connection secrets come from `connection.NewSecret(prefix)`: 32 bytes from `crypto/rand`, unpadded base64url, after the prefix (`ghd_at_` access, `ghd_rt_` refresh, none for codes, handles and bindings). The stored value is the SHA-256 hex of the whole string, prefix included. A public client id is `ghd_pc_` and 32 lower-case hex characters from 16 random bytes. (src: backend/internal/domain/connection/rules.go#NewSecret) (src: backend/internal/domain/connection/rules.go#HashSecret) (src: backend/internal/domain/connection/rules.go#NewClientID) (test: backend/internal/domain/connection/rules_test.go#TestNewSecret) (test: backend/internal/domain/connection/rules_test.go#TestNewClientID) (spec: DESIGN.md, section "Tokens (`POST /oauth/token`)")
20. PKCE for MCP connections is S256 only. The authorize step refuses any `code_challenge_method` other than `S256`, or a challenge not shaped like one, with `invalid_request`. The token step accepts a verifier of 43 to 128 unreserved characters (`A-Z a-z 0-9 - . _ ~`) whose unpadded base64url SHA-256 equals the stored challenge, compared in constant time. (src: backend/internal/domain/connection/service.go#Service.Authorize) (src: backend/internal/domain/connection/rules.go#VerifyPKCE) (test: backend/internal/domain/connection/rules_test.go#TestVerifyPKCE)

### Client-credentials JWTs

21. The client-credentials access token is an HS256 JWT signed with the resolved key and valid one hour. Its claims are `cid`, `scopes`, `sv`, `sub` (the client row id), `iat` and `exp`; it carries no `iss`, `aud` or `jti`, and `sv` is left out when empty. (src: backend/internal/domain/auth/oauth.go#IssueAccessToken) (src: backend/internal/domain/auth/oauth.go#Claims) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
22. Verification refuses any token whose header names a non-HMAC algorithm. It accepts any HMAC algorithm the library knows (HS256, HS384, HS512), since it checks the method's type, not its name. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken)
23. `sv` is the first 16 characters of the client's stored secret hash, or empty when the stored hash is shorter. A request whose token names an `sv` different from the client's current one is anonymous; a token with no `sv` is accepted until it expires. The comparison is a plain string comparison. (src: backend/internal/domain/auth/oauth.go#SecretVersion) (src: backend/internal/middleware/auth.go#BearerAuth) (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion)

### Passwords

24. New password hashes are bcrypt at cost 12 (`ProductionBcryptCost`). `WithBcryptCost` exists for tests only and raises a value under bcrypt's minimum to it. (src: backend/internal/domain/user/service.go#ProductionBcryptCost) (src: backend/internal/domain/user/service.go#WithBcryptCost) (test: backend/internal/domain/user/service_test.go#TestNewService_DefaultsToCost12) (spec: DESIGN.md, section "Local Auth (Default)")
25. A password is 8 to 72 bytes wherever one is set; sign-in applies no maximum. (src: backend/internal/domain/user/service.go#MinPasswordLength) (src: backend/internal/domain/user/service.go#MaxPasswordLength) (src: backend/internal/domain/user/service.go#ValidatePassword) (spec: DESIGN.md, section "Local Auth (Default)")
26. Every failed password check costs one comparison at the target cost: an unknown address, an address containing a NUL byte (refused before any lookup, since Postgres cannot store one), a failed account read and a disabled account compare against a dummy hash made at the target cost on first use; a wrong password on a lower-cost hash repeats the comparison `2^(target - stored) - 1` more times; a hash bcrypt cannot read (an SSO-only account's empty hash) costs one dummy comparison whose result is discarded. (src: backend/internal/domain/user/service.go#Service.compareAgainstDummyHash) (src: backend/internal/domain/user/service.go#Service.burnCostDifference) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_EveryFailurePathSpendsTheSameWork) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_NoPasswordAccountRefusesTheDummyPassword) (spec: DESIGN.md, section "Local Auth (Default)")
27. A correct password on a hash below the target cost is rehashed at the target cost, detached from the request, with a write conditional on the old hash; a failure is logged and the sign-in still succeeds. (src: backend/internal/domain/user/service.go#Service.rehashIfBelowTarget) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashesLowCostHashOnSuccess) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashDoesNotClobberConcurrentPasswordChange) (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_RehashFailureDoesNotFailSignIn)
28. After the grace period, sign-in refuses a correct password on a below-target hash with `ErrPasswordResetRequired`, spending the same work as a wrong password, except for administrators, who are rehashed as before. The deadline is `password_rehash_started_at` (written once by migration 000044) plus `password_rehash_grace_days` (default 30, 1 to 365; an unset, unreadable or out-of-range value reads as 30). No start recorded, a start that cannot be read, or one that does not parse as RFC 3339 means no refusal (it fails open on purpose). Before this check, a correct password for a non-administrator whose account must use SAML (`saml_enabled` on, `user.MaySignInWithoutSAML` false) returns `ErrLocalAuthNotAllowed` after the same work as a wrong password on that hash, and the sign-in answers `401 invalid_credentials` and is counted, as it does a wrong password. A right password on a hash past the deadline answers `403 password_reset_required`: that failure is not counted, and when the server can send mail, a reset link is queued through the forgot-password budget (`handleLocalLogin`). Two faults are not wrong passwords: `handleLocalLogin` reads `saml_enabled` before the check and answers a failed read through `handleError`, and an account read that fails answers `500 internal_error` "an internal error occurred". Neither is counted. (src: backend/internal/domain/admin/service.go#Service.ReadSAMLEnabled) (src: backend/internal/server/handler_auth.go#signInFailureIsFault) (test: backend/internal/server/handler_auth_signin_failure_test.go#TestLocalSignIn_AnAccountReadFaultIs500AndIsNotCounted) (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/domain/user/service.go#Service.verifyPassword) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_SAMLRequiredRefusesARightPassword) (test: backend/internal/server/handler_auth_saml_required_test.go#TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne) (src: backend/internal/domain/user/service.go#Service.resetRequired) (src: backend/internal/domain/admin/service.go#Service.PasswordRehashDeadline) (src: backend/internal/domain/admin/service.go#Service.PasswordRehashGraceDays) (src: backend/internal/domain/admin/settings.go#PasswordRehashGraceDefault) (src: backend/internal/database/migrations/000044_password_rehash_started.up.sql:6) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AfterDeadlineRefusesOldHash) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_RefusalSpendsTheSameWorkAsAWrongPassword) (test: backend/internal/domain/admin/password_rehash_test.go#TestAdminService_PasswordRehashDeadline) (spec: DESIGN.md, section "Local Auth (Default)")
29. The `unlock` subcommand sets a new password of 24 characters drawn with `crypto/rand` (`rand.Int`, no modulo bias) from a 57-character alphabet that leaves out `0 O 1 l I`, hashes it at cost 12 and prints it once. (src: backend/cmd/server/unlock.go#generatePassword) (src: backend/cmd/server/unlock.go#unlockAlphabet) (src: backend/cmd/server/unlock.go#unlockPasswordLength)

### Second factors

30. A TOTP secret is minted by `pquerna/otp` v1.5.0 with its defaults: 20 random bytes from `crypto/rand`, unpadded base32, SHA-1, 6 digits, 30-second period. The issuer is `BASE_URL` and the account name is the user's address. (src: backend/internal/domain/user/service.go#Service.GenerateMFASecret) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart)
31. The enrolment start returns `secret`, `qr_url` (the `otpauth://` URL) and `qr_data_url` (a QR code PNG rendered by the server), and stages the secret in the session payload; only a confirm with a valid code writes it, in one statement, to `users.mfa_secret` (sealed, rule 51), with its fingerprint in `users.mfa_fp` and the time step the code matched in `users.totp_last_step`. (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart) (src: backend/internal/domain/user/service.go#Service.ConfirmMFAEnrollmentChange) (src: backend/internal/database/userstore/factor_change.go#Store.SetSessionMFA) (test: backend/internal/domain/user/totp_replay_test.go#TestConfirmMFAEnrollmentChange_RecordsTheStepItMatched)
32. A code is checked against the steps now, now+1 and now-1 (period 30, 6 digits, SHA-1; three codes are live at once), with `hotp.ValidateCustom`, which compares in constant time (`subtle.ConstantTimeCompare` in the library). The sign-in code handler (`handleMFAVerify`) and the enrolment confirm handler (`handleMFAEnrollConfirm`) each spend one of the account's attempts (`Service.ClaimMFAAttempt`) before they check the code. (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) The fifth attempt in a window sets a lock of 15 minutes, which further attempts do not move; the sixth is refused while the lock lasts, and an expired lock restarts the count at one. A right code clears the count (rule 55). Neither number is configurable. (src: backend/internal/domain/user/totp.go#matchTOTPStep) (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/domain/user/service.go#Service.ClaimMFAAttempt) (src: backend/internal/domain/user/service.go#MFAMaxFailedAttempts) (src: backend/internal/domain/user/service.go#MFALockDuration)
33. A passkey row holds the authenticator's COSE public key and its sign counter, which are verification material, not secrets. A staged registration or sign-in challenge (32 random bytes from the WebAuthn library) lives in the session payload and expires after 5 minutes. (src: backend/internal/domain/webauthn/credential.go#Credential) (src: backend/internal/domain/webauthn/service.go#challengeTTL)

### SAML and OIDC

34. A generated SAML service-provider pair is a self-signed RSA 2048 certificate with a SHA-256 signature, valid from one hour before generation for 10 years, a random serial in `[1, 2^128)`, and a PKCS#8 PEM private key. (src: backend/internal/domain/auth/saml_spcert.go#GenerateSPCertificate) (test: backend/internal/domain/auth/saml_spcert_test.go#TestGenerateSPCertificate_Certificate) (test: backend/internal/domain/auth/saml_spcert_test.go#TestGenerateSPCertificate_SerialsAndKeysAreUnique) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
35. The pair is stored as two settings, `saml_cert_pem` (shown, clear) and `saml_key_pem` (write-only, sealed, rule 51). A generated pair is written in one transaction with its audit entry (`Store.SetSAMLSPPair`), certificate first. `PUT /admin/saml` with `regenerate_cert` replaces whatever pair is stored; a first generation (no `regenerate_cert`) is written with `ifAbsent`, so each setting is written only while it is still empty and the whole write is abandoned, with no entry, when either is not, so two servers saving at once cannot both write. The key goes to the store and the middleware only, never to the log, the audit entry or a response. A pasted pair is written by `Service.SetSAMLConfig` as separate setting writes (the certificate, then the key), with no transaction; the key is sealed on each write. (src: backend/internal/server/handler_admin_sso.go#Server.generateSPPair) (src: backend/internal/database/adminstore/adminstore.go#Store.SetSAMLSPPair) (src: backend/internal/domain/admin/service.go#Service.SetSAMLConfig)
36. The SAML hand-over cookie is the library's JWT signed with the SP private key (the `crewjam/saml` default: ES256 for an ECDSA key, RS256 for an RSA key or any other), with a random 128-bit `jti` added and a 5-minute lifetime. `/auth/saml/complete` records the SHA-256 of the cookie's `header.payload` (never the signature segment) and refuses one already recorded; an assertion is recorded as the SHA-256 of `saml-assertion`, NUL, issuer, NUL, assertion id in the same table. (src: backend/internal/domain/auth/saml.go#HandoverCodec.New) (src: backend/internal/domain/auth/saml.go#SAMLHandoverMaxAge) (src: backend/internal/server/handler_auth.go#Server.handleSAMLComplete) (src: backend/internal/database/sessionstore/sessionstore.go#Store.SpendSAMLHandover) (src: backend/internal/server/saml_assertion_spender.go#samlAssertionSpender.HandleAssertion) (test: backend/internal/server/handler_saml_cookie_test.go#TestSAMLComplete_RefusesARespelledSpentCookie)
37. OIDC sign-in sends a random UUID as `state` and another as the nonce (both from `uuid.New`, which reads `crypto/rand`), and a PKCE verifier from `oauth2.GenerateVerifier` with an S256 challenge. The nonce is compared in constant time and an empty expected nonce never matches; the state is compared with a plain string comparison, and an empty stored state never matches. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.authorizationURL) (src: backend/internal/domain/auth/oidc.go#OIDCProvider.VerifyIDToken) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_test.go#TestOIDCLogin_SendsPKCEChallenge)

### Settings that are secrets

38. Five settings are write-only secrets. `saml_key_pem` and `oidc_client_secret` need a step-up session to write. `attachment_reputation_virustotal_key`, `attachment_reputation_metadefender_key` and `attachment_reputation_polyswarm_key` need a session. The dump reports only `<key>_set`, and `<key>_set` is `false` for a stored value that does not open (rule 53). They are stored sealed (rule 51). The ten identity-provider settings, every `saml_*` and `oidc_*` key (`saml_enabled`, `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url`), are session-only to read (`SessionRead`): for a machine credential the dump omits them and their `_set` flags. The five come from the rows of `settingPolicy` that use `secret(...)`; `SecretKeys` lists them. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/admin/settings.go#SecretKeys) (src: backend/internal/server/handler_admin_settings.go#Server.handleGetSettings) (test: backend/internal/server/settings_atrest_test.go#TestSettingsDump_UnreadableSecretIsNotSet) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SSOKeysAreSessionReadOnly) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")
39. A secret setting is stored as a JSON string holding its sealed envelope in `settings.value`, sealed under the location `settings/<key>` (rule 51). `Store.Set` seals it, and `Get`, `GetMany` and `List` open it; a store with no key refuses to write a secret (`admin.ErrSecretKeyMissing`), so none is stored in clear. The empty string is stored as is. (src: backend/internal/database/adminstore/adminstore.go#Store.Set) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed)
40. Audit diffs replace the value of any key whose normalised name (lower case, letters and digits only) contains a sensitive fragment (`sensitiveFragments`) or ends in `key` or `pass` with `[redacted]`. Any other key is kept only when it is on the shown-keys list and its value is not a map or a list. A test feeds every write-only secret setting through the redactor. (src: backend/internal/domain/audit/audit.go#Redact) (src: backend/internal/domain/audit/audit.go#isSensitive) (test: backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey)
41. The settings writer classes are session, step-up and server. 27 keys are step-up, 3 server and 46 session (76 in all), counted from the rows of `settingPolicy`; a test pins the step-up, server and secret lists by name. `attachment_scan_address` is step-up and shown (not a secret): it is stored in clear and, when set, wins over `CLAMAV_ADDR`; a value that is empty after trimming, or a read of it that fails, falls back to `CLAMAV_ADDR`. (src: backend/internal/domain/admin/settings.go#settingPolicy) (src: backend/internal/domain/admin/settings.go#StepUpKeys) (src: backend/internal/server/server.go#Server.scanner) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions) (test: backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_SecretLookingKeysAreFlaggedOrExempt) (spec: DESIGN.md, section "Settings: one table (C-04, DE-9, C-20)")

### Webhooks, mail and setup

42. A webhook signing secret is chosen by the administrator, must be at least 16 characters (runes) when set or changed (`400 secret_too_short`), and is stored sealed in `webhook_configs.secret`, under the location `webhook_configs.secret/<hook id>` (rule 51). The API never returns it. (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) A secret stored before the floor keeps working and is named in the security warnings. (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret) (src: backend/internal/server/handler_admin_credentials.go#minWebhookSecretRunes) (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/server/handler_admin_settings.go#Server.webhooksWithShortSecret) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
43. A signed delivery carries `X-GHD-Timestamp` (unix seconds of the attempt) and `X-GHD-Signature-V2: sha256=` + hex HMAC-SHA256(secret, timestamp `.` delivery id `.` body), plus the deprecated body-only `X-GHD-Signature` and `X-OHD-Signature` (the same HMAC of the body alone, also `sha256=` + hex). An unsigned hook carries none of them. (src: backend/internal/server/notify/webhook.go#WebhookDispatcher.post) (src: backend/internal/server/notify/webhook.go#hmacSHA256) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody) (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_UnsignedHookCarriesNoSignatureHeaders) (spec: DESIGN.md, section "Webhooks (C-08, DE-7, C-15)")
44. `SMTP_PASSWORD` lives only in the environment and is sent only with AUTH PLAIN over TLS (implicit TLS on port 465, STARTTLS otherwise); without STARTTLS the send fails rather than send it. (src: backend/internal/server/notify/email.go#sendMail) (src: backend/internal/server/notify/email.go#usesImplicitTLS) (test: backend/internal/server/notify/smtp_tls_test.go#TestSendMail_PasswordWithoutSTARTTLSSaysWhy)
45. `SETUP_TOKEN`, when set, must be at least 16 bytes or the server will not start; `POST /setup` hashes both the presented and the configured token with SHA-256 and compares the digests in constant time (`403 setup_token_invalid`). (src: backend/internal/config/config.go#Load) (src: backend/internal/server/handler_setup.go#setupTokenMatches) (test: backend/internal/config/config_test.go#TestLoad_SetupTokenMinimumLength) (test: backend/internal/server/setup_atomic_test.go#TestSetup_TokenRequiredWhenConfigured) (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)")

### Randomness and other hashes

46. Every secret above that the server makes reads `crypto/rand`, directly or through a library that does (`pquerna/otp`, `google/uuid`, `oauth2.GenerateVerifier`, `crypto/rsa`, `go-webauthn` for WebAuthn challenges). The one non-test use of a non-cryptographic generator is `math/rand/v2` (`rand.N`) for the jitter of the database retry helper. No non-test file imports `math/rand`. Found by searching the backend for both import paths. (src: backend/internal/database/dbretry/dbretry.go#Pause)
47. Other non-secret uses: the sign-in rate-limit key is the hex SHA-256 of the trimmed, lower-cased address; a queued webhook row holds the hex SHA-256 of the hook URL; a MIME boundary is 24 bytes from `crypto/rand` in hex (random, not a hash). (src: backend/internal/server/handler_auth.go#loginRateKey) (src: backend/internal/server/notify/webhook_body.go#urlHash) (src: backend/internal/server/notify/email.go#newBoundary) (test: backend/internal/server/notify/email_html_test.go#TestHTML_TheBoundaryIsRandomPerMail)
48. The TOTP fingerprint is the first 16 lower-case hex characters (64 bits) of the SHA-256 of the plaintext TOTP secret text. A session that proves a code records it as `totp:<fingerprint>` in its payload, and the session read returns the stored `users.mfa_fp` (`queries/sessions.sql:51`), so the store can tell whether the session still proves the account's current secret. Go writes `mfa_fp` from the plaintext in the same statement that seals `mfa_secret` (rule 51), and the clears empty both. The database holds them together: the constraint `users_mfa_fp_matches_secret` (migration 000078) requires `mfa_fp` to be empty exactly when `mfa_secret` is. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23) (test: backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_ClearsSetFingerprintEmpty) Migration 000078 backfilled it with the expression the session read used before, so sealing changed no session's decision. It is not a secret: it identifies a secret and does not reveal it. The SQL gives an empty fingerprint when `mfa_enabled` is off. (src: backend/internal/domain/auth/session.go#TOTPFingerprint) (src: backend/queries/sessions.sql:51) (test: backend/internal/domain/auth/restricted_test.go#TestTOTPFingerprint) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo) (spec: DESIGN.md, section "Restricted sessions and own factor changes")

### Secrets at rest

49. The at-rest key is 32 bytes of HKDF-SHA256 over `SESSION_SECRET`, with no salt and the info label `ghd secrets at rest v1`, used as an AES-256-GCM key. Its key id is 8 bytes of a second HKDF-SHA256 output, with the info label `ghd secrets key id v1`, shown as 16 lower-case hex characters. A `SESSION_SECRET` shorter than 32 bytes is refused (`len`, so bytes). The key is never stored. The labels are part of the key, and a golden-value test pins both derived outputs. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#deriveBytes) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_RejectsShortSecret) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_IndependentOfSessionKeys)
50. A sealed value is the text `enc:v1:<key id>:<payload>`, where the payload is the unpadded base64url of a random GCM nonce, the ciphertext and the tag. The envelope header and the location are the associated data, so a value copied to another row, or an edited header, does not open. The empty string is never sealed. Any value with the `enc:` prefix counts as sealed, so an envelope of another version fails closed rather than being read as plaintext. (src: backend/internal/atrest/atrest.go#Key.Seal) (src: backend/internal/atrest/atrest.go#Key.Open) (src: backend/internal/atrest/atrest.go#IsSealed) (test: backend/internal/atrest/atrest_test.go#TestSeal_EnvelopeShape) (test: backend/internal/atrest/atrest_test.go#TestSeal_EmptyStaysEmpty) (test: backend/internal/atrest/atrest_test.go#TestOpen_HeaderTamperFails) (test: backend/internal/atrest/atrest_test.go#TestOpen_OtherLocationFails)
51. The sealed locations are `settings/<key>` for each of the five write-only settings (`admin.SecretKeys`), `webhook_configs.secret/<hook id>` for each webhook signing secret, and `users.mfa_secret/<user id>` for each TOTP secret. The start check's canary has the location `secret_key_check/canary`. Not sealed: the generated JWT key (rule 7), the session payload in `sessions.data`, webhook URLs, and `SMTP_PASSWORD`, which is in the environment. (src: backend/internal/database/atreststore/open.go#allLocations) (src: backend/internal/database/adminstore/adminstore.go#settingLocation) (src: backend/internal/database/authstore/authstore.go#webhookSecretLocation) (src: backend/internal/database/userstore/totp_seal.go#mfaLocation)
52. At each start, after the migrations and before any store or listener, `atreststore.Open` runs in one transaction under an advisory lock (`cmd/server/main.go#run`). With no check row, or a row under another key id, it first looks for a stored value sealed under a key id other than this one; if it finds one it refuses and writes nothing. Otherwise it writes the canary (no row) or rekeys the row (another key id). With a row under this key id, the canary must open to `ghd key check`, or the start is refused. Then it seals every legacy plaintext value, and counts the sealed values that do not open. The `secret_key_check` row (migration 000078) holds the key id and the canary. A build older than the database's schema also refuses to start (`database/migrate.go#migrateReport`). (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#open) (src: backend/internal/database/atreststore/open.go#foreignKeyID) (src: backend/internal/database/atreststore/open.go#checkCanary) (src: backend/internal/database/atreststore/open.go#sealLocations) (test: backend/internal/database/atreststore/open_test.go#TestOpen_FirstStartWritesCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_TamperedCanaryRefuses) (test: backend/internal/database/atreststore/open_test.go#TestOpen_NoCheckRowButForeignSealedValueRefuses) (test: backend/internal/database/atreststore/open_test.go#TestOpen_PlaintextWrittenLaterIsSealedAtNextStart) (test: backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary) (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
53. A stored secret that does not open reads as unset; nothing else changes. A setting that does not open is left out of the list and reads as unset (`Get` returns `admin.ErrSecretUnreadable`), so the dump shows `<key>_set` false. A webhook whose secret does not open is paused with `SecretUnreadableReason` and reads with no secret, so it is never sent unsigned or signed with a key the server does not hold; a `PATCH` that sends no secret for it is refused `409 webhook_secret_unreadable` (rule 42). A TOTP secret that does not open reads as unset, so a code has nothing to check against and sign-in answers `401 invalid_mfa_code`: it fails closed, and the factor stays on for an administrator to see. (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/userstore/totp_seal.go#revealMFA) (test: backend/internal/server/settings_atrest_test.go#TestSettingsDump_UnreadableSecretIsNotSet) (test: backend/internal/server/handler_webhook_secret_unreadable_http_test.go#TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409) (test: backend/internal/server/handler_mfa_unreadable_secret_test.go#TestMFA_UnreadableSecretRefusesTheEmptyKeyCode) (test: backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_SwappedMFASecretsFailClosed)
54. A write of a secret with no key is refused, never stored in clear: a setting (`admin.ErrSecretKeyMissing`), a webhook signing secret and a TOTP secret all refuse. The empty value stays empty. (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (test: backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_NoKeyRefusesToSealAndReadsSealedAsUnset)
55. A TOTP code is accepted once. A right code's time step is written to `users.totp_last_step` in the statement that also clears the attempt count, and only while the account still holds the secret the code was checked against, matched by its fingerprint and enabled (`AcceptTOTPStep`). A code whose step is at or before the recorded step is refused with `ErrMFACodeUsed`, which sign-in answers `401 invalid_mfa_code` "That code has already been used. Wait for your authenticator app to show a new code, then enter it.", the same status and code as a wrong one ("invalid TOTP code"). The statement also matches no row when an MFA reset or a new secret landed after the account was read, and that too is answered as `ErrMFACodeUsed`. The refused attempt still spends an attempt. The enrolment confirm records the step it matched, and a factor reset (`ClearMFA`, `ClearFactors`) sets the step back to null. (src: backend/internal/domain/user/service.go#Service.VerifyMFACodeSecret) (src: backend/internal/database/userstore/userstore.go#Store.AcceptTOTPStep) (src: backend/queries/users.sql:836) (test: backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce) (test: backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_OnlyOneOfTwoConcurrentAcceptsWins) (test: backend/internal/database/userstore/totp_step_test.go#TestClearFactors_ForgetsTheLastTOTPStep) (test: backend/internal/server/handler_mfa_replay_test.go#TestMFAVerify_ACodeIsAcceptedOnce)
56. Three operator commands run in place of the server, each a dry run unless `--confirm` is given: `rotate-secrets` re-seals under the `SESSION_SECRET` key each stored secret that the `SESSION_SECRET_PREVIOUS` key opens, seals any legacy plaintext under the new key, leaves a value already under the new key as it is, and leaves a value that neither key opens as it is, listing its location (`RotateReport.Unreadable`); it changes nothing and writes no audit entry when the check row already names the new key, and it refuses with `ErrNoCheck` ("there is no secret key check: start the server once with the current SESSION_SECRET first") when there is no check row and with `ErrNeitherKey` ("neither SESSION_SECRET nor SESSION_SECRET_PREVIOUS opens the stored secrets; nothing was changed") when the check row names neither key or the previous key does not open the canary; `adopt-secrets-key` lists, then clears, the stored secrets that the current `SESSION_SECRET` cannot open (a webhook with such a secret is disabled and cleared, TOTP accounts must enrol again, and the SAML, OIDC and reputation values are unset; a reputation provider whose key is cleared is also switched off, its `attachment_reputation_<provider>_enabled` setting set to `false`); `unseal-secrets` writes every sealed value back as plaintext, removes the check row, and refuses if any value will not open. Each runs in one transaction, inside `begin`, which takes the start lock (the advisory lock the start check takes) and refuses while a server is connected (`ErrServerConnected`: "a server is connected to this database: stop every replica first; nothing was changed"). A dry run does the same work, fence included, and rolls back. The fence counts the connections to the current database, other than its own, whose application name is `go-help-desk` (the name every server connection carries). The commands connect as `go-help-desk-cli`, so they do not count themselves. Each records a CLI audit entry in the same transaction (`secrets_rotated`, `secrets_key_adopted`, `secrets_unsealed`); a `rotate-secrets` run that finds the check row already under the new key records none. (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/cmd/server/secrets.go#rotateSecrets) (src: backend/cmd/server/secrets.go#adoptSecretsKey) (src: backend/cmd/server/secrets.go#unsealSecrets) (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/rotate.go#Rotate) (src: backend/internal/database/atreststore/adopt.go#Adopt) (src: backend/internal/database/atreststore/unseal.go#Unseal) (src: backend/internal/database/atreststore/ops.go#ErrNeitherKey) (src: backend/internal/database/atreststore/ops.go#ErrNoCheck) (test: backend/cmd/server/secrets_test.go#TestRotateSecrets_NeedsThePreviousSecret) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_SecondRunIsANoOp) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhenNeitherKeyOpens) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWithoutACheckRow) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_DiscardsOnlyUnreadable) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_NeverDisablesAnUnsignedHook) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhenKeyAlreadyOpens) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_WithoutConfirmListsAndChangesNothing) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable)
57. The security warnings report what the start found, as `secrets_at_rest`: `key_id` (the key this process started under, empty when it did not run the check), `plaintext` (how many legacy values the start sealed), `unreadable` (the locations, never values, of stored secrets that do not open, as an array) and `unreadable_totp_accounts` (how many of those are TOTP secrets). The report is per process. (src: backend/internal/server/handler_admin_settings.go#secretsAtRestStatus) (src: backend/internal/server/handler_admin_settings.go#Server.SetSecretsAtRest) (test: backend/internal/server/handler_security_warnings_secrets_at_rest_test.go#TestGetSecurityWarnings_SecretsAtRestReportsWhatTheStartFound) (test: backend/internal/server/handler_security_warnings_secrets_at_rest_test.go#TestGetSecurityWarnings_SecretsAtRestWithoutAStartReportIsEmpty)

## Edge cases

1. `JWT_SECRET` of exactly 31 bytes: replaced by a generated key; 32 bytes: used. (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_ShortEnv) (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins)
2. Two replicas start at once with no stored key: each generates a candidate, the first insert wins, and both read the winner's bytes back. (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue)
3. A published example `JWT_SECRET` and then an unset one across two restarts: both starts use the same stored key. (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleAndStoredKeyAgreeAcrossRestarts)
4. A long `JWT_SECRET` placeholder that is not an exact example (for example containing `changeme`): it signs, and it is flagged. A short placeholder is replaced and not flagged. (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_LongPlaceholderJWTSecretIsFlagged) (test: backend/internal/config/insecure_test.go#TestConfig_InsecureSecrets_ShortPlaceholderJWTSecretIsNotFlagged)
5. A session cookie signed with another key: a fresh empty session, so a forged id never reaches the table. (test: backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession)
6. A client-credentials token issued before the secret was rotated: refused. One with no `sv` claim: accepted until it expires. (test: backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion)
7. The dummy password typed at an SSO-only account: refused; the dummy comparison never decides a sign-in. (test: backend/internal/domain/user/rehash_test.go#TestVerifyPassword_NoPasswordAccountRefusesTheDummyPassword)
8. A wrong password after the rehash deadline on an old hash: still `ErrInvalidCredentials` (sign-in answers `401 invalid_credentials`), so a guesser learns nothing about the hash. (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AfterDeadlineWrongPasswordIsStillInvalidCredentials)
9. A rehash deadline that is not recorded or does not parse: nothing is refused. (test: backend/internal/domain/admin/password_rehash_test.go#TestAdminService_PasswordRehashDeadline) (test: backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_NoDeadlineNoRefusal)
10. A legacy signup link that parses as a UUID: looked up as sent in the old `token` column, and only on a row with no hash; once the row has a hash, the UUID no longer opens it. (test: backend/internal/domain/registration/service_test.go#TestLookup_ChoosesTheColumnByTheShapeOfTheToken)
11. A made-up reset link: refused by one indexed read before any bcrypt work. (test: backend/internal/domain/passwordreset/service_test.go#TestReset_UnknownTokenDoesNoBcrypt)
12. A spent SAML hand-over cookie presented again with its signature segment respelled (a changed unused low bit of the last base64 character, or the ECDSA high-S twin): still refused as spent, because the record keys on `header.payload`. (test: backend/internal/server/handler_saml_cookie_test.go#TestSAMLComplete_RefusesARespelledSpentCookie)
13. A webhook delivery retried: same delivery id, new timestamp, new V2 signature. (test: backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_EachRetrySignsAnew)
14. A client-credentials JWT whose header names `none` (made by the library or written out by hand with an empty signature), or one signed with another secret, does not verify, so the request is anonymous and a protected route answers `401`; the `alg: none is refused` subtest of `TestHardeningProbes` pins it. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken) (test: backend/internal/server/hardening_probes_test.go#TestHardeningProbes)
15. A `SESSION_SECRET` that does not open the stored secrets (changed, or a database restored from an instance with another value): the start refuses before any listener and writes nothing, unless no stored value is sealed under another key id, in which case the check row is rekeyed and no stored value is affected. (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary)
16. A client-credentials JWT whose header names an RSA algorithm (for example RS256) is refused by the method check, which accepts only `*jwt.SigningMethodHMAC`, so the request is anonymous. (src: backend/internal/domain/auth/oauth.go#VerifyAccessToken)

> [!question] No test pins this.

## Flows

```mermaid
flowchart TD
    A[start: read JWT_SECRET] --> B{exact published example?}
    B -- yes --> C[treat as unset, log one warning]
    B -- no --> D{32 bytes or more?}
    C --> E[generate 32 bytes from crypto/rand]
    D -- yes --> F[sign with JWT_SECRET bytes]
    D -- no --> E
    E --> G[INSERT jwt_signing ON CONFLICT DO NOTHING]
    G --> H[SELECT value FROM instance_secrets]
    H --> I[sign with RawStdEncoding text of stored bytes]
```

How the server chooses the JWT signing key at start. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)

```mermaid
flowchart TD
    A[verifyPassword: trim and lower-case the address] --> N{contains NUL?}
    N -- yes --> X[dummy compare at target cost; refuse]
    N -- no --> L[lookup by address]
    L --> B{row read?}
    B -- no, missing or read failed --> X
    B -- yes --> C{active?}
    C -- no --> X
    C -- yes --> D{bcrypt compare ok?}
    D -- no --> Y[burn cost difference; refuse]
    D -- yes --> S{sign-in, not admin, SAML required?}
    S -- yes --> W[burn cost difference; ErrLocalAuthNotAllowed]
    S -- no --> E{sign-in, hash below target, deadline passed, not admin?}
    E -- yes --> Z[burn cost difference; ErrPasswordResetRequired]
    E -- no --> R[rehash if below target, detached; accept]
```

The password check in the order the code runs it (the SAML and deadline branches are taken only on a sign-in, not on a password change). A failed read returns its error, which the sign-in handler answers `500` (rule 28). (src: backend/internal/domain/user/service.go#Service.verifyPassword)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | What it does here |
|---|---|---|---|
| `POST` | `/api/v1/setup` | (src: docs/api/openapi.yaml#setup) | checks `setup_token` in constant time |
| `GET` | `/api/v1/setup/status` | (src: docs/api/openapi.yaml#setupStatus) | reports `token_required` |
| `POST` | `/api/v1/auth/oauth/token` | (src: docs/api/openapi.yaml#oauthToken) | checks a client secret, issues the HS256 token |
| `POST` | `/api/v1/admin/oauth-clients` | (src: docs/api/openapi.yaml#createOAuthClient) | makes a client id and secret, returns the secret once |
| `POST` | `/api/v1/admin/oauth-clients/{id}/rotate-secret` | (src: docs/api/openapi.yaml#rotateOAuthClientSecret) | replaces the secret; older tokens stop working |
| `POST` | `/api/v1/admin/api-keys`, `/api/v1/me/api-keys` | (src: docs/api/openapi.yaml#createAPIKey) (src: docs/api/openapi.yaml#createMyAPIKey) | makes a `GHD_` key, returns it once |
| `PUT` | `/api/v1/admin/saml` | (src: docs/api/openapi.yaml#saveSAMLConfig) | stores or regenerates the SP pair |
| `PUT` | `/api/v1/admin/oidc` | (src: docs/api/openapi.yaml#saveOIDCConfig) | stores the OIDC client secret |
| `GET`, `PATCH` | `/api/v1/admin/settings` | (src: docs/api/openapi.yaml#getSettings) (src: docs/api/openapi.yaml#updateSettings) | write-only secrets: `<key>_set` in the dump |
| `POST`, `PATCH` | `/api/v1/admin/webhooks`, `/api/v1/admin/webhooks/{id}` | (src: docs/api/openapi.yaml#createWebhook) (src: docs/api/openapi.yaml#updateWebhook) | sets a signing secret |
| `GET` | `/api/v1/admin/security-warnings` | (src: docs/api/openapi.yaml#getSecurityWarnings) | `insecure_secrets`, `webhook_short_secret`, `secrets_at_rest` (rule 57) |

Who may call each route is in the chapter that owns it ([[api-keys]], [[oauth-clients-and-service-users]], [[saml]], [[oidc]], [[settings]], [[webhooks]], [[setup-and-first-run]]).

### MCP tools

Not applicable: no MCP tool makes, shows or changes a secret.

### UI

Not applicable here: the pages that show a raw secret once (API keys, OAuth clients, TOTP enrolment) are described in their chapters.

## Configuration

- [[env-vars#SESSION_SECRET]]: required; 32 bytes or more.
- [[env-vars#JWT_SECRET]]: optional; 32 bytes or more to be used.
- [[env-vars#SETUP_TOKEN]]: optional; 16 bytes or more when set.
- [[env-vars#SMTP_PASSWORD]]: optional; sent only over TLS.
- [[env-vars#CLAMAV_ADDR]]: the scanner address when the setting is unset.
- [[settings-keys#saml_key_pem]], [[settings-keys#oidc_client_secret]], [[settings-keys#attachment_reputation_virustotal_key]], [[settings-keys#attachment_reputation_metadefender_key]], [[settings-keys#attachment_reputation_polyswarm_key]]: the five write-only secrets.
- [[settings-keys#password_rehash_grace_days]], [[settings-keys#password_rehash_started_at]]: the rehash deadline.
- [[settings-keys#attachment_scan_address]]: step-up, not secret.

## Events and audit

- `oauth_client_secret_rotated` when a client secret is rotated; the entry holds no secret. (test: backend/internal/server/handler_oauth_rotate_test.go#TestRotateOAuthClientSecret_AuditedWithoutSecrets)
- `saml_cert_generated` or `saml_cert_regenerated` with `source`, `cert_not_after` and `cert_fingerprint`, never the key. (src: backend/internal/server/handler_admin_sso.go#Server.generateSPPair)
- The generated JWT key, the session keys, a key resolution and an insecure-secret warning write no audit entry; they are log lines only.
- `secrets_sealed` (actor: the system) in the same transaction as the start's seal, when the start sealed any legacy value. `secrets_rotated`, `secrets_key_adopted` and `secrets_unsealed` from the operator commands (rule 56). (src: backend/internal/database/atreststore/ops.go#recordSealed) (test: backend/internal/database/atreststore/open_test.go#TestOpen_SealingWritesAnAuditEntry) (src: backend/cmd/server/main.go#run)

## Security notes

- **What a database copy gives.** The hashed bearer secrets (API keys, client secrets, guest and reset links, signup links mailed in 1.3.0 or later, MCP secrets) cannot be replayed from a copy. A signup link mailed before 1.3.0 is held as sent in `pending_registrations.token`, so a copy of that column opens its row until the row expires (the registration service checks `expires_at`). The legacy lookup is marked for removal after 2027-01-31 (`GetPendingRegistrationByToken`, src: backend/queries/pending_registrations.sql:31). The values sealed at rest (the five write-only settings, the webhook signing secrets and the TOTP secrets; rules 51 and 53) open only with the at-rest key, which is derived from `SESSION_SECRET` and never reaches the database, so a copy alone does not give them. A copy together with `SESSION_SECRET` does. The values still held in clear can be used: the generated JWT key (forge client-credentials tokens) and the webhook URLs (for Slack, Teams and Discord the URL is the credential). A holder of the SAML private key, which is sealed and so needs `SESSION_SECRET` too, can mint a SAML hand-over cookie that `/auth/saml/complete` accepts, and sign requests as the service provider. A copy also holds the bcrypt hashes in `users.password_hash`, which can be attacked offline, and `sessions.data`, which holds staged TOTP secrets, the OIDC nonce and PKCE verifier, and TOTP fingerprints (rule 48) in clear. Session ids are held in clear too, but a usable cookie also needs the keys derived from `SESSION_SECRET`, which never reach the database. See [[adr-0012-jwt-key-stored-unencrypted]] and [[adr-0008-secrets-stored-as-hashes]].
- **Accepted on purpose.** The generated JWT key in clear (AR-03), pre-rotation tokens with no `sv` (AR-22), and the further rows this note harvested (AR-24 to AR-29) are in [[accepted-risks]].
- **Comparisons.** Constant time: client secret digests, the setup token digests, the OIDC nonce, PKCE, the session cookie MAC (library), bcrypt (library), TOTP codes (library), webhook receivers (their side). Plain comparison: the OIDC `state`, the JWT `sv` claim, and every hash lookup done by database equality (API keys, guest, reset, signup and MCP tokens), where the value compared is a hash of a 256-bit secret.
- **No secret value is logged** by the paths read: the insecure-secret line names variables, the SP key never leaves the store and the middleware, and audit diffs redact secret keys. (src: backend/internal/config/insecure.go#Config.InsecureSecrets) (src: backend/internal/server/handler_admin_sso.go#Server.generateSPPair)
- A TOTP code is accepted once (rule 55). The factor's own rules are in [[mfa-totp]].

## Tests that pin it

- `backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore`: 32 bytes, stored, returned as unpadded standard base64.
- `backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns`: a token forged with an example value does not verify.
- `backend/internal/domain/auth/sessionkeys_test.go#TestDeriveSessionKeys_GoldenValues`: the derived session keys, byte for byte.
- `backend/internal/database/sessionstore/sessionstore_test.go#TestStore_UnusableCookiesAllYieldAFreshSession`: the cookie MAC is checked.
- `backend/internal/middleware/auth_test.go#TestBearerAuth_SecretVersion`: rotation refuses old tokens.
- `backend/internal/domain/user/service_test.go#TestNewService_DefaultsToCost12`: cost 12.
- `backend/internal/domain/user/rehash_test.go#TestVerifyPassword_EveryFailurePathSpendsTheSameWork`: equal work on every failure.
- `backend/internal/domain/user/password_expiry_test.go#TestVerifyPasswordForSignIn_AllAdministratorsAreExempt`: administrators are rehashed, not refused.
- `backend/internal/domain/connection/rules_test.go#TestNewSecret`: MCP secret format and hash.
- `backend/internal/domain/auth/saml_spcert_test.go#TestGenerateSPCertificate_Certificate`: the SP certificate's fields.
- `backend/internal/domain/admin/settings_policy_test.go#TestSettingPolicy_TheDecisions`: the step-up, server and secret lists.
- `backend/internal/server/notify/webhook_signature_v2_test.go#TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody`: the V2 signature input.
- `backend/internal/server/audit_redact_secretsettings_test.go#TestRedact_CoversEverySecretSettingKey`: no secret setting renders in an audit diff.
- `backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues`: the at-rest key and key id, byte for byte.
- `backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing`: the start refuses a key that does not open the stored secrets.
- `backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed`: each write-only setting is stored sealed.
- `backend/internal/domain/user/totp_replay_test.go#TestVerifyMFACodeSecret_ACodeIsAcceptedOnce`: a TOTP code is accepted once.
- `backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_MFASecretSealedAndFingerprintOverPlaintext`: the TOTP secret is sealed and its fingerprint is over the plaintext.

This refresh (pin `8e0829e9`) read the cited tests and did not run them. The database-backed tests (`atreststore`, `adminstore_atrest_test.go`, `userstore_atrest_test.go`, `sessionstore_test.go`, `handler_saml_cookie_test.go`, `handler_oauth_rotate_test.go`, the TOTP replay handler tests) need a Postgres instance.

## Rebuild checklist

- [x] C1 tables listed and linked
- [x] C2 routes listed with operationId (capability cells: in the owning chapters)
- [x] C3 MCP: n/a, no tool touches a secret
- [x] C4 settings keys and environment variables linked
- [x] C5 rules and edge cases numbered and cited
- [x] C6 audit actions listed
- [x] C7 UI: n/a here
- [x] C8 pinning tests named
- [x] C9 related ADRs linked ([[adr-0006-sessions-are-server-rows]], [[adr-0008-secrets-stored-as-hashes]], [[adr-0012-jwt-key-stored-unencrypted]], [[adr-0019-settings-one-table]])
- [x] C10 open questions flagged
- [x] C11 formats stated here: key labels, encodings, prefixes, lengths, costs
- [ ] Security: produce the same bytes for `GenerateToken`, `NewSecret`, the `GHD_` key, the base64 JWT key text and the HKDF labels, so that existing keys, links, tokens and cookies keep working; prove it with the golden-value and format tests above.

## Open questions

> [!question] DESIGN ("Authentication Methods") gives this as a reason for storing the generated JWT key unencrypted: "It sits in the same database as session tokens, which are more sensitive: a reader of this table could already act as any signed-in user." The code stores each session id in clear as the primary key of its `sessions` row (rule 9), and `Store.New` reads a row only for a cookie that decodes under the two keys derived from `SESSION_SECRET` (rule 10); `SESSION_SECRET` is in the environment and not in the database. (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/database/sessionstore/sessionstore.go#Store.New) (src: backend/internal/domain/auth/sessionkeys.go#DeriveSessionKeys)

> [!question] DESIGN says: "A `SETUP_TOKEN` shorter than 16 characters stops the server at start, because setup has no rate limit and a guess costs nothing; use a long random value." The code counts bytes: `Load` refuses when `len(cfg.SetupToken)` is above 0 and below `minSetupTokenLen` (16), with the message "SETUP_TOKEN must be at least %d characters, not %d; use a long random value (for example `openssl rand -hex 24`)". (spec: DESIGN.md, section "First-run setup and signup links (C-16, C-17)") (src: backend/internal/config/config.go#Load) (src: backend/internal/config/config.go#minSetupTokenLen)

> [!question] The doc comment on `auth.SessionData` reads in full: "SessionData is the payload stored in the signed session cookie. MFAPassed is false until the user completes the TOTP challenge; requests to MFA-protected routes are rejected until it is true." The code gob-encodes the payload into `sessions.data` (`Store.Save`), and the cookie carries only the session id. (src: backend/internal/domain/auth/session.go#SessionData) (src: backend/internal/database/sessionstore/sessionstore.go#Store.Save)

> [!question] The comment on `sensitiveFragments` reads in full: "sensitiveFragments marks a Before/After key as one whose value must never render in a browser — including to an admin. This is not "hide it from staff", the rule #129 and the per-ticket feed's own staff gate already cover; it is "this value must never render at all", the same class of rule as the write-only settings, admin.SecretKeys (the DumpFlag rows of the settings table). A key is sensitive when its normalised form (see normaliseKey) contains any of these, or ends in "key" or "pass". The suffixes exist because the real write-only secrets here are named attachment_reputation_virustotal_key and smtp_pass, which no stem reaches; a test feeds every entry of admin.SecretKeys through Redact so the two lists cannot drift. Substring rather than exact, so passwordHash, PASSWORD_HASH and user.password land alongside password_hash, and a field nobody listed by name (access_token, key_pem) still lands on its stem. The cost is over-redaction — "hash" hides a hashtag, "key" hides a monkey — which fails safe: a hidden value is a nuisance, a rendered secret is not. Nothing writes any of these into a Before/After map today — see shownKeys for what the writers record. Since #362 the view is an allow-list, and this deny-list is the layer that keeps a secret-looking key visible only as a placeholder. It exists for the shape of the problem #129 named — "if a mutation ever touched a sensitive field, the value is in there" — not a value observed in this codebase, so it is a denylist of plausible stems rather than a measured list: extend it before extending what writes into Before/After." The code's write-only secrets are the five rows of `settingPolicy` that use `secret(...)` (rule 38); no setting named `smtp_pass` exists there, and the SMTP password is the `SMTP_PASSWORD` environment variable. (src: backend/internal/domain/audit/audit.go#sensitiveFragments) (src: backend/internal/domain/admin/settings.go#settingPolicy)
