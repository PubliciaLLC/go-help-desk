---
title: "Review: secrets-and-crypto"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: secrets-and-crypto

Accuracy review of [[secrets-and-crypto]] at the pinned commit. Reviewer: Fable. Zero-tolerance note (security): every numbered rule (1 to 47) was traced to the code, plus the inventory, both diagrams, the security notes and the open questions. The note was not edited. No database-backed test was run; their bodies were read.

## Summary verdict

**PASS WITH FIXES.** 62 claims checked (47 rules, 15 others): 58 true, 0 wrong, 4 imprecise, 0 unverifiable. No rule states a false format, length, algorithm, default or count. The four imprecise items are a rule that generalises from the generated SAML pair to every pair (rule 35), the inventory row that does the same, an import path (rule 46), and the "what a database copy gives" paragraph, which counts signup links as not replayable although the legacy column holds them as sent. That paragraph also leaves out four things a copy does give (gap 2). Fixes are listed with exact text.

## Claims

Paths are under `backend/` unless they start with `docs/`. Library sources were read in the module cache at the versions `go.mod` pins.

| # | Claim (location) | Verdict | Evidence | Fix |
|---|---|---|---|---|
| 1 | `SESSION_SECRET` required; refused under 32 bytes; message says "characters" (rule 1) | TRUE | `internal/config/config.go#Config` field tag `required:"true"`; `internal/domain/auth/sessionkeys.go#DeriveSessionKeys` `len(secret) < sessionKeyLen` (32); `ErrSessionSecretTooShort` text "at least 32 characters"; `cmd/server/main.go#run` returns the error | none |
| 2 | HKDF-SHA256, no salt, labels `ghd session hmac v1` and `ghd session encrypt v1`, two 32-byte keys (rule 2) | TRUE | `sessionkeys.go`: `hkdf.Key(sha256.New, []byte(secret), nil, label, 32)` twice; constants match letter for letter | none |
| 3 | `SESSION_SECRET` read in two places only (rule 3) | TRUE | search for `SessionSecret` outside tests: `cmd/server/main.go` (derivation) and `internal/config/insecure.go#Config.InsecureSecrets` | none |
| 4 | Example `JWT_SECRET` discarded, case and space ignored, one warning (rule 4) | TRUE | `cmd/server/jwtsecret.go#resolveJWTSecret`; `insecure.go#IsExampleSecret` (`ToLower(TrimSpace)`), four entries in `exampleSecrets`; `main.go#run` one `slog.Warn` | none |
| 5 | 32 bytes or more: used as its own bytes, database untouched (rule 5) | TRUE | `internal/domain/auth/jwtsecret.go#ResolveJWTSecret` returns before any store call | none |
| 6 | Generated key: 32 bytes of `crypto/rand`, insert-if-absent under `jwt_signing`, read back, key is the 43-character `RawStdEncoding` text (rule 6) | TRUE | same function: `io.ReadFull(rnd, key)`, `InsertIfAbsent`, `Get`, `base64.RawStdEncoding.EncodeToString(storedKey)`; `main.go` passes `rand.Reader` (`crypto/rand`); `queries/instance_secrets.sql:2` is `ON CONFLICT (name) DO NOTHING`; 32 bytes encode to 43 characters; `oauth.go#IssueAccessToken` signs with `[]byte(jwtSecret)`, the text | none |
| 7 | Stored unencrypted; name allow-list; value at least 32 bytes; nothing rotates it (rule 7) | TRUE | migration 000036 lines 5 and 6; no writer other than `InsertIfAbsent` | none |
| 8 | ERROR log and `insecure_secrets` name the placeholders; marker list; JWT condition (rule 8) | TRUE | `insecure.go#InsecureSecret` markers `change-me`, `changeme`, `insecure`, `example`, `placeholder`; `InsecureSecrets`: `len >= 32 && !IsExampleSecret && InsecureSecret`; `main.go` `slog.Error` | none |
| 9 | Session id: 32 random bytes, unpadded base64url, primary key, not hashed (rule 9) | TRUE | `sessionstore.go#newSessionID`; `UpsertSession{ID: session.ID}`; migration 000020 line 16 | none |
| 10 | Cookie carries only the id; AES-256 CTR with random IV; HMAC-SHA256; unusable cookies all give a fresh session (rule 10) | TRUE | `sessionstore.go#New` uses `securecookie.CodecsFromPairs(hashKey, blockKey)`; `gorilla/securecookie` v1.1.2 `securecookie.go`: `hashFunc: sha256.New`, `BlockFunc(aes.NewCipher)` (32-byte key selects AES-256), `encrypt` draws `GenerateRandomKey(block.BlockSize())` and uses `cipher.NewCTR`, MAC verified with `subtle.ConstantTimeCompare`; `Store.New` returns the fresh session on each of the three failures; `EncodeMulti(session.Name(), session.ID, ...)` | none (see gap 1) |
| 11 | Payload gob-encoded in clear into `sessions.data`; holds `PendingMFASecret`, `PendingPasskey`, OIDC state, nonce, verifier (rule 11) | TRUE | `Store.Save` `gob.NewEncoder`; `internal/domain/auth/session.go#SessionData` fields `OIDCState`, `PendingMFASecret`, `PendingPasskey`, `OIDCNonce`, `OIDCCodeVerifier` | none |
| 12 | `HttpOnly`, `SameSite=Lax`, path `/`, 7 days, `Secure` iff `BASE_URL` starts `https://` (rule 12) | TRUE | `main.go#run` options (`MaxAge: 86400 * 7`); `sessionkeys.go#SecureCookies` | none |
| 13 | `GenerateToken`: 32 random bytes, 64 lower-case hex, SHA-256 hex; `HashToken` (rule 13) | TRUE | `internal/domain/auth/apikey.go` | none |
| 14 | API key `GHD_` + hex; hash covers all 68 characters; `Authorization: ApiKey <key>`; server hashes what follows `ApiKey ` (rule 14) | TRUE | `handler_admin_credentials.go#Server.issueAPIKey`: `raw = "GHD_" + raw`, `HashedToken: auth.HashToken(raw)`; `middleware/auth.go`: `apiKeyScheme = "ApiKey "`, `auth.HashToken(raw[len(apiKeyScheme):])` | none |
| 15 | Client secret is `GenerateToken` hex, stored as SHA-256 hex; `client_id` is the first 16 hex characters of a second `GenerateToken` (rule 15) | TRUE | `handleCreateOAuthClient`: `raw, hashed`, then `clientIDRaw, _, err2 := auth.GenerateToken()`, `ClientID: clientIDRaw[:16]` | none |
| 16 | Secret hashed before lookup; `subtle.ConstantTimeCompare` on hex digests; both failures `401 invalid_client` (rule 16) | TRUE | `handler_oauth_token.go#Server.grantClientCredentials`: `presented := auth.HashToken(...)` precedes the lookup; both refusals carry the same code and text | none |
| 17 | Rotation stores the new hash at once, returns the raw secret once, id and service user stay (rule 17) | TRUE | `handleRotateOAuthClientSecret` (`RotateOAuthClientSecretAudited`, response `id`, `client_id`, `client_secret`) | none |
| 18 | Guest, reset, signup tokens are `GenerateToken` values, hash stored; signup lower-cased on lookup; 30 days, 30 minutes, 24 hours (rule 18) | TRUE | `ticket/guesttoken.go` (`GuestTokenTTL = 30 * 24 * time.Hour`), `passwordreset/passwordreset.go` (`TokenTTL = 30 * time.Minute`), `registration/registration.go` (`tokenTTL = 24 * time.Hour`), `registration/service.go#Service.find` | none |
| 19 | `NewSecret`: prefix + 32 random bytes unpadded base64url; hash covers the whole string; `ghd_pc_` + 32 hex from 16 bytes (rule 19) | TRUE | `connection/rules.go#NewSecret`, `HashSecret`, `NewClientID`; `AccessPrefix`, `RefreshPrefix`, `clientIDPrefix` | none |
| 20 | PKCE: S256 only, 43 to 128 unreserved characters, constant-time (rule 20) | TRUE | `rules.go#VerifyPKCE`, `verifierMin = 43`, `verifierMax = 128` | none |
| 21 | HS256, one hour; claims `cid`, `scopes`, `sv`, `sub`, `iat`, `exp`; no `iss`, `aud`, `jti` (rule 21) | TRUE | `oauth.go#IssueAccessToken`, `Claims`, `accessTokenTTL = time.Hour` | none |
| 22 | Verification checks the method type, so HS384 and HS512 pass (rule 22) | TRUE | `VerifyAccessToken`: `t.Method.(*jwt.SigningMethodHMAC)` | none |
| 23 | `sv` is 16 characters of the stored hash or empty; mismatch is anonymous; absent `sv` accepted; plain comparison (rule 23) | TRUE | `oauth.go#SecretVersion`; `middleware/auth.go#BearerAuth`: `claims.SecretVersion != "" && claims.SecretVersion != auth.SecretVersion(c)` | none |
| 24 | bcrypt cost 12; `WithBcryptCost` raises values under the minimum (rule 24) | TRUE | `user/service.go`: `ProductionBcryptCost = 12`; `WithBcryptCost` | none |
| 25 | 8 to 72 bytes wherever set; sign-in applies no maximum (rule 25) | TRUE | `ValidatePassword` uses `len`; `verifyPassword` has no length check | none |
| 26 | Equal work on every failure; dummy hash at target cost on first use for unknown and disabled; `2^(target - stored) - 1` extra comparisons; unreadable hash costs one discarded dummy comparison (rule 26) | TRUE | `verifyPassword` calls `compareAgainstDummyHash` on the lookup miss and on `!u.IsActive()`; `dummyOnce.Do` generates at `s.hashCost`; `burnCostDifference`: `for i := 1<<(s.hashCost-c) - 1; i > 0; i--`, and on `bcrypt.Cost` error one `compareAgainstDummyHash` whose result is dropped | none |
| 27 | Rehash detached, conditional on the old hash, failure logged, sign-in succeeds (rule 27) | TRUE | `rehashIfBelowTarget`: `context.WithoutCancel`, `RehashPassword(ctx, u.ID, u.PasswordHash, hash)` | none |
| 28 | Refusal after the deadline; administrators exempt; default 30 in 1 to 365; bad value reads 30; missing or unparseable start means no refusal (rule 28) | TRUE | `resetRequired` (`u.Role != RoleAdmin` last; `s.expiry == nil`, cost not below target, `!ok`, or not after the deadline all return false); `admin/service.go#Service.PasswordRehashGraceDays` and `PasswordRehashDeadline` (`time.RFC3339`, `AddDate(0, 0, days)`); `PasswordRehashGraceDefault = 30`, `Min = 1`, `Max = 365`; migration 000044 line 6 with `ON CONFLICT (key) DO NOTHING` | none |
| 29 | `unlock`: 24 characters, `rand.Int`, 57-character alphabet without `0 O 1 l I`, cost 12 (rule 29) | TRUE | `cmd/server/unlock.go`; alphabet recounted: 8 digits + 25 lower-case + 24 upper-case = 57 | none |
| 30 | TOTP by `pquerna/otp` v1.5.0 defaults: 20 bytes, unpadded base32, SHA-1, 6 digits, 30 seconds; issuer `BASE_URL`; account the address (rule 30) | TRUE | `go.mod`; library `totp/totp.go` (`SecretSize = 20`, `Period = 30`, `Rand = rand.Reader`), `b32NoPadding`; `GenerateMFASecret` passes `Issuer: issuer, AccountName: u.Email`; handler passes `s.cfg.BaseURL` | none |
| 31 | Start returns `secret`, `qr_url`, `qr_data_url`; staged in the session; confirm writes it (rule 31) | TRUE | `handler_me.go#Server.handleMFAEnrollStart`; `ConfirmMFAEnrollmentWith` | none |
| 32 | `totp.Validate`: skew 1, constant time; 5 attempts, 15 minutes (rule 32) | TRUE | library `Validate` (`Skew: 1`), `hotp.go` `subtle.ConstantTimeCompare`; `MFAMaxFailedAttempts = 5`, `MFALockDuration = 15 * time.Minute` | none |
| 33 | Passkey row is verification material; challenge 32 random bytes; 5 minutes (rule 33) | TRUE | `webauthn/service.go` `challengeTTL = 5 * time.Minute`; `go-webauthn` v0.18.2 `DefaultChallengeLength = 32` | none |
| 34 | SP pair: RSA 2048, SHA-256 signature, from one hour before for 10 years, serial in `[1, 2^128)`, PKCS#8 (rule 34) | TRUE | `saml_spcert.go#GenerateSPCertificate`: `rand.Int` below `2^128 - 1`, then `+ 1` | none |
| 35 | "The pair is stored as two settings ... in one transaction with its audit entry" (rule 35) | IMPRECISE | True for a generated pair (`adminstore.go#Store.SetSAMLSPPair`). A pasted pair is written by `admin/service.go#Service.SetSAMLConfig`: three separate `SetString` calls, no transaction | see fix 1 |
| 36 | Hand-over cookie: library JWT signed with the SP key, RS256 for RSA, 128-bit `jti`, 5 minutes; spend key is SHA-256 of `header.payload`; assertion key is SHA-256 of `saml-assertion` NUL issuer NUL id, same table (rule 36) | TRUE | `crewjam/saml` v0.5.1 `samlsp/new.go#getDefaultSigningMethod` (ES256 for ECDSA, else RS256); `saml.go#HandoverCodec.New` (16 random bytes, base64url); `SAMLHandoverMaxAge = 5 * time.Minute`; `handler_auth.go#Server.handleSAMLComplete` (`strings.Join(parts[:2], ".")`); `saml_assertion_spender.go` key string; `server.go` wires the spender to `s.sessions.SpendSAMLHandover`, which hashes with `sha256.Sum256` | none |
| 37 | OIDC `state` and nonce are UUIDs; verifier from `oauth2.GenerateVerifier`, S256; nonce constant-time and never matches when empty; state plain (rule 37) | TRUE | `handler_oidc.go` (`uuid.New().String()`, `!= sd.OIDCState`); `oidc.go` (`uuid.New()`, `GenerateVerifier`, `S256ChallengeOption`, `nonce == "" || subtle.ConstantTimeCompare(...) != 1`) | none |
| 38 | Seven write-only secrets; two step-up, five session (rule 38) | TRUE | recounted from `settings.go#settingPolicy`: `secret(WriterStepUp)` x 2, `secret(WriterSession)` x 5; key strings match the constants | none |
| 39 | Secret settings stored as JSON strings in clear (rule 39) | TRUE | `adminstore.go#Store.Set` | none |
| 40 | Redaction by stem, or suffix `key` or `pass` (rule 40) | TRUE | `audit.go#isSensitive`, `sensitiveFragments`, `sensitiveSuffixes` | none |
| 41 | 27 step-up, 3 server, 43 session, 73 in all; `attachment_scan_address` step-up, shown, wins over `CLAMAV_ADDR` (rule 41) | TRUE | recounted from the rows: 25 `stepUp` + 2 secret = 27; 3 `server`; 38 `session` + 5 secret = 43; total 73. `TestSettingPolicy_TheDecisions` (run, passes) pins 27 names, 3 names and the 43. `server.go#Server.scanner` | none |
| 42 | Webhook secret: 16 runes when set (`400 secret_too_short`), stored as given, never returned, older short ones warned about (rule 42) | TRUE | `checkWebhookSecret`, `minWebhookSecretRunes = 16`; `authstore.go` `Secret string json:"-"`; `webhooksWithShortSecret` (`warnShortSecretRunes = 16`) | none |
| 43 | `X-GHD-Timestamp`, `X-GHD-Signature-V2` over timestamp `.` delivery id `.` body; two body-only headers; unsigned hook carries none (rule 43) | TRUE | `notify/webhook.go#WebhookDispatcher.post` | none (see gap 5) |
| 44 | `SMTP_PASSWORD` only over TLS; 465 implicit; no STARTTLS fails (rule 44) | TRUE | `notify/email.go#sendMail`, `usesImplicitTLS` | none |
| 45 | `SETUP_TOKEN` 16 bytes or refuse to start; both sides hashed, constant-time; `403 setup_token_invalid` (rule 45) | TRUE | `config.go#Load` (`minSetupTokenLen = 16`, `len`); `handler_setup.go#setupTokenMatches` | none |
| 46 | "The one non-test use of `math/rand` is the jitter of the database retry helper" (rule 46) | IMPRECISE | The import is `math/rand/v2` (`rand.N`), in `dbretry.go`. No file imports `math/rand`. The search result is otherwise right: one file. The library list leaves out `go-webauthn` (challenges) | see fix 3 |
| 47 | Non-secret hashes: rate-limit key, URL fingerprint, 24-byte boundary (rule 47) | TRUE | `handler_auth.go#loginRateKey`, `notify/webhook_body.go#urlHash`, `notify/email.go#newBoundary` | none |
| 48 | Inventory: SAML SP private key "RSA 2048, PKCS#8 PEM", made by "the server or the administrator" | IMPRECISE | Only the generated key has that form. `saml.go` accepts any pair `tls.X509KeyPair` parses whose key is a `crypto.Signer` (its comment names ECDSA and Ed25519) | see fix 2 |
| 49 | Inventory: guest link "rotated at each send on an open ticket" | TRUE | `guesttoken.go#Service.issueGuestToken` deletes earlier tokens unless the ticket is closed | none |
| 50 | Data: `spent_saml_handovers.token_hash` is 32 raw bytes | TRUE | `SpendSAMLHandover` passes `sum[:]` | none |
| 51 | Edge case 10: a UUID-shaped signup token is looked up in the legacy column, only on a row with no hash | TRUE | `queries/pending_registrations.sql` `GetPendingRegistrationByToken`: `token = $1 AND token_hash IS NULL` | none |
| 52 | Edge case 14: no test pins the `none` or RSA refusal | TRUE | no such case in `oauth` or `middleware` tests | none |
| 53 | Diagram 1 (JWT key choice) | TRUE | matches `resolveJWTSecret` then `ResolveJWTSecret` | none |
| 54 | Diagram 2 (password check order) | TRUE | matches `verifyPassword`: lookup, active, compare, expiry, rehash | none |
| 55 | Security notes: "The hashed bearer secrets (API keys, client secrets, guest, reset and signup links, MCP secrets) cannot be replayed from a copy" | IMPRECISE | A signup link mailed before 1.3.0 is held as sent in `pending_registrations.token` and still opens its row while the row has no hash (claim 51, and the note's own Data table). Small (24-hour rows from before the upgrade), but the sentence is absolute | see fix 4 |
| 56 | Security notes: the clear values a copy gives; session ids need the derived keys | TRUE, incomplete | each listed value is stored in clear as said; the cookie value is the securecookie encoding, so a bare id is not presentable. Omissions in gap 2 | see fix 4 |
| 57 | Security notes: the comparison list | TRUE | each traced above (claims 10, 16, 20, 23, 32, 37, 45) | none |
| 58 | Security notes: accepted rows AR-03, AR-22, AR-24 to AR-29 | TRUE | rows exist; see [[accepted-risks-recheck-review]] | none |
| 59 | Events: `saml_cert_generated`, `saml_cert_regenerated` with `source`, `cert_not_after`, `cert_fingerprint` | TRUE | `handler_admin_sso.go#Server.generateSPPair` | none |
| 60 | Open question 1 (DESIGN's reason for the clear JWT key) | TRUE | see "DESIGN disagreements" | none |
| 61 | Open question 3 (characters against bytes) | TRUE | DESIGN "First-run setup and signup links (C-16, C-17)": "shorter than 16 characters"; code `len` | none |
| 62 | Open questions 4 and 5 (stale comments) | TRUE | `session.go`: "the payload stored in the signed session cookie"; `audit.go` comment names `smtp_pass` | none |

## DESIGN disagreements confirmed

1. **Why the JWT key may sit in clear.** DESIGN "Authentication Methods" says a reader of the table "could already act as any signed-in user". At the pinned commit that does not hold for a database reader alone: `sessions.id` is in clear, but the cookie must be the `securecookie` encoding of the id under the two keys derived from `SESSION_SECRET` (encrypted and MAC'd), and `Store.New` never looks up an id that did not decode. The stored JWT key, with `client_id`, the client row id and the first 16 characters of `hashed_secret` (all in the same copy), is enough to forge a client-credentials token that `BearerAuth` accepts. The open question is real.
2. **Units.** DESIGN says `SETUP_TOKEN` "shorter than 16 characters"; the code counts bytes. Same for the `SESSION_SECRET` message. Real, low impact.

## Gaps a rebuilder would have to guess

1. Rule 10: the cookie value's layout is left to the library. State that `securecookie` v1.1.2 is used with its defaults (MAC over name, timestamp and value; the codec's own 30-day age limit, which the 7-day session never reaches), so that a rebuild in another library knows existing cookies will not decode.
2. "What a database copy gives" leaves out: the bcrypt hashes in `users.password_hash` (offline guessing); `sessions.data` (staged TOTP secrets, OIDC nonce and PKCE verifier, in clear, as rule 11 says); webhook URLs in `webhook_configs` (DESIGN "Webhooks (C-08, DE-7, C-15)" treats the URL as a credential); and what the SAML key is worth: the hand-over cookie is a JWT signed with it (rule 36), so the key holder can mint a cookie `/auth/saml/complete` accepts, as well as sign requests as the service provider.
3. Rule 35 does not say how a pasted pair is written (claim 35).
4. Rule 14 does not say what happens when the header is present and the key is unknown, expired or its owner disabled (the request goes on with no actor). The owning chapter may hold it; a pointer would do.
5. Rule 43 gives the `sha256=` prefix for V2 only. The two body-only headers carry `sha256=` + hex as well.

## Diagram check

Both mermaid diagrams match the code (claims 53 and 54).

## Required fixes

1. Rule 35, old: "The pair is stored as two settings, `saml_cert_pem` (shown) and `saml_key_pem` (write-only), in clear, in one transaction with its audit entry." New: "The pair is stored as two settings, `saml_cert_pem` (shown) and `saml_key_pem` (write-only), in clear. A generated pair is written in one transaction with its audit entry; a pasted pair is written by `SetSAMLConfig` as separate setting writes, with no transaction. (src: backend/internal/domain/admin/service.go#Service.SetSAMLConfig)"
2. Inventory, SAML SP private key, Form column, old: "RSA 2048, PKCS#8 PEM". New: "generated: RSA 2048, PKCS#8 PEM; pasted: any PEM pair the server can sign with (RSA, ECDSA or Ed25519)".
3. Rule 46, old: "The one non-test use of `math/rand` is the jitter of the database retry helper." New: "The one non-test use of a non-cryptographic generator is `math/rand/v2` (`rand.N`) for the jitter of the database retry helper." Add `go-webauthn` to the list of libraries.
4. Security notes, old: "The hashed bearer secrets (API keys, client secrets, guest, reset and signup links, MCP secrets) cannot be replayed from a copy." New: "The hashed bearer secrets (API keys, client secrets, guest and reset links, signup links mailed by 1.3.0 or later, MCP secrets) cannot be replayed from a copy. A signup link mailed before 1.3.0 is held as sent in `pending_registrations.token` and can be, until its row expires or gains a hash." Then add the four omissions of gap 2.
5. Rule 43: say that `X-GHD-Signature` and `X-OHD-Signature` are `sha256=` + hex too.

## What I could not check

- The database-backed tests named in the note (`sessionstore_test.go`, `setup_atomic_test.go`, `handler_saml_cookie_test.go`, `handler_oauth_rotate_test.go`) were read, not run: another agent holds the shared database.
- "Rotated on sign-in and privilege change" (inventory, session id) and the reset link's "a newer link replaces it; single use" were not traced; they belong to [[sessions-and-jwt]] and to the chapter on forgotten passwords.
- That no code path logs a secret value is a negative over the whole backend; I checked the three paths the note names.
