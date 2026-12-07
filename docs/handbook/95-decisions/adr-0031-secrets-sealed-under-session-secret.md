---
title: "ADR-0031: Stored secrets are sealed under SESSION_SECRET, and the server refuses to start with a key that cannot open them"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
code_sources:
  - backend/internal/atrest/atrest.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/migrations/000077_secrets_at_rest.up.sql
design_sections:
  - Authentication Methods
  - "Settings: one table (C-04, DE-9, C-20)"
  - Webhooks (C-08, DE-7, C-15)
migrations:
  - "000077"
openapi_tags: []
aliases: [ADR-0031, secrets sealed under session secret]
---
# ADR-0031: Stored secrets are sealed under SESSION_SECRET, and the server refuses to start with a key that cannot open them

- **Decision status:** Proposed
- **Date:** not recorded (the design is undated; the decision first appears in source in commit 8fddedfc, WP1 of the secrets-at-rest work; the owner's verbatim ruling is quoted in the design)
- **Decided by:** owner (the ruling to encrypt the stored secrets and to add a guard, recorded in the design; the answers to its open questions are recorded in it as well)

## Context

Several secrets the server must hold in clear were stored in clear in the database: the webhook signing secrets, the SAML SP private key, the OIDC client secret, the reputation keys and the TOTP secrets. A database copy, or a backup, gave everything they protect. The generated JWT key stays unencrypted (ADR-0012). Changing `SESSION_SECRET` already invalidated every session cookie, and after this change it would also make every stored secret unreadable. Without a guard, a wrong value would either go unnoticed or start a server in a mixed state. (spec: DESIGN.md, section "Authentication Methods")

The design weighed four alternatives:

- a separate key variable, which would add a second operator-managed secret;
- the generated JWT key as the root, which sits in the same database it would protect;
- starting degraded when the key cannot open a value, which writes a second key beside the old values, unloads SAML and OIDC, and invites an administrator to re-enter secrets, destroying what could be recovered;
- refusing to start, which loses nothing: a wrong value is usually a typo, a second replica or a restore to a new host, and setting the value back fixes it.

## Decision

Every secret listed above is stored as an envelope `enc:v1:<key id>:<base64url(nonce || ciphertext || tag)>`, sealed with AES-256-GCM (standard library) under a key derived with HKDF-SHA256 from `SESSION_SECRET`. Each seal is bound to its row through the associated data (the envelope header and the location, such as `settings/<key>`, `webhook_configs.secret/<id>` or `users.mfa_secret/<id>`), so a value copied or edited does not open.

A single-row table, `secret_key_check`, holds a canary sealed under the current key. Each start checks the canary under one locked transaction. The server refuses to start when the check row was sealed under another key and any stored value was sealed under that key, or when the canary does not open. It re-keys silently, with a warning, when nothing is sealed under the stored key. Three commands handle the cases the guard refuses: `rotate-secrets` (the planned change, with the old value in `SESSION_SECRET_PREVIOUS`, which only the commands read), `adopt-secrets-key` (a lost old value, which discards only what cannot be read and says so), and `unseal-secrets` (rollback). Each command refuses while a server is connected to the database.

The TOTP fingerprint is stored in `users.mfa_fp` over the plaintext secret, so sealing does not restrict any TOTP session (the restricted-session rule in DESIGN.md, "Restricted sessions and own factor changes", depends on it).

The owner ruled on questions 1, 2, 5 and 6 of the design, and the recommended answers to the other questions stand, as the design records them.

## Consequences

- **Deliberate operator-facing change.** Once any secret is stored, changing `SESSION_SECRET` requires `server rotate-secrets`, or the server will not start. Operators who changed it to sign everyone out are pointed to `rotate-secrets` or to the per-account controls. It is recorded in the 1.3.0 upgrade notes. Per ADR-0028, behaviour does not change for an instance until its operator changes `SESSION_SECRET`; that change is a new refusal, and it is recorded as a breaking change.
- **Backups.** A database dump holds ciphertext and is useless without `SESSION_SECRET`, which is the goal. The operator must keep `SESSION_SECRET` apart from the backups, and a restore needs the same value.
- **Lost key.** `adopt-secrets-key` clears what cannot be read and says so. A webhook whose signing secret cannot be read is disabled and its secret cleared. A webhook with no secret is not touched. A cleared webhook can be re-enabled with no new secret, and it then sends unsigned, as a webhook created without a secret does. SAML and OIDC stop loading until the administrator supplies new values, and TOTP enrolments are cleared, with the users listed in the audit entry.
- **Unreadable values at runtime** read as unset, pause their hook, or fail TOTP closed. A paused hook is not sent at all, so none goes out unsigned or with the wrong key.
- **Old binaries.** Migration 000077 makes an older server refuse to start on the upgraded database, because the old migration source has no file 77. Old replicas must be stopped during the upgrade, because an old binary reading a sealed value would use the envelope text as the secret.
- **Rollback.** `unseal-secrets` must run first. The down migration of 000077 refuses while anything is sealed, and says so.
- **Not covered.** A stolen `SESSION_SECRET` together with a database dump opens everything. The process holds the key and the plaintext in memory. Root on the application host reads both. Webhook URLs, which are the credential for Slack, Teams and Discord, are not sealed (AR-38); `sessions.data` holds staged secrets in clear for minutes (AR-39); and legacy plaintext is accepted on read until the next start (AR-40). One environment secret now guards both cookies and stored secrets (AR-41), and unreadable values are reported per replica, at start only (AR-42).
- **Related decisions.** ADR-0008 (credentials stored as hashes need no key) and ADR-0012 (the generated JWT key stays unencrypted, for the reason that ADR-0012 gives). This ADR does not change either.

## Code that enforces it

- `atrest.DeriveKey`, `Seal`, `Open` and `Reveal`: the key, the envelope and the associated data. in `backend/internal/atrest/atrest.go`
- `atreststore.Open`: the start guard, the canary and the sealing of legacy plaintext in one transaction. in `backend/internal/database/atreststore/open.go`
- Migration 000077 adds the check table and `users.mfa_fp`, and its down refuses while anything is sealed. in `backend/internal/database/migrations/000077_secrets_at_rest.up.sql`

## Tests that pin it

The tests are named here as plain code. They become citations when `verified_at` moves to a commit that contains them.


- The key derivation is pinned by its golden values, so a label change fails: `backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues`
- The envelope shape and tamper checks: `backend/internal/atrest/atrest_test.go#TestSeal_EnvelopeShape`, `backend/internal/atrest/atrest_test.go#TestOpen_HeaderTamperFails`, `backend/internal/atrest/atrest_test.go#TestOpen_OtherLocationFails`
- A wrong key changes nothing and refuses: `backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing`, `backend/internal/database/atreststore/open_test.go#TestOpen_RefusalMessageNamesTheCommandsAndNoSecret`
- Concurrent first starts write one canary: `backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary`
- Every stored secret is sealed, for every key the policy marks as a secret: `backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed`
- The TOTP fingerprint is over the plaintext, and the migration backfills it that way: `backend/internal/database/migration_000077_secrets_at_rest_test.go#TestMigration077_BackfillsFingerprintOverPlaintext`, `backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo`
- A TOTP session survives the upgrade and the sealing: `backend/internal/database/migration_000077_secrets_at_rest_test.go#TestMigration077_TOTPSessionStaysUnrestrictedAcrossUpgradeAndSealing`
- The down refuses while sealed: `backend/internal/database/migration_000077_secrets_at_rest_test.go#TestMigration077_DownRefusesWhileSealed`
- An older server refuses a newer schema: `backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema`
- Rotation, adoption and rollback: `backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected`, `backend/internal/database/atreststore/adopt_test.go#TestAdopt_DiscardsOnlyUnreadable`, `backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable`
- An unreadable webhook secret never sends: `backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends`
