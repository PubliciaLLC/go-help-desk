---
title: "ADR-0031: Stored secrets are sealed under SESSION_SECRET, and a server whose key cannot open them waits in maintenance mode"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/atrest/atrest.go
  - backend/internal/database/atreststore/open.go
  - backend/internal/database/atreststore/ops.go
  - backend/internal/database/migrations/000078_secrets_at_rest.up.sql
  - backend/cmd/server/secrets.go
design_sections:
  - Authentication Methods
  - "Settings: one table (C-04, DE-9, C-20)"
  - Webhooks (C-08, DE-7, C-15)
  - Secrets at rest (1.3.0)
migrations:
  - "000078"
  - "000100"
openapi_tags: []
aliases: [ADR-0031, secrets sealed under session secret]
---
# ADR-0031: Stored secrets are sealed under SESSION_SECRET, and a server whose key cannot open them waits in maintenance mode

- **Decision status:** Proposed
- **Date:** 2026-12-06 (the decision first appears in source in commit 8fddedfc, "feat(atrest): stdlib AES-256-GCM sealing for secrets at rest (WP1)"; the date the decision was taken is not recorded, and no dated owner ruling is in the repository)
- **Decided by:** not recorded in the repository. DESIGN, section "Secrets at rest (1.3.0)", specifies the mechanism; see the questions under Context and Consequences.

## Context

Several secrets the server must hold in clear were stored in clear in the database: the webhook signing secrets, the SAML SP private key, the OIDC client secret, the reputation keys and the TOTP secrets. A database copy, or a backup, gave everything they protect. The generated JWT key stays unencrypted (ADR-0012). Changing `SESSION_SECRET` already invalidated every session cookie, and after this change it would also make every stored secret unreadable. Without a guard, a wrong value would either go unnoticed or start a server in a mixed state. (spec: DESIGN.md, section "Authentication Methods")

> [!question] The four alternatives below, and the owner's ruling on questions 1, 2, 5 and 6 of the design, come from a design document that is not in the repository at 8e0829e9. DESIGN's "Secrets at rest (1.3.0)" section carries the mechanism but not these alternatives or those questions. Where is the record?

Four alternatives were weighed:

- a separate key variable, which would add a second operator-managed secret;
- the generated JWT key as the root, which sits in the same database it would protect;
- starting degraded when the key cannot open a value, which writes a second key beside the old values, unloads SAML and OIDC, and invites an administrator to re-enter secrets, destroying what could be recovered;
- refusing to start, which loses nothing: a wrong value is usually a typo, a second replica or a restore to a new host, and setting the value back fixes it.

## Decision

Every secret listed above is stored as an envelope `enc:v1:<key id>:<base64url(nonce || ciphertext || tag)>`, sealed with AES-256-GCM (standard library) under a key derived with HKDF-SHA256 from `SESSION_SECRET`. The key id is 16 hex characters, derived from the same secret under a second label, so it is public and says which secret sealed a value without revealing it. `SESSION_SECRET` must be at least 32 bytes, or no key can be derived. Each seal is bound to its row through the associated data (the envelope header and the location: `settings/<key>`, `webhook_configs.secret/<id>` or `users.mfa_secret/<id>`), so a value copied or edited does not open. The empty string is never sealed, because empty means unset everywhere. (src: backend/internal/atrest/atrest.go#DeriveKey) (src: backend/internal/atrest/atrest.go#Key.Seal) (src: backend/internal/atrest/atrest.go#Key.Open) (src: backend/internal/database/atreststore/open.go#allLocations) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")

The sealed secrets are exactly three kinds of row: the write-only settings (the six that `admin.SecretKeys` lists: the SAML private key, the OIDC client secret, the three reputation keys and the outgoing-mail password), each webhook's signing secret, and each account's TOTP secret. (src: backend/internal/domain/admin/settings.go#SecretKeys) (src: backend/internal/database/atreststore/open.go#settingsLocations) (src: backend/internal/database/atreststore/open.go#webhookLocations) (src: backend/internal/database/atreststore/open.go#usersLocations)

A single-row table, `secret_key_check`, holds the key id and a canary sealed under the current key. `atreststore.Open` runs at each start in one transaction under an advisory lock, so replicas that boot together write one canary. It refuses to start, and writes nothing, in two cases: when the check row is missing or names another key and a stored value is sealed under a key id other than the current one (the message names both key ids and the commands that fix it, never a secret), and when the check row names the current key but its canary does not open. When the check row names the current key, a value sealed under another key is not a refusal: it is listed as unreadable and reads as unset. When no stored value is sealed under another key it carries on: it writes the check row if there is none, or re-keys it with a warning if it named another key, and then seals any legacy plaintext secret it finds, writing a `secrets_sealed` audit entry with the count. It lists the sealed values that do not open under the current key, and the start logs them. (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#foreignKeyID) (Moved after verified_at: `canaryOpens` in `backend/internal/database/atreststore/check.go`.) (src: backend/cmd/server/main.go#secretsKey) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")

The key is derived after the logger is set up and before the migrations run, so a `SESSION_SECRET` too short for a key stops the start with a JSON error line and the schema untouched (#736). The order in `run` is the logger, then the key, then the migrations, then the at-rest check (`atreststore.Open`). (src: backend/cmd/server/main.go#run) (src: backend/cmd/server/main.go#secretsKey)

**Ruling, 2026-12-18.** The refusal described above is replaced by maintenance mode. A start whose stored secrets are sealed under another key, or whose check row does not open under its key, does not exit. It listens on the port and serves only the maintenance answer until `rotate-secrets` or `adopt-secrets-key` opens the secrets, then goes on with the same listener, without a restart. The old key reaches the CLI only, never the server, and sessions do not carry across a rotation (DESIGN, "Secrets at rest (1.3.0)", Maintenance mode).

Three commands handle the cases the guard refuses. Each is a dry run unless `--confirm` is given, runs in one transaction under the same lock, and refuses while any connection named `go-help-desk` (a running server) is open on the database. They write an audit entry with counts and ids and no value, through the `cli` door. `rotate-secrets` takes the old value from exactly one source: the hidden prompt, `--previous-secret-file`, `SESSION_SECRET_PREVIOUS` in its own environment, or `--previous-secret` with a warning. The server and the other two commands never read it. `adopt-secrets-key` is for a lost old value: it discards only the values that cannot be read, and lists them first. `unseal-secrets` is the rollback, and refuses if any value does not open. (src: backend/cmd/server/secrets.go#secretsCommand) (src: backend/internal/database/atreststore/ops.go#begin) (src: backend/internal/database/atreststore/ops.go#record) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")

The TOTP fingerprint is stored in `users.mfa_fp` over the plaintext secret, so sealing does not restrict any TOTP session (the restricted-session rule in DESIGN.md, "Restricted sessions and own factor changes", depends on it). A CHECK constraint, `users_mfa_fp_matches_secret`, requires the fingerprint to be empty exactly when the secret is. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:23)

> [!question] The owner's ruling on questions 1, 2, 5 and 6 of that design, and the recommended answers to the other questions, are not in the repository at 8e0829e9. Where is the record?

## Consequences

- **Deliberate operator-facing change.** Once any secret is stored, changing `SESSION_SECRET` requires `server rotate-secrets`; until it runs, the server waits in maintenance mode. Operators who changed it to sign everyone out are pointed to `rotate-secrets` or to the per-account controls. It is recorded in the 1.3.0 upgrade notes. Per ADR-0028, behaviour does not change for an instance until its operator changes `SESSION_SECRET`; that change now starts the server in maintenance mode instead of refusing, and it is recorded as a breaking change in the 1.3.0 upgrade notes.
- **Backups.** A database dump holds ciphertext and is useless without `SESSION_SECRET`, which is the goal. The operator must keep `SESSION_SECRET` apart from the backups, and a restore needs the same value.
- **Lost key.** `adopt-secrets-key` clears what cannot be read and says so. A webhook whose signing secret cannot be read is disabled and its secret cleared. A webhook with no secret is not touched. A cleared webhook can be re-enabled with no new secret, and it then sends unsigned, as a webhook created without a secret does. SAML and OIDC stop loading until the administrator supplies new values, and TOTP enrolments are cleared, with the users listed in the audit entry. Reputation keys are cleared and their providers switched off (`settingFlags`), and the command refuses when the current key already opens the canary. (src: backend/internal/database/atreststore/open.go#settingFlags) (src: backend/internal/database/atreststore/adopt.go#adopt) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")
- **Unreadable values at runtime** read as unset, pause their hook, or fail TOTP closed. A paused hook is not sent at all, so none goes out unsigned or with the wrong key.
- **Old binaries.** Migration 000078 makes an older server refuse to start on the upgraded database, because the old migration source has no file 78. Old replicas must be stopped during the upgrade, because an old binary reading a sealed value would use the envelope text as the secret.
- **Rollback.** `unseal-secrets` must run first. The down migration of 000078 refuses while anything is sealed, and says so.
- **Not covered.** A stolen `SESSION_SECRET` together with a database dump opens everything. The process holds the key and the plaintext in memory. Root on the application host reads both. Webhook URLs, which are the credential for Slack, Teams and Discord, are not sealed (AR-38); `sessions.data` holds staged secrets in clear for minutes (AR-39); and legacy plaintext is accepted on read until the next start (AR-40). One environment secret now guards both cookies and stored secrets (AR-41), and unreadable values are reported per replica, at start only (AR-42).
- **Related decisions.** ADR-0008 (credentials stored as hashes need no key) and ADR-0012 (the generated JWT key stays unencrypted, for the reason that ADR-0012 gives). This ADR does not change either.

## Code that enforces it

- The key, the envelope and the associated data: (src: backend/internal/atrest/atrest.go#DeriveKey), (src: backend/internal/atrest/atrest.go#Key.Seal), (src: backend/internal/atrest/atrest.go#Key.Open), (src: backend/internal/atrest/atrest.go#Reveal).
- The start guard, the canary and the sealing of legacy plaintext in one transaction: (src: backend/internal/database/atreststore/open.go#Open).
- The operator commands and their fence: (src: backend/internal/database/atreststore/ops.go#begin), (src: backend/cmd/server/secrets.go#rotateSecrets), (src: backend/cmd/server/secrets.go#adoptSecretsKey), (src: backend/cmd/server/secrets.go#unsealSecrets).
- Migration 000078 adds the check table and `users.mfa_fp`, and its down refuses while anything is sealed. (src: backend/internal/database/migrations/000078_secrets_at_rest.up.sql:6) (src: backend/internal/database/migrations/000078_secrets_at_rest.down.sql:7)

## Tests that pin it

- The key derivation is pinned by its golden values, so a label change fails: (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues)
- The envelope shape and tamper checks: (test: backend/internal/atrest/atrest_test.go#TestSeal_EnvelopeShape) (test: backend/internal/atrest/atrest_test.go#TestOpen_HeaderTamperFails) (test: backend/internal/atrest/atrest_test.go#TestOpen_OtherLocationFails)
- A wrong key changes nothing and refuses: (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_RefusalMessageNamesTheCommandsAndNoSecret)
- Concurrent first starts write one canary: (test: backend/internal/database/atreststore/open_test.go#TestOpen_ConcurrentFirstStartsWriteOneCanary)
- Every stored secret is sealed, for every key the policy marks as a secret: (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_EverySecretKeyIsStoredSealed)
- The TOTP fingerprint is over the plaintext, and the migration backfills it that way: (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_BackfillsFingerprintOverPlaintext) (test: backend/internal/domain/auth/totpfingerprint_db_test.go#TestTOTPFingerprint_ColumnMatchesGo)
- A TOTP session survives the upgrade and the sealing: (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_TOTPSessionStaysUnrestrictedAcrossUpgradeAndSealing)
- The down refuses while sealed: (test: backend/internal/database/migration_000078_secrets_at_rest_test.go#TestMigration078_DownRefusesWhileSealed)
- An older server refuses a newer schema: (test: backend/internal/database/migrate_older_source_test.go#TestMigrate_OlderSourceRefusesNewerSchema)
- Rotation, adoption and rollback: (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_DiscardsOnlyUnreadable) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable)
- The fence refuses while a server is connected: (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)

> [!note] Closed on 2026-12-18. The fence and the server share the constants `atreststore.ServerAppName` and `atreststore.MaintenanceAppName`, and a test pins that the fence matches the name the server connects under. The question was: The fence matches the server by the pool name `go-help-desk`, written once in `main.go` and once as `serverAppName`. If one is renamed, the fence silently stops fencing. (the constant was `serverAppName` in `ops.go`; it is now exported as `ServerAppName`) (src: backend/cmd/server/main.go#run)

- A value sealed under another key, with no check row, refuses: (test: backend/internal/database/atreststore/open_test.go#TestOpen_NoCheckRowButForeignSealedValueRefuses)
- An unreadable webhook secret never sends: (test: backend/internal/server/notify/webhook_atrest_test.go#TestWebhookDispatch_UnreadableSecretNeverSends)


> [!note] Ruling recorded 2027-01-01. This adds to the Decision above and does not change the rulings before it. The sealed-write check and the unseal marker were decided after the fence review; the rule is the following.

- **The rule.** `secret_key_check.key_id` names the only key that may store a sealed secret. Every sealed write (the six write-only settings, the outgoing-mail password, the SAML service provider key, webhook signing secrets and TOTP secrets) checks that row under a share lock, in the transaction that writes the value. A write under a key the row does not name is refused with `secret_key_changed` (HTTP 503), and nothing is written.
- **Order.** Rotation, adoption and unseal lock the check row before any stored secret. A save in flight finishes before a rotation lists the values, and a save that starts during a rotation waits for it.
- **Unseal leaves a marker.** `unseal-secrets` replaces the check row with one whose key id and canary are both empty (migration 000100), in place of deleting it. A start under any `SESSION_SECRET` then waits in maintenance mode (verdict `waiting-unsealed`) and seals nothing. `adopt-secrets-key --confirm` is the way back without a rollback: it discards nothing and seals the plaintext under the key it is given.
- **The fence.** `unseal-secrets` no longer refuses because a waiting server is connected. Every secrets command still refuses while a running server (`go-help-desk`) is connected. The fence reports a visibly connected server that holds the wrong key; the guarantee is the write check above.
- **Consequence.** A server on the previously published 1.3.0 beta has neither the write check nor the marker. Every server must run this build before any secrets command is run. A secret stored before this build under a key the database did not name is not repaired by the upgrade (see the upgrade notes for 1.3.0).
